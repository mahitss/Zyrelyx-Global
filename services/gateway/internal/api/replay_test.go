package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"suturehook/gateway/internal/auth"
	"suturehook/gateway/internal/replay"
	"suturehook/gateway/internal/store"
)

func TestDecisionConflictAndRollback(t *testing.T) {
	id := "11111111-1111-1111-1111-111111111111"
	gate := &gateFake{err: store.ErrAlreadyDecided}
	handler := &Handler{Gate: gate}
	req := httptest.NewRequest(http.MethodPost, "/api/approvals/"+id+"/decision", strings.NewReader(`{"decision":"approved","decided_by":"ada"}`))
	req = req.WithContext(auth.WithActor(req.Context(), "operator-1", "admin"))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("decision status = %d body=%s", rr.Code, rr.Body.String())
	}
	if gate.decidedBy != "operator-1" {
		t.Fatalf("decided_by = %q", gate.decidedBy)
	}

	gate = &gateFake{}
	handler.Gate = gate
	req = httptest.NewRequest(http.MethodPost, "/api/routes/"+id+"/rollback", nil)
	req = req.WithContext(auth.WithActor(req.Context(), "operator-1", "admin"))
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !gate.rolled {
		t.Fatalf("rollback status = %d rolled=%v body=%s", rr.Code, gate.rolled, rr.Body.String())
	}

	handler.Replay = replayFake{err: store.ErrInvalidState}
	req = httptest.NewRequest(http.MethodPost, "/api/routes/"+id+"/transforms/"+id+"/replay", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("replay status = %d body=%s", rr.Code, rr.Body.String())
	}
}

type gateFake struct {
	err       error
	rolled    bool
	decidedBy string
}

func (g *gateFake) DecideApproval(_ context.Context, _ string, in store.DecisionInput) error {
	g.decidedBy = in.DecidedBy
	return g.err
}
func (g *gateFake) RollbackRouteTransform(context.Context, string, string) error {
	g.rolled = true
	return nil
}

type replayFake struct{ err error }

func (r replayFake) Replay(context.Context, string, string) (replay.Result, error) {
	return replay.Result{}, r.err
}
