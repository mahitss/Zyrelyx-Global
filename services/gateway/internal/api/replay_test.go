package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"suturehook/gateway/internal/replay"
	"suturehook/gateway/internal/store"
)

func TestDecisionConflictAndRollback(t *testing.T) {
	id := "11111111-1111-1111-1111-111111111111"
	handler := &Handler{Gate: &gateFake{err: store.ErrAlreadyDecided}}
	req := httptest.NewRequest(http.MethodPost, "/api/approvals/"+id+"/decision", strings.NewReader(`{"decision":"approved","decided_by":"ada"}`))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("decision status = %d body=%s", rr.Code, rr.Body.String())
	}

	gate := &gateFake{}
	handler.Gate = gate
	req = httptest.NewRequest(http.MethodPost, "/api/routes/"+id+"/rollback", nil)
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
	err    error
	rolled bool
}

func (g *gateFake) DecideApproval(context.Context, string, store.DecisionInput) error { return g.err }
func (g *gateFake) RollbackRouteTransform(context.Context, string, string) error {
	g.rolled = true
	return nil
}

type replayFake struct{ err error }

func (r replayFake) Replay(context.Context, string, string) (replay.Result, error) {
	return replay.Result{}, r.err
}
