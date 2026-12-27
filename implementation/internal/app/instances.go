package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// InstanceConfigMeta is the redacted config revision metadata exposed by API.
type InstanceConfigMeta struct {
	ID           string                 `json:"id"`
	Generation   int64                  `json:"generation"`
	Status       domain.ConfigStatus    `json:"status"`
	ConfigSHA256 string                 `json:"config_sha256"`
	Certificate  core.PublicCertificate `json:"certificate"`
	Input        map[string]any         `json:"input"`
	CreatedAt    time.Time              `json:"created_at"`
	AppliedAt    *time.Time             `json:"applied_at,omitempty"`
	SupersededBy *domain.ID             `json:"superseded_by,omitempty"`
}

// InstanceView is an instance with its latest config metadata.
type InstanceView struct {
	Instance domain.HysteriaInstance `json:"instance"`
	Config   *InstanceConfigMeta     `json:"config,omitempty"`
}

// InstanceStatusView reports desired/observed state and drift.
type InstanceStatusView struct {
	Instance     domain.HysteriaInstance `json:"instance"`
	ActiveConfig *InstanceConfigMeta     `json:"active_config,omitempty"`
	LatestConfig *InstanceConfigMeta     `json:"latest_config,omitempty"`
	Drift        bool                    `json:"drift"`
}

// InstanceConfigView is the redacted config history for an instance.
type InstanceConfigView struct {
	InstanceID string               `json:"instance_id"`
	Active     *InstanceConfigMeta  `json:"active,omitempty"`
	Revisions  []InstanceConfigMeta `json:"revisions"`
}

// CreateInstanceInput creates a local Mode A instance with initial config revision 1.
type CreateInstanceInput struct {
	Name     string
	ServerID *string
	Config   core.ConfigInput
}

// CreateInstance validates input, generates encrypted config/cert material and
// persists the instance + validated revision without touching the host.
func (s *Service) CreateInstance(ctx context.Context, principal *Principal, input CreateInstanceInput) (InstanceView, error) {
	var view InstanceView
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	if err := domain.ValidateInstanceName(input.Name); err != nil {
		return view, err
	}
	var serverID domain.ID
	if input.ServerID != nil && strings.TrimSpace(*input.ServerID) != "" {
		id, parseErr := domain.ParseID(strings.TrimSpace(*input.ServerID))
		if parseErr != nil {
			return view, domain.ValidationError("server_id", "invalid server id")
		}
		serverRow, getErr := s.store.Servers().Get(ctx, scope, id)
		if getErr != nil {
			return view, getErr
		}
		if serverRow.Status == domain.ServerRevoked || serverRow.RevokedAt != nil || serverRow.DecommissionedAt != nil {
			return view, domain.ConflictError("server is not active")
		}
		serverID = id
	} else {
		local, localErr := s.store.LocalAgents().GetLocalAgent(ctx, scope)
		if localErr != nil {
			return view, domain.ConflictError("local server/agent identity is not established")
		}
		serverID = local.ServerID
	}
	version, err := s.ensurePinnedCoreVersion(ctx)
	if err != nil {
		return view, err
	}
	if err := core.ValidateConfigInput(&input.Config); err != nil {
		return view, domain.ValidationError("config", "%s", safeCoreError(err))
	}
	if input.Config.Obfs != nil && input.Config.Obfs.Password == "[REDACTED]" {
		return view, domain.ValidationError("obfs.password", "enter a real obfuscation password")
	}
	if input.Config.TLS.ECH != nil && input.Config.TLS.ECH.KeyPEM == "[REDACTED]" {
		return view, domain.ValidationError("tls.ech.key_pem", "provide a real ECH key or omit key_pem to generate one")
	}
	now := s.now()
	instanceID, err := s.nextID()
	if err != nil {
		return view, err
	}
	configID, err := s.nextID()
	if err != nil {
		return view, err
	}
	createdBy := principalAdministratorID(principal)
	instance := domain.HysteriaInstance{
		ID: instanceID, TenantID: scope.TenantID, ServerID: serverID, Name: input.Name,
		CoreVersionID: version.ID, Status: domain.InstanceStopped, AuthMode: authModeFor(input.Config.Auth.Type),
		UnitName: "h2mp-instance@" + input.Name + ".service", Enabled: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	var config domain.ServerConfiguration
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Instances().Create(ctx, scope, instance); err != nil {
			return err
		}
		prepared, err := s.prepareInstanceConfigTx(ctx, tx, scope, serverID, instanceID, input.Config, nil, now)
		if err != nil {
			return err
		}
		certMaterial, _ := s.trustedCertificateMaterialTx(ctx, tx, scope, instanceID, core.RequiredCertificateSANs(prepared), now)
		doc, err := core.GenerateConfigDocumentWithOptions(prepared, input.Name, now, "", certMaterial)
		if err != nil {
			return domain.ValidationError("config", "could not generate core configuration")
		}
		docJSON, err := json.Marshal(doc)
		if err != nil {
			return domain.NewError(domain.ProblemInternalError, "config encoding failed")
		}
		aad := instanceConfigAAD(scope.TenantID, instanceID, 1)
		encrypted, err := s.EncryptSecret(docJSON, aad)
		if err != nil {
			return domain.NewError(domain.ProblemInternalError, "config encryption failed")
		}
		validationJSON, _ := json.Marshal(map[string]any{
			"valid": true, "certificate_fingerprint": doc.Certificate.FingerprintSHA256,
			"certificate_serial": doc.Certificate.Serial, "certificate_not_after": doc.Certificate.NotAfter,
			"core_version": version.Version,
		})
		config = domain.ServerConfiguration{
			ID: configID, TenantID: scope.TenantID, InstanceID: instanceID, Generation: 1,
			Status: domain.ConfigValidated, ConfigDocument: encrypted, ConfigSHA256: doc.ConfigSHA256,
			ValidationResult: string(validationJSON), CreatedBy: createdBy, CreatedAt: now,
		}
		if err := tx.Configurations().Create(ctx, scope, config); err != nil {
			return err
		}
		if err := s.ensureDefaultProfileForInstanceTx(ctx, tx, scope, instanceID, input.Name, input.Config.TLS.SANs, now); err != nil {
			return err
		}
		return s.appendInstanceAudit(ctx, tx, scope.TenantID, principal, "instance.created", string(instanceID), domain.AuditSuccess, map[string]any{
			"name": input.Name, "core_version": version.Version, "generation": 1,
		})
	})
	if err != nil {
		return view, err
	}
	s.triggerAuthdSync()
	view.Instance = instance
	meta, err := s.configMeta(ctx, scope, config)
	if err != nil {
		return view, err
	}
	view.Config = &meta
	return view, nil
}

// ListInstances returns recent tenant instances.
func (s *Service) ListInstances(ctx context.Context, principal *Principal, limit int) ([]InstanceView, error) {
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	instances, err := s.store.Instances().List(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	out := make([]InstanceView, 0, len(instances))
	for _, instance := range instances {
		s.reconcileInstanceAuthMode(ctx, scope, &instance)
		view := InstanceView{Instance: instance}
		revs, listErr := s.store.Configurations().ListByInstance(ctx, scope, instance.ID)
		if listErr != nil {
			return nil, listErr
		}
		if len(revs) > 0 {
			meta, metaErr := s.configMeta(ctx, scope, revs[0])
			if metaErr != nil {
				return nil, metaErr
			}
			view.Config = &meta
		}
		out = append(out, view)
	}
	return out, nil
}

// GetInstance returns one instance and its latest config metadata.
func (s *Service) GetInstance(ctx context.Context, principal *Principal, id domain.ID) (InstanceView, error) {
	var view InstanceView
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return view, err
	}
	s.reconcileInstanceAuthMode(ctx, scope, &instance)
	view.Instance = instance
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, id)
	if err != nil {
		return view, err
	}
	if len(revs) > 0 {
		meta, err := s.configMeta(ctx, scope, revs[0])
		if err != nil {
			return view, err
		}
		view.Config = &meta
	}
	return view, nil
}

// GetInstanceStatus returns stored observed/desired state and drift flag.
func (s *Service) GetInstanceStatus(ctx context.Context, principal *Principal, id domain.ID) (InstanceStatusView, error) {
	var view InstanceStatusView
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return view, err
	}
	s.reconcileInstanceAuthMode(ctx, scope, &instance)
	view.Instance = instance
	if instance.ActiveConfigID != nil {
		cfg, err := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
		if err != nil {
			return view, err
		}
		meta, err := s.configMeta(ctx, scope, cfg)
		if err != nil {
			return view, err
		}
		view.ActiveConfig = &meta
	}
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, id)
	if err != nil {
		return view, err
	}
	if len(revs) > 0 {
		meta, err := s.configMeta(ctx, scope, revs[0])
		if err != nil {
			return view, err
		}
		view.LatestConfig = &meta
	}
	if view.ActiveConfig != nil {
		view.Drift = instance.ObservedConfigSHA256 == nil || *instance.ObservedConfigSHA256 != view.ActiveConfig.ConfigSHA256
	} else {
		view.Drift = instance.ObservedConfigSHA256 != nil
	}
	return view, nil
}

// GetInstanceConfig returns redacted revision history.
func (s *Service) GetInstanceConfig(ctx context.Context, principal *Principal, id domain.ID) (InstanceConfigView, error) {
	var view InstanceConfigView
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return view, err
	}
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, id)
	if err != nil {
		return view, err
	}
	view.InstanceID = string(id)
	view.Revisions = make([]InstanceConfigMeta, 0, len(revs))
	for _, cfg := range revs {
		meta, metaErr := s.configMeta(ctx, scope, cfg)
		if metaErr != nil {
			return view, metaErr
		}
		if instance.ActiveConfigID != nil && cfg.ID == *instance.ActiveConfigID {
			copyMeta := meta
			view.Active = &copyMeta
		}
		view.Revisions = append(view.Revisions, meta)
	}
	return view, nil
}

// ValidateInstanceConfig performs dry-run validation/redaction without storing.
func (s *Service) ValidateInstanceConfig(ctx context.Context, principal *Principal, id domain.ID, input core.ConfigInput) (map[string]any, error) {
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Instances().Get(ctx, scope, id); err != nil {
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
	return map[string]any{"valid": true, "normalized_config": core.RedactedConfig(normalized)}, nil
}

// CreateConfigRevision stores a new validated encrypted revision.
func (s *Service) CreateConfigRevision(ctx context.Context, principal *Principal, id domain.ID, input core.ConfigInput) (InstanceConfigMeta, error) {
	var meta InstanceConfigMeta
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return meta, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return meta, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return meta, err
	}
	if instance.Status == domain.InstanceDecommissioned || !instance.Enabled {
		return meta, domain.ConflictError("instance is not enabled")
	}
	if err := s.resolveObfsPassword(ctx, scope, id, &input); err != nil {
		return meta, err
	}
	if err := s.resolveECHKeyPEM(ctx, scope, id, &input); err != nil {
		return meta, err
	}
	if err := core.ValidateConfigInput(&input); err != nil {
		return meta, domain.ValidationError("config", "%s", safeCoreError(err))
	}
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, id)
	if err != nil {
		return meta, err
	}
	var generation int64 = 1
	if len(revs) > 0 && revs[0].Generation >= generation {
		generation = revs[0].Generation + 1
	}
	now := s.now()
	previous, err := s.previousHTTPEndpoint(ctx, scope, id)
	if err != nil {
		return meta, err
	}
	configID, err := s.nextID()
	if err != nil {
		return meta, err
	}
	var cfg domain.ServerConfiguration
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		prepared, err := s.prepareInstanceConfigTx(ctx, tx, scope, instance.ServerID, id, input, previous, now)
		if err != nil {
			return err
		}
		certMaterial, _ := s.trustedCertificateMaterialTx(ctx, tx, scope, id, core.RequiredCertificateSANs(prepared), now)
		doc, err := core.GenerateConfigDocumentWithOptions(prepared, instance.Name, now, "", certMaterial)
		if err != nil {
			return domain.ValidationError("config", "could not generate core configuration")
		}
		docJSON, _ := json.Marshal(doc)
		encrypted, err := s.EncryptSecret(docJSON, instanceConfigAAD(scope.TenantID, id, generation))
		if err != nil {
			return domain.NewError(domain.ProblemInternalError, "config encryption failed")
		}
		validationJSON, _ := json.Marshal(map[string]any{
			"valid": true, "certificate_fingerprint": doc.Certificate.FingerprintSHA256,
			"certificate_serial": doc.Certificate.Serial, "certificate_not_after": doc.Certificate.NotAfter,
		})
		cfg = domain.ServerConfiguration{
			ID: configID, TenantID: scope.TenantID, InstanceID: id, Generation: generation,
			Status: domain.ConfigValidated, ConfigDocument: encrypted, ConfigSHA256: doc.ConfigSHA256,
			ValidationResult: string(validationJSON), CreatedBy: principalAdministratorID(principal), CreatedAt: now,
		}
		if err := tx.Configurations().Create(ctx, scope, cfg); err != nil {
			return err
		}
		return s.appendInstanceAudit(ctx, tx, scope.TenantID, principal, "instance.config.validated", string(id), domain.AuditSuccess, map[string]any{
			"generation": generation, "config_sha256": cfg.ConfigSHA256, "certificate_fingerprint": doc.Certificate.FingerprintSHA256,
		})
	})
	if err != nil {
		return meta, err
	}
	s.triggerAuthdSync()
	return s.configMeta(ctx, scope, cfg)
}

// ApplyInstanceConfig enqueues a typed core.config.apply operation.
func (s *Service) ApplyInstanceConfig(ctx context.Context, principal *Principal, id domain.ID, generation int64, idempotencyKey *string) (domain.OperationTask, error) {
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
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return zero, err
	}
	if instance.Status == domain.InstanceDecommissioned || !instance.Enabled {
		return zero, domain.ConflictError("instance is not enabled")
	}
	target, err := s.store.Configurations().GetByInstanceGeneration(ctx, scope, id, generation)
	if err != nil {
		return zero, err
	}
	switch target.Status {
	case domain.ConfigValidated, domain.ConfigFailed:
	default:
		return zero, domain.ConflictError("config revision is not applyable")
	}
	targetDoc, err := s.decryptConfigDocument(ctx, scope, target)
	if err != nil {
		return zero, err
	}
	if targetDoc.Input.Auth.Type == "http" && s.authdCoord != nil {
		server, serverErr := s.store.Servers().Get(ctx, scope, instance.ServerID)
		if serverErr == nil && server.Kind == domain.ServerKindLocal {
			if err := s.authdCoord.EnsureInstance(ctx, string(id)); err != nil {
				return zero, domain.NewError(domain.ProblemServiceUnavailable, "authentication daemon is not ready for instance")
			}
		}
	}
	var prevGen int64
	var prevSHA, prevFP string
	if instance.ActiveConfigID != nil {
		prev, err := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
		if err != nil {
			return zero, err
		}
		prevDoc, err := s.decryptConfigDocument(ctx, scope, prev)
		if err != nil {
			return zero, err
		}
		prevGen = prev.Generation
		prevSHA = prev.ConfigSHA256
		prevFP = prevDoc.Certificate.FingerprintSHA256
	}
	params := ops.CoreConfigApplyParams{
		InstanceID: string(id), Generation: target.Generation, ConfigSHA256: target.ConfigSHA256,
		CertificateFingerprint: targetDoc.Certificate.FingerprintSHA256,
		PreviousGeneration:     prevGen, PreviousConfigSHA256: prevSHA, PreviousCertificateFingerprint: prevFP,
	}
	paramsJSON, _ := json.Marshal(params)
	pre, err := s.corePreconditions(prevGen, prevSHA)
	if err != nil {
		return zero, err
	}
	actor := ops.Actor{Type: principal.ActorType, ID: principal.ActorID()}
	var task domain.OperationTask
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		// Use the same transaction-bound store via the shared operations engine's store.
		var enqErr error
		task, enqErr = s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
			Type: ops.TaskCoreConfigApply, TargetType: "instance", TargetID: string(id), ServerID: &instance.ServerID,
			Parameters: string(paramsJSON), Preconditions: pre, IdempotencyKey: idempotencyKey, MaxAttempts: 1,
			CreatedBy: principalAdministratorID(principal), Actor: actor,
		})
		if enqErr != nil {
			return enqErr
		}
		if !task.Status.IsTerminal() && target.Status != domain.ConfigActive {
			if err := tx.Configurations().UpdateStatus(ctx, scope, target.ID, domain.ConfigApplying, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
	return task, err
}

// InstanceAction enqueues a typed lifecycle/status operation.
func (s *Service) InstanceAction(ctx context.Context, principal *Principal, id domain.ID, action string, idempotencyKey *string) (domain.OperationTask, error) {
	var zero domain.OperationTask
	var taskType string
	var permission string = "instance:operate"
	switch action {
	case "start":
		taskType = ops.TaskCoreInstanceStart
	case "stop":
		taskType = ops.TaskCoreInstanceStop
	case "restart":
		taskType = ops.TaskCoreInstanceRestart
	case "status":
		taskType = ops.TaskCoreInstanceStatus
	default:
		return zero, domain.ValidationError("action", "unsupported instance action")
	}
	if err := s.Authorize(ctx, principal, permission); err != nil {
		return zero, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return zero, err
	}
	if instance.Status == domain.InstanceDecommissioned || !instance.Enabled {
		return zero, domain.ConflictError("instance is not enabled")
	}
	var activeGen int64
	var activeSHA string
	if instance.ActiveConfigID != nil {
		cfg, err := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
		if err != nil {
			return zero, err
		}
		activeGen = cfg.Generation
		activeSHA = cfg.ConfigSHA256
	}
	if (action == "start" || action == "restart") && instance.ActiveConfigID == nil {
		return zero, domain.ConflictError("instance has no active configuration")
	}
	if action == "start" && instance.Status == domain.InstanceRunning {
		return zero, domain.ConflictError("instance is already running")
	}
	paramsJSON, _ := json.Marshal(ops.CoreInstanceParams{InstanceID: string(id), InstanceName: instance.Name})
	pre, err := s.corePreconditions(activeGen, activeSHA)
	if err != nil {
		return zero, err
	}
	actor := ops.Actor{Type: principal.ActorType, ID: principal.ActorID()}
	var task domain.OperationTask
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		var enqErr error
		task, enqErr = s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
			Type: taskType, TargetType: "instance", TargetID: string(id), ServerID: &instance.ServerID,
			Parameters: string(paramsJSON), Preconditions: pre, IdempotencyKey: idempotencyKey, MaxAttempts: 1,
			CreatedBy: principalAdministratorID(principal), Actor: actor,
		})
		return enqErr
	})
	return task, err
}

// DesiredState serves bounded config/cert material to the authenticated local Agent.
func (s *Service) DesiredState(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error) {
	return s.desiredState(ctx, scope, nil, instanceID, generation)
}

// DesiredStateForAgent enforces that a remote Agent can only fetch desired
// state for an instance bound to its own node.
func (s *Service) DesiredStateForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error) {
	if identity.ServerID == "" || identity.TenantID != scope.TenantID {
		return agentproto.DesiredStateResponse{}, domain.NewError(agentproto.ProblemPermissionDenied, "agent identity mismatch")
	}
	serverID := identity.ServerID
	return s.desiredState(ctx, scope, &serverID, instanceID, generation)
}

func (s *Service) desiredState(ctx context.Context, scope domain.TenantScope, expectedServer *domain.ID, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error) {
	var zero agentproto.DesiredStateResponse
	if err := scope.Validate(); err != nil {
		return zero, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, instanceID)
	if err != nil {
		return zero, domain.NewError(agentproto.ProblemUnknownTask, "instance not found")
	}
	if expectedServer != nil && instance.ServerID != *expectedServer {
		return zero, domain.NewError(agentproto.ProblemNotFound, "instance not found")
	}
	var cfg domain.ServerConfiguration
	if generation == 0 {
		if instance.ActiveConfigID == nil {
			return zero, domain.ConflictError("instance has no active configuration")
		}
		cfg, err = s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
	} else {
		cfg, err = s.store.Configurations().GetByInstanceGeneration(ctx, scope, instanceID, generation)
	}
	if err != nil {
		return zero, domain.NewError(agentproto.ProblemNotFound, "config revision not found")
	}
	doc, err := s.decryptConfigDocument(ctx, scope, cfg)
	if err != nil {
		return zero, err
	}
	if doc.InstanceName != instance.Name {
		return zero, domain.NewError(domain.ProblemInternalError, "desired state instance mismatch")
	}
	out, err := core.DesiredStateFromDocument(string(instance.ID), instance.Name, cfg.Generation, doc, instance.UnitName)
	if err != nil {
		return zero, domain.NewError(domain.ProblemInternalError, "desired state unavailable")
	}
	return out, nil
}

// ListCoreVersions returns the global core version catalog.
func (s *Service) ListCoreVersions(ctx context.Context) ([]domain.CoreVersion, error) {
	if _, err := s.ensurePinnedCoreVersion(ctx); err != nil {
		return nil, err
	}
	return s.store.CoreVersions().List(ctx)
}

// CoreCapabilities returns pinned capabilities for a supported version.
func (s *Service) CoreCapabilities(version string) (map[string]any, error) {
	pin := core.Pinned()
	if strings.TrimSpace(version) == "" || version == pin.Version {
		return map[string]any{
			"version": pin.Version, "commit": pin.Commit, "os": pin.OS, "arch": pin.Arch,
			"sha256": pin.SHA256, "capabilities": pin.Capabilities,
			"config_schema":   "h2mp-core-server-config-v1",
			"managed_options": []string{"listen", "tls.sni_guard", "tls.sans", "tls.client_ca_pem", "tls.ech", "auth.password", "auth.userpass", "auth.http", "obfs.salamander", "obfs.gecko", "congestion", "bandwidth", "ignore_client_bandwidth", "traffic_stats_port"},
		}, nil
	}
	return nil, domain.NewError(domain.ProblemNotFound, "core version not supported")
}

func (s *Service) ensurePinnedCoreVersion(ctx context.Context) (domain.CoreVersion, error) {
	pin := core.Pinned()
	existing, err := s.store.CoreVersions().GetByVersion(ctx, pin.Version, pin.OS, pin.Arch)
	if err == nil {
		return existing, nil
	}
	if !domain.IsCode(err, domain.ProblemNotFound) {
		return domain.CoreVersion{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.CoreVersion{}, err
	}
	now := s.now()
	manifest, _ := json.Marshal(map[string]any{
		"repository": pin.Repository, "commit": pin.Commit, "tags": []string{"app/v2.14.1", "core/v2.14.1", "extras/v2.14.1"},
		"app_date": pin.AppDate, "toolchain": pin.Toolchain, "quic_version": pin.QUICVersion,
		"build": "reproducible-source", "capabilities": pin.Capabilities,
	})
	version := domain.CoreVersion{
		ID: id, Version: pin.Version, Channel: "stable", OS: pin.OS, Arch: pin.Arch,
		ArtifactURL: "https://github.com/apernet/hysteria/releases/tag/app/" + pin.Version,
		SHA256:      pin.SHA256, Signature: "source-commit:" + pin.Commit, Manifest: string(manifest),
		ReleasedAt: time.Date(2026, 12, 15, 21, 57, 24, 0, time.UTC), Status: domain.CoreVersionAvailable, CreatedAt: now,
	}
	if err := s.store.CoreVersions().Create(ctx, version); err != nil {
		if domain.IsCode(err, domain.ProblemConflict) {
			return s.store.CoreVersions().GetByVersion(ctx, pin.Version, pin.OS, pin.Arch)
		}
		return domain.CoreVersion{}, err
	}
	return version, nil
}

func (s *Service) decryptConfigDocument(ctx context.Context, scope domain.TenantScope, cfg domain.ServerConfiguration) (core.ConfigDocument, error) {
	_ = ctx
	plain, err := s.DecryptSecret(cfg.ConfigDocument, instanceConfigAAD(scope.TenantID, cfg.InstanceID, cfg.Generation))
	if err != nil {
		return core.ConfigDocument{}, domain.NewError(domain.ProblemInternalError, "config document unavailable")
	}
	doc, err := core.ParseConfigDocument(plain, s.now())
	if err != nil || doc.ConfigSHA256 != cfg.ConfigSHA256 {
		return core.ConfigDocument{}, domain.NewError(domain.ProblemInternalError, "config document integrity failure")
	}
	return doc, nil
}

func (s *Service) configMeta(ctx context.Context, scope domain.TenantScope, cfg domain.ServerConfiguration) (InstanceConfigMeta, error) {
	doc, err := s.decryptConfigDocument(ctx, scope, cfg)
	if err != nil {
		return InstanceConfigMeta{}, err
	}
	return InstanceConfigMeta{
		ID: string(cfg.ID), Generation: cfg.Generation, Status: cfg.Status, ConfigSHA256: cfg.ConfigSHA256,
		Certificate: doc.Certificate.Public(), Input: core.RedactedConfig(doc.Input),
		CreatedAt: cfg.CreatedAt, AppliedAt: cfg.AppliedAt, SupersededBy: cfg.SupersededBy,
	}, nil
}

func instanceConfigAAD(tenantID, instanceID domain.ID, generation int64) []byte {
	return []byte(fmt.Sprintf("h2mp:server_configuration:%s:%s:%d", tenantID, instanceID, generation))
}

func authModeFor(authType string) domain.InstanceAuthMode {
	switch strings.ToLower(authType) {
	case "password":
		return domain.AuthModeStaticPassword
	case "userpass":
		return domain.AuthModeStaticUserPass
	default:
		return domain.AuthModeHTTP
	}
}

func principalAdministratorID(principal *Principal) *domain.ID {
	if principal == nil || principal.AdministratorID == nil {
		return nil
	}
	id := *principal.AdministratorID
	return &id
}

func safeCoreError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "secret") || strings.Contains(msg, "password") || strings.Contains(msg, "key") {
		return "invalid configuration"
	}
	return msg
}

func (s *Service) corePreconditions(expectedGeneration int64, expectedSHA string) (string, error) {
	var pre string
	if expectedSHA != "" {
		pre = fmt.Sprintf(`{"expected_generation":%d,"expected_config_sha256":%q}`, expectedGeneration, expectedSHA)
	} else if expectedGeneration > 0 {
		pre = fmt.Sprintf(`{"expected_generation":%d}`, expectedGeneration)
	} else {
		pre = "{}"
	}
	return ops.ValidatePreconditions(pre)
}

func (s *Service) appendInstanceAudit(ctx context.Context, tx store.Store, tenantID domain.ID, principal *Principal, action, resourceID string, outcome domain.AuditOutcome, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	actorType := domain.ActorSystem
	var actorID *string
	if principal != nil {
		actorType = principal.ActorType
		actorID = principal.ActorID()
	} else {
		id := "instances"
		actorID = &id
	}
	_, err = tx.Audit().Append(ctx, domain.AuditAppend{
		TenantID: &tenantID, TS: s.now(), ActorType: actorType, ActorID: actorID,
		Action: action, ResourceType: "hysteria_instance", ResourceID: &resourceID, Outcome: outcome, Metadata: string(raw),
	})
	return err
}

type coreTaskResult struct {
	InstanceID             string `json:"instance_id"`
	Generation             int64  `json:"generation"`
	ConfigSHA256           string `json:"config_sha256"`
	CertificateFingerprint string `json:"certificate_fingerprint"`
	Applied                bool   `json:"applied"`
	RolledBack             bool   `json:"rolled_back"`
	RolledBackGeneration   int64  `json:"rolled_back_generation,omitempty"`
	Restarted              bool   `json:"restarted"`
	CertificateReloaded    bool   `json:"certificate_reloaded"`
	UnitState              string `json:"unit_state"`
	MainPID                int    `json:"main_pid"`
	StatsOK                bool   `json:"stats_ok"`
	Healthy                bool   `json:"healthy"`
}

func parseCoreTaskResult(task domain.OperationTask) coreTaskResult {
	var out coreTaskResult
	if task.Result != nil {
		_ = json.Unmarshal([]byte(*task.Result), &out)
	}
	return out
}

// onTerminalTask updates instance/config state inside the Agent result transaction.
func (s *Service) onTerminalTask(ctx context.Context, tx store.Store, scope domain.TenantScope, task domain.OperationTask) error {
	if strings.HasPrefix(task.Type, "network.") {
		return s.onTerminalNetworkTask(ctx, tx, scope, task, s.now())
	}
	if strings.HasPrefix(task.Type, "backup.node.") || strings.HasPrefix(task.Type, "update.node.") {
		return s.onRemoteLifecycleTask(ctx, tx, scope, task)
	}
	if !strings.HasPrefix(task.Type, "core.") {
		return nil
	}
	res := parseCoreTaskResult(task)
	now := s.now()
	ok := task.Status == domain.TaskSucceeded
	switch task.Type {
	case ops.TaskCoreConfigApply:
		params, err := ops.ParseCoreConfigApplyParams(task.Parameters)
		if err != nil {
			return err
		}
		instanceID := domain.ID(params.InstanceID)
		instance, err := tx.Instances().Get(ctx, scope, instanceID)
		if err != nil {
			return err
		}
		target, err := tx.Configurations().GetByInstanceGeneration(ctx, scope, instanceID, params.Generation)
		if err != nil {
			return err
		}
		if !ok && (task.Result == nil || len(*task.Result) == 0 || res.Generation == 0) {
			// Failed before any host mutation; keep revision applyable and instance state unchanged.
			return s.appendInstanceAudit(ctx, tx, scope.TenantID, nil, "instance.config.failed", string(instanceID), domain.AuditFailure, map[string]any{
				"generation": target.Generation, "error_code": derefString(task.ErrorCode),
			})
		}
		var prev *domain.ServerConfiguration
		if instance.ActiveConfigID != nil {
			p, getErr := tx.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
			if getErr == nil {
				prev = &p
			}
		}
		if ok && res.Applied {
			if prev != nil && prev.ID != target.ID && prev.Status == domain.ConfigActive {
				if err := tx.Configurations().UpdateStatus(ctx, scope, prev.ID, domain.ConfigSuperseded, prev.AppliedAt, &target.ID); err != nil {
					return err
				}
			}
			if err := tx.Configurations().UpdateStatus(ctx, scope, target.ID, domain.ConfigActive, &now, nil); err != nil {
				return err
			}
			instance.ActiveConfigID = &target.ID
			sha := target.ConfigSHA256
			instance.ObservedConfigSHA256 = &sha
			instance.Status = domain.InstanceRunning
			if doc, decErr := s.decryptConfigDocument(ctx, scope, target); decErr == nil {
				instance.AuthMode = authModeFor(doc.Input.Auth.Type)
			}
			instance.UpdatedAt = now
			if err := tx.Instances().Update(ctx, scope, instance); err != nil {
				return err
			}
			if res.CertificateFingerprint != "" {
				if cert, certErr := tx.Certificates().GetByFingerprint(ctx, scope, res.CertificateFingerprint); certErr == nil {
					cert.InstanceID = &instanceID
					cert.DeployedGeneration = &target.Generation
					cert.LastVerifiedAt = &now
					cert.UpdatedAt = now
					if updateErr := tx.Certificates().Update(ctx, scope, cert); updateErr != nil {
						return updateErr
					}
				}
			}
			// Reconcile managed interface/hopping firewall rules from the
			// newly applied configuration and queue apply on the responsible
			// node. Firewall problems never roll back a healthy Core apply;
			// they remain visible in the port reconciliation report/audit.
			s.autoReconcileFirewallAfterConfigApplyTx(ctx, tx, scope, instance.ServerID, now)
			return s.appendInstanceAudit(ctx, tx, scope.TenantID, nil, "instance.config.applied", string(instanceID), domain.AuditSuccess, map[string]any{
				"generation": target.Generation, "config_sha256": target.ConfigSHA256,
				"certificate_fingerprint": res.CertificateFingerprint, "restarted": res.Restarted,
				"certificate_reloaded": res.CertificateReloaded, "main_pid": res.MainPID,
			})
		}
		if err := tx.Configurations().UpdateStatus(ctx, scope, target.ID, domain.ConfigFailed, nil, nil); err != nil {
			return err
		}
		action := "instance.config.failed"
		outcome := domain.AuditFailure
		if res.RolledBack {
			action = "instance.config.rolled_back"
			outcome = domain.AuditSuccess
			if prev != nil {
				instance.ActiveConfigID = &prev.ID
				sha := prev.ConfigSHA256
				instance.ObservedConfigSHA256 = &sha
				instance.Status = domain.InstanceRunning
				if doc, decErr := s.decryptConfigDocument(ctx, scope, *prev); decErr == nil {
					instance.AuthMode = authModeFor(doc.Input.Auth.Type)
				}
			} else {
				instance.Status = domain.InstanceFailed
			}
		} else {
			instance.Status = domain.InstanceFailed
			if prev == nil {
				instance.ActiveConfigID = nil
				instance.ObservedConfigSHA256 = nil
			} else {
				instance.ObservedConfigSHA256 = nil
			}
		}
		instance.UpdatedAt = now
		if err := tx.Instances().Update(ctx, scope, instance); err != nil {
			return err
		}
		return s.appendInstanceAudit(ctx, tx, scope.TenantID, nil, action, string(instanceID), outcome, map[string]any{
			"generation": target.Generation, "rolled_back": res.RolledBack, "error_code": derefString(task.ErrorCode),
		})
	case ops.TaskCoreInstanceStart, ops.TaskCoreInstanceStop, ops.TaskCoreInstanceRestart, ops.TaskCoreInstanceStatus:
		params, err := ops.ParseCoreInstanceParams(task.Parameters)
		if err != nil {
			return err
		}
		instanceID := domain.ID(params.InstanceID)
		instance, err := tx.Instances().Get(ctx, scope, instanceID)
		if err != nil {
			return err
		}
		action := "instance.status.observed"
		switch task.Type {
		case ops.TaskCoreInstanceStart:
			action = "instance.started"
		case ops.TaskCoreInstanceStop:
			action = "instance.stopped"
		case ops.TaskCoreInstanceRestart:
			action = "instance.restarted"
		}
		if task.Type == ops.TaskCoreInstanceStatus {
			if ok && res.Healthy {
				instance.Status = domain.InstanceRunning
				if instance.ActiveConfigID != nil {
					if cfg, getErr := tx.Configurations().Get(ctx, scope, *instance.ActiveConfigID); getErr == nil && res.ConfigSHA256 == cfg.ConfigSHA256 {
						sha := cfg.ConfigSHA256
						instance.ObservedConfigSHA256 = &sha
					}
				}
			} else if ok {
				if res.UnitState == "failed" {
					instance.Status = domain.InstanceFailed
				} else {
					instance.Status = domain.InstanceDegraded
				}
			} else {
				instance.Status = domain.InstanceDegraded
			}
			instance.UpdatedAt = now
			if err := tx.Instances().Update(ctx, scope, instance); err != nil {
				return err
			}
			return s.appendInstanceAudit(ctx, tx, scope.TenantID, nil, action, string(instanceID), outcomeFor(ok), map[string]any{
				"healthy": res.Healthy, "unit_state": res.UnitState, "main_pid": res.MainPID, "stats_ok": res.StatsOK,
			})
		}
		if ok {
			switch task.Type {
			case ops.TaskCoreInstanceStop:
				instance.Status = domain.InstanceStopped
			default:
				instance.Status = domain.InstanceRunning
				if instance.ActiveConfigID != nil {
					if cfg, getErr := tx.Configurations().Get(ctx, scope, *instance.ActiveConfigID); getErr == nil && (res.ConfigSHA256 == "" || res.ConfigSHA256 == cfg.ConfigSHA256) {
						sha := cfg.ConfigSHA256
						instance.ObservedConfigSHA256 = &sha
					}
				}
			}
		} else {
			if task.Type == ops.TaskCoreInstanceStop {
				instance.Status = domain.InstanceDegraded
			} else {
				instance.Status = domain.InstanceFailed
			}
		}
		instance.UpdatedAt = now
		if err := tx.Instances().Update(ctx, scope, instance); err != nil {
			return err
		}
		return s.appendInstanceAudit(ctx, tx, scope.TenantID, nil, action, string(instanceID), outcomeFor(ok), map[string]any{
			"unit_state": res.UnitState, "main_pid": res.MainPID, "stats_ok": res.StatsOK, "error_code": derefString(task.ErrorCode),
		})
	default:
		return nil
	}
}

func outcomeFor(ok bool) domain.AuditOutcome {
	if ok {
		return domain.AuditSuccess
	}
	return domain.AuditFailure
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
