package storetest

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

func testM4Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m4-local", "M4", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")

	agent, err := st.LocalAgents().EnsureLocalAgent(ctx, scope, "local", "1.0", "0.4.0", "linux", "amd64", []string{"test.helper_ping", "diagnostics.collect"})
	reqNoErr(t, err, "ensure local agent")
	if agent.TenantID != tenant.ID || agent.ServerID == "" || agent.AgentID == "" || agent.ServerName != "local" || agent.Status != "offline" {
		t.Fatalf("unexpected local agent: %+v", agent)
	}
	again, err := st.LocalAgents().EnsureLocalAgent(ctx, scope, "local", "1.0", "0.4.1", "linux", "amd64", []string{"test.helper_ping"})
	reqNoErr(t, err, "ensure local agent again")
	if again.ServerID != agent.ServerID || again.AgentID != agent.AgentID || again.AgentVersion != "0.4.1" {
		t.Fatalf("ensure not idempotent: %+v vs %+v", agent, again)
	}
	gotAgent, err := st.LocalAgents().GetAgent(ctx, scope, agent.AgentID)
	reqNoErr(t, err, "get local agent")
	if gotAgent.ServerID != agent.ServerID {
		t.Fatalf("agent server mismatch: %+v", gotAgent)
	}
	gotLocal, err := st.LocalAgents().GetLocalAgent(ctx, scope)
	reqNoErr(t, err, "get local agent singleton")
	if gotLocal.AgentID != agent.AgentID {
		t.Fatalf("local agent lookup mismatch: %+v", gotLocal)
	}
	clock := int64(120)
	reqNoErr(t, st.LocalAgents().UpdateAgentHeartbeat(ctx, scope, agent.AgentID, now.Add(time.Minute), "1.0", "0.4.2", "linux", "amd64", []string{"test.helper_ping"}, &clock, 256, "online"), "update heartbeat")
	hb, err := st.LocalAgents().GetAgent(ctx, scope, agent.AgentID)
	reqNoErr(t, err, "get heartbeated agent")
	if hb.Status != "online" || hb.LastHeartbeatAt == nil || hb.ClockOffsetMS == nil || *hb.ClockOffsetMS != 120 || hb.BufferDepthBytes != 256 || len(hb.Capabilities) != 1 {
		t.Fatalf("heartbeat not persisted: %+v", hb)
	}
	_, err = st.LocalAgents().GetAgent(ctx, scope, newID(t))
	reqCode(t, err, domain.ProblemNotFound, "unknown agent")

	// Task idempotency lookup and list.
	idemKey := "m4-idem-1"
	task := domain.OperationTask{
		ID: newID(t), TenantID: tenant.ID, Type: "test.helper_ping", TargetType: "server", TargetID: string(agent.ServerID),
		ServerID: &agent.ServerID, Parameters: "{}", Preconditions: "{}", IdempotencyKey: &idemKey,
		Status: domain.TaskQueued, MaxAttempts: 3, CreatedAt: now,
	}
	reqNoErr(t, st.Tasks().Create(ctx, scope, task), "create task")
	gotTask, err := st.Tasks().GetByIdempotencyKey(ctx, scope, idemKey)
	reqNoErr(t, err, "get task by idempotency key")
	if gotTask.ID != task.ID {
		t.Fatalf("idempotency task mismatch: %+v", gotTask)
	}
	_, err = st.Tasks().GetByIdempotencyKey(ctx, scope, "missing")
	reqCode(t, err, domain.ProblemNotFound, "missing idempotency task")
	task2 := task
	task2.ID = newID(t)
	task2.IdempotencyKey = nil
	task2.TargetID = "target-2"
	reqNoErr(t, st.Tasks().Create(ctx, scope, task2), "create second task")
	listed, err := st.Tasks().List(ctx, scope, 10)
	reqNoErr(t, err, "list tasks")
	if len(listed) != 2 {
		t.Fatalf("task list len=%d want 2", len(listed))
	}

	// Assignment lookup/update/list.
	assignment := domain.AgentAssignment{
		ID: newID(t), TenantID: tenant.ID, ServerID: agent.ServerID, AgentID: agent.AgentID,
		OperationTaskID: task.ID, Status: domain.AssignmentDelivered, Attempt: 1,
		DeliveredAt: &now, LeaseExpiresAt: ptr(now.Add(time.Minute)), CreatedAt: now,
	}
	reqNoErr(t, st.Assignments().Create(ctx, scope, assignment), "create assignment")
	gotAssignment, err := st.Assignments().GetByTaskAttempt(ctx, scope, task.ID, 1)
	reqNoErr(t, err, "get assignment by task/attempt")
	if gotAssignment.ID != assignment.ID || gotAssignment.Status != domain.AssignmentDelivered {
		t.Fatalf("assignment mismatch: %+v", gotAssignment)
	}
	acked := now.Add(10 * time.Second)
	reqNoErr(t, st.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentAcked, &acked, nil), "update assignment status")
	gotAssignment, err = st.Assignments().Get(ctx, scope, assignment.ID)
	reqNoErr(t, err, "get updated assignment")
	if gotAssignment.Status != domain.AssignmentAcked || gotAssignment.DeliveredAt == nil || gotAssignment.LeaseExpiresAt != nil {
		t.Fatalf("assignment update mismatch: %+v", gotAssignment)
	}
	byTask, err := st.Assignments().ListByTask(ctx, scope, task.ID)
	reqNoErr(t, err, "list assignments by task")
	if len(byTask) != 1 || byTask[0].ID != assignment.ID {
		t.Fatalf("assignment list mismatch: %+v", byTask)
	}
	_, err = st.Assignments().GetByTaskAttempt(ctx, scope, task.ID, 9)
	reqCode(t, err, domain.ProblemNotFound, "missing assignment")
}
