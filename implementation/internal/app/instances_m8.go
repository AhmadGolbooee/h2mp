package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// ValidateInstanceConfigAgainst performs dry-run validation with an optional
// redacted diff against the active/latest/generation config.
func (s *Service) ValidateInstanceConfigAgainst(ctx context.Context, principal *Principal, id domain.ID, input core.ConfigInput, against string) (map[string]any, error) {
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if err := s.resolveObfsPassword(ctx, scope, id, &input); err != nil {
		return nil, err
	}
	if err := s.resolveECHKeyPEM(ctx, scope, id, &input); err != nil {
		return nil, err
	}
	normalized, err := normalizeHTTPForValidation(input)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"valid": true, "normalized_config": core.RedactedConfig(normalized)}
	against = strings.TrimSpace(against)
	if against == "" {
		return result, nil
	}
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	var base *domain.ServerConfiguration
	switch against {
	case "active":
		if instance.ActiveConfigID != nil {
			for i := range revs {
				if revs[i].ID == *instance.ActiveConfigID {
					base = &revs[i]
					break
				}
			}
		}
		if base == nil && len(revs) > 0 {
			base = &revs[0]
		}
	case "latest":
		if len(revs) > 0 {
			base = &revs[0]
		}
	default:
		gen, parseErr := strconv.ParseInt(against, 10, 64)
		if parseErr != nil || gen < 1 {
			return nil, domain.ValidationError("against", "must be active, latest or a positive generation")
		}
		for i := range revs {
			if revs[i].Generation == gen {
				base = &revs[i]
				break
			}
		}
		if base == nil {
			return nil, domain.NotFoundError("base config revision not found")
		}
	}
	if base == nil {
		result["base_generation"] = 0
		result["diff"] = []any{}
		return result, nil
	}
	baseDoc, err := s.decryptConfigDocument(ctx, scope, *base)
	if err != nil {
		return nil, err
	}
	result["base_generation"] = base.Generation
	result["diff"] = diffRedactedConfig(core.RedactedConfig(baseDoc.Input), result["normalized_config"].(map[string]any))
	return result, nil
}

func diffRedactedConfig(base, next map[string]any) []map[string]any {
	var changes []map[string]any
	var walk func(prefix string, a, b any)
	walk = func(prefix string, a, b any) {
		if len(changes) >= 100 {
			return
		}
		am, aok := a.(map[string]any)
		bm, bok := b.(map[string]any)
		if aok && bok {
			keys := map[string]bool{}
			for k := range am {
				keys[k] = true
			}
			for k := range bm {
				keys[k] = true
			}
			names := make([]string, 0, len(keys))
			for k := range keys {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				path := k
				if prefix != "" {
					path = prefix + "." + k
				}
				walk(path, am[k], bm[k])
			}
			return
		}
		if fmt.Sprintf("%v", a) != fmt.Sprintf("%v", b) {
			changes = append(changes, map[string]any{"path": prefix, "from": a, "to": b})
		}
	}
	walk("", base, next)
	return changes
}

// RollbackInstanceConfig creates a new validated revision from a historical
// generation and enqueues its apply operation.
func (s *Service) RollbackInstanceConfig(ctx context.Context, principal *Principal, id domain.ID, generation int64, idempotencyKey *string) (domain.OperationTask, error) {
	var zero domain.OperationTask
	if err := s.Authorize(ctx, principal, "instance:operate"); err != nil {
		return zero, err
	}
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return zero, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	target, err := s.store.Configurations().GetByInstanceGeneration(ctx, scope, id, generation)
	if err != nil {
		return zero, err
	}
	doc, err := s.decryptConfigDocument(ctx, scope, target)
	if err != nil {
		return zero, err
	}
	meta, err := s.CreateConfigRevision(ctx, principal, id, doc.Input)
	if err != nil {
		return zero, err
	}
	task, err := s.ApplyInstanceConfig(ctx, principal, id, meta.Generation, idempotencyKey)
	if err != nil {
		return zero, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "instance.config.rollback", ResourceType: "hysteria_instance", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"from_generation": generation, "new_generation": meta.Generation,
			"config_sha256": meta.ConfigSHA256, "operation_id": string(task.ID),
		}),
	})
	return task, nil
}

// DecommissionInstance safely decommissions a stopped instance. Running
// instances must be stopped first; full decommission orchestration is M12.
func (s *Service) DecommissionInstance(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "instance:delete"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		instance, err := tx.Instances().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if instance.Status == domain.InstanceDecommissioned {
			return nil
		}
		switch instance.Status {
		case domain.InstanceRunning, domain.InstanceProvisioning, domain.InstanceDegraded:
			return domain.ConflictError("stop the instance before decommissioning")
		}
		instance.Status = domain.InstanceDecommissioned
		instance.Enabled = false
		instance.UpdatedAt = now
		if err := tx.Instances().Update(ctx, scope, instance); err != nil {
			return err
		}
		if err := tx.PortAllocations().ReleaseByInstance(ctx, scope, id, now); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "instance.decommissioned", ResourceType: "hysteria_instance", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"name": instance.Name, "decommissioned_at": now.UTC().Format(time.RFC3339Nano),
			}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return err
}

var _ = json.Marshal
var _ = ops.TaskCoreConfigApply
