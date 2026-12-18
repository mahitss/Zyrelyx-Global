package healer

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"suturehook/gateway/internal/store"
)

func TestOrchestratorLowRiskAutoStagesAndHighRiskNeedsApproval(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	low := newFakeRepo("low")
	engine := fakeEngine{report: Report{Valid: true, BlastRadius: 20, SafeToStage: true, AdversarialChecks: []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
	}{{Name: "empty_object", OK: true}}}}
	orch := &Orchestrator{Store: low, Provider: "deterministic", Engine: engine, Now: func() time.Time { return now }}
	result, err := orch.Heal(context.Background(), "event-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "auto_staged" || result.ApprovalID != "" || low.approvals != 0 {
		t.Fatalf("low result = %#v approvals=%d", result, low.approvals)
	}
	if low.versionStatus != "staged" {
		t.Fatalf("version status = %s", low.versionStatus)
	}
	if !hasAudit(low.audits, "healing.started") || !hasAudit(low.audits, "healing.completed") {
		t.Fatalf("audits = %#v", low.audits)
	}
	var trace []map[string]any
	if err := json.Unmarshal(low.run.AgentTrace, &trace); err != nil || len(trace) < 3 {
		t.Fatalf("trace = %s err=%v", low.run.AgentTrace, err)
	}

	high := newFakeRepo("high")
	orch.Store = high
	result, err = orch.Heal(context.Background(), "event-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "pending_approval" || high.approvals != 1 || high.versionStatus != "pending_approval" {
		t.Fatalf("high result = %#v approvals=%d status=%s", result, high.approvals, high.versionStatus)
	}
	if !hasAudit(high.audits, "healing.pending_approval") {
		t.Fatalf("audits = %#v", high.audits)
	}
}

func hasAudit(entries []store.NewAudit, action string) bool {
	for _, entry := range entries {
		if entry.Action == action {
			return true
		}
	}
	return false
}

func newFakeRepo(tier string) *fakeRepo {
	return &fakeRepo{tier: tier}
}

type fakeEngine struct{ report Report }

func (f fakeEngine) Evaluate(context.Context, []Rule, json.RawMessage, json.RawMessage, int) (Report, error) {
	return f.report, nil
}

type fakeRepo struct {
	tier          string
	run           store.HealingRun
	versionStatus string
	approvals     int
	audits        []store.NewAudit
}

func (f *fakeRepo) GetEvent(context.Context, string) (store.Event, error) {
	return store.Event{
		ID: "event-1", RouteID: "route-1", Status: "dlq",
		RedactedPayload: json.RawMessage(`{"buyer_email":"***@example.com","amount_cents":"129.50"}`),
	}, nil
}

func (f *fakeRepo) GetRouteSummary(context.Context, string) (store.RouteSummary, error) {
	return store.RouteSummary{
		ID: "route-1", Slug: "orders", RiskTier: f.tier,
		ExpectedSchema: json.RawMessage(`{"customer_email":"string","amount_cents":"integer"}`),
	}, nil
}

func (f *fakeRepo) CreateHealingRun(context.Context, string, string) (store.HealingRun, error) {
	f.run = store.HealingRun{ID: "run-1", RouteID: "route-1", TriggerEventID: "event-1", State: "queued", AgentTrace: json.RawMessage(`[]`)}
	return f.run, nil
}

func (f *fakeRepo) UpdateHealingRun(_ context.Context, run store.HealingRun) error {
	f.run = run
	return nil
}

func (f *fakeRepo) CreateTransformVersion(_ context.Context, _ string, _ json.RawMessage, _ json.RawMessage, status string, _ int32) (store.TransformVersion, error) {
	f.versionStatus = status
	return store.TransformVersion{ID: "version-1", Status: status}, nil
}

func (f *fakeRepo) CreateApproval(context.Context, string, string, string) (store.Approval, error) {
	f.approvals++
	return store.Approval{ID: "approval-1", Decision: "pending"}, nil
}

func (f *fakeRepo) AppendAuditLog(_ context.Context, in store.NewAudit) (int64, error) {
	f.audits = append(f.audits, in)
	return int64(len(f.audits)), nil
}
