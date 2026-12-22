package postgres

import (
	"context"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func clampPageLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func (r clientUserRepo) Query(ctx context.Context, scope domain.TenantScope, filter store.UserFilter) ([]domain.ClientUser, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + clientUserColumns + ` FROM users WHERE tenant_id = $1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.Status != nil {
		query += ` AND status = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.Status))
	}
	if filter.AccessProfileID != nil {
		query += ` AND access_profile_id = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.AccessProfileID))
	}
	if filter.GroupID != nil {
		query += ` AND id IN (SELECT m.user_id FROM user_group_members m JOIN user_groups g ON g.id = m.group_id WHERE g.tenant_id = $` + itoa(idx) + ` AND m.group_id = $` + itoa(idx+1) + `)`
		idx += 2
		args = append(args, string(scope.TenantID), string(*filter.GroupID))
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		if filter.Ascending {
			query += ` AND (created_at > $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id > $` + itoa(idx+2) + `))`
		} else {
			query += ` AND (created_at < $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id < $` + itoa(idx+2) + `))`
		}
		idx += 3
		args = append(args, filter.BeforeTS.UTC(), filter.BeforeTS.UTC(), string(*filter.BeforeID))
	}
	if filter.Ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id DESC`
	}
	query += ` LIMIT $` + itoa(idx)
	args = append(args, clampPageLimit(filter.Limit))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ClientUser
	for rows.Next() {
		item, scanErr := scanClientUser(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r instanceRepo) Query(ctx context.Context, scope domain.TenantScope, filter store.InstanceFilter) ([]domain.HysteriaInstance, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + instanceColumns + ` FROM hysteria_instances WHERE tenant_id = $1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.Status != nil {
		query += ` AND status = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.Status))
	}
	if filter.ServerID != nil {
		query += ` AND server_id = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.ServerID))
	}
	if filter.Enabled != nil {
		query += ` AND enabled = $` + itoa(idx)
		idx++
		args = append(args, *filter.Enabled)
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		if filter.Ascending {
			query += ` AND (created_at > $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id > $` + itoa(idx+2) + `))`
		} else {
			query += ` AND (created_at < $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id < $` + itoa(idx+2) + `))`
		}
		idx += 3
		args = append(args, filter.BeforeTS.UTC(), filter.BeforeTS.UTC(), string(*filter.BeforeID))
	}
	if filter.Ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id DESC`
	}
	query += ` LIMIT $` + itoa(idx)
	args = append(args, clampPageLimit(filter.Limit))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.HysteriaInstance
	for rows.Next() {
		item, scanErr := scanHysteriaInstance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r taskRepo) Query(ctx context.Context, scope domain.TenantScope, filter store.OperationTaskFilter) ([]domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + taskColumns + ` FROM operation_tasks WHERE tenant_id = $1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.Status != nil {
		query += ` AND status = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.Status))
	}
	if filter.Type != nil {
		query += ` AND type = $` + itoa(idx)
		idx++
		args = append(args, *filter.Type)
	}
	if filter.TargetID != nil {
		query += ` AND target_id = $` + itoa(idx)
		idx++
		args = append(args, *filter.TargetID)
	}
	if filter.ServerID != nil {
		query += ` AND server_id = $` + itoa(idx)
		idx++
		args = append(args, string(*filter.ServerID))
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		if filter.Ascending {
			query += ` AND (created_at > $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id > $` + itoa(idx+2) + `))`
		} else {
			query += ` AND (created_at < $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id < $` + itoa(idx+2) + `))`
		}
		idx += 3
		args = append(args, filter.BeforeTS.UTC(), filter.BeforeTS.UTC(), string(*filter.BeforeID))
	}
	if filter.Ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id DESC`
	}
	query += ` LIMIT $` + itoa(idx)
	args = append(args, clampPageLimit(filter.Limit))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OperationTask
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
