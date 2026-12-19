package healer

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
)

// AutoStageMaxScore is the blast-radius ceiling for low-risk automatic staging.
const AutoStageMaxScore = 35

// ErrNotQuarantined means the event is not in the DLQ.
var ErrNotQuarantined = errors.New("event is not quarantined")

// Repository is the persistence used by the state machine.
type Repository interface {
	GetEvent(ctx context.Context, id string) (store.Event, error)
	GetRouteSummary(ctx context.Context, id string) (store.RouteSummary, error)
	CreateHealingRun(ctx context.Context, routeID, eventID string) (store.HealingRun, error)
	UpdateHealingRun(ctx context.Context, run store.HealingRun) error
	CreateTransformVersion(ctx context.Context, routeID string, rules, report json.RawMessage, status string, score int32) (store.TransformVersion, error)
	CreateApproval(ctx context.Context, runID, versionID, routeID string) (store.Approval, error)
	AppendAuditLog(ctx context.Context, in store.NewAudit) (int64, error)
}

// Result is returned to the control API.
type Result struct {
	HealingRunID string `json:"healing_run_id"`
	State        string `json:"state"`
	TransformID  string `json:"transform_version_id,omitempty"`
	ApprovalID   string `json:"approval_id,omitempty"`
	BlastRadius  int    `json:"blast_radius_score"`
}

// Orchestrator runs contract diff, synthesis, verification, and the policy gate.
type Orchestrator struct {
	Store    Repository
	Provider string
	APIKey   string
	Model    string
	Engine   Evaluator
	Events   ws.Publisher
	Now      func() time.Time
}

// Heal executes one run to a terminal state.
func (o *Orchestrator) Heal(ctx context.Context, eventID string) (Result, error) {
	event, err := o.Store.GetEvent(ctx, eventID)
	if err != nil {
		return Result{}, err
	}
	if event.Status != "dlq" {
		return Result{}, ErrNotQuarantined
	}
	route, err := o.Store.GetRouteSummary(ctx, event.RouteID)
	if err != nil {
		return Result{}, err
	}
	run, err := o.Store.CreateHealingRun(ctx, route.ID, event.ID)
	if err != nil {
		return Result{}, err
	}
	o.audit(ctx, "healing.started", run.ID, map[string]any{"route_id": route.ID, "event_id": event.ID})
	trace := []map[string]any{}
	stamp := o.now()
	diff, err := ContractDiff(event.RedactedPayload, route.ExpectedSchema)
	if err != nil {
		return o.fail(ctx, run, trace, "contract diff failed")
	}
	trace = append(trace, map[string]any{"step": "contract_diff", "at": stamp, "diff": diff})
	run.State = "contract_diff"
	run.AgentTrace = mustJSON(trace)
	if err := o.Store.UpdateHealingRun(ctx, run); err != nil {
		return Result{}, err
	}

	synthesis, err := Synthesize(ctx, SynthesizeInput{
		Provider: o.Provider,
		APIKey:   o.APIKey,
		Model:    o.Model,
		Redacted: event.RedactedPayload,
		Schema:   route.ExpectedSchema,
		Diff:     diff,
	})
	if err != nil {
		return o.fail(ctx, run, trace, "synthesis failed")
	}
	trace = append(trace, map[string]any{
		"step": "synthesizing", "at": o.now(), "provider": synthesis.Provider, "fallback": synthesis.Fallback, "rules": synthesis.Rules,
	})
	run.State = "synthesizing"
	run.AgentTrace = mustJSON(trace)
	if err := o.Store.UpdateHealingRun(ctx, run); err != nil {
		return Result{}, err
	}

	if o.Engine == nil {
		return o.fail(ctx, run, trace, "policy engine is not configured")
	}
	report, err := o.Engine.Evaluate(ctx, synthesis.Rules, event.RedactedPayload, route.ExpectedSchema, fieldCount(route.ExpectedSchema))
	if err != nil {
		return o.fail(ctx, run, trace, "verification failed")
	}
	trace = append(trace, map[string]any{
		"step": "verifying", "at": o.now(), "valid": report.Valid, "blast_radius_score": report.BlastRadius, "safe_to_stage": report.SafeToStage,
	})
	run.State = "verifying"
	run.AgentTrace = mustJSON(trace)
	if err := o.Store.UpdateHealingRun(ctx, run); err != nil {
		return Result{}, err
	}

	rulesJSON := mustJSON(synthesis.Rules)
	reportJSON := mustJSON(report)
	adversarialOK := true
	for _, check := range report.AdversarialChecks {
		if !check.OK {
			adversarialOK = false
		}
	}
	if !report.Valid || !adversarialOK {
		version, err := o.Store.CreateTransformVersion(ctx, route.ID, rulesJSON, reportJSON, "rejected", int32(report.BlastRadius))
		if err != nil {
			return Result{}, err
		}
		return o.finish(ctx, run, trace, "failed", version.ID, "", report.BlastRadius, "verification rejected the transform")
	}

	auto := route.RiskTier == "low" && report.BlastRadius <= AutoStageMaxScore
	versionStatus := "pending_approval"
	state := "pending_approval"
	if auto {
		versionStatus = "staged"
		state = "auto_staged"
	}
	version, err := o.Store.CreateTransformVersion(ctx, route.ID, rulesJSON, reportJSON, versionStatus, int32(report.BlastRadius))
	if err != nil {
		return Result{}, err
	}
	approvalID := ""
	if !auto {
		approval, err := o.Store.CreateApproval(ctx, run.ID, version.ID, route.ID)
		if err != nil {
			return Result{}, err
		}
		approvalID = approval.ID
	}
	return o.finish(ctx, run, trace, state, version.ID, approvalID, report.BlastRadius, "")
}

func (o *Orchestrator) finish(ctx context.Context, run store.HealingRun, trace []map[string]any, state, versionID, approvalID string, score int, message string) (Result, error) {
	now := o.now()
	trace = append(trace, map[string]any{"step": state, "at": now})
	run.State = state
	run.AgentTrace = mustJSON(trace)
	run.ProposedTransformID = versionID
	run.ErrorMessage = message
	run.CompletedAt = &now
	if err := o.Store.UpdateHealingRun(ctx, run); err != nil {
		return Result{}, err
	}
	action := "healing.failed"
	if state == "auto_staged" {
		action = "healing.completed"
	}
	if state == "pending_approval" {
		action = "healing.pending_approval"
	}
	o.audit(ctx, action, run.ID, map[string]any{"state": state, "transform_version_id": versionID, "approval_id": approvalID})
	if o.Events != nil {
		o.Events.Publish(ws.Event{Type: "healing.updated", At: now, RouteID: run.RouteID, EventID: run.TriggerEventID, Status: state})
	}
	return Result{HealingRunID: run.ID, State: state, TransformID: versionID, ApprovalID: approvalID, BlastRadius: score}, nil
}

func (o *Orchestrator) fail(ctx context.Context, run store.HealingRun, trace []map[string]any, message string) (Result, error) {
	return o.finish(ctx, run, trace, "failed", "", "", 0, message)
}

func (o *Orchestrator) audit(ctx context.Context, action, runID string, metadata map[string]any) {
	raw := mustJSON(metadata)
	_, _ = o.Store.AppendAuditLog(ctx, store.NewAudit{
		Actor: "healer", Action: action, ResourceType: "healing_run", ResourceID: runID, Metadata: raw,
	})
}

func (o *Orchestrator) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now().UTC()
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func fieldCount(schema json.RawMessage) int {
	var obj map[string]json.RawMessage
	if json.Unmarshal(schema, &obj) != nil {
		return 0
	}
	if types, ok := obj["types"]; ok {
		var typed map[string]any
		if json.Unmarshal(types, &typed) == nil {
			return len(typed)
		}
	}
	n := 0
	for key := range obj {
		if key != "required" && key != "types" {
			n++
		}
	}
	return n
}
