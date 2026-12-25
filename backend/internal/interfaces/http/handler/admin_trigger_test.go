package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The two admin trigger endpoints used to call the schedulers in-process and
// return their counts. Under the role split (ROLE=api / worker / scheduler) the
// scheduler handles are nil in the process that serves /admin, so the only way
// the trigger works at all is by publishing it to the process that does run the
// schedulers.
//
// These tests pin the publish contract at the handler: the request returns 202
// with a job id and NEVER runs the scheduler itself.

// capturingPublisher records what the handler published.
type capturingPublisher struct {
	jobID  string
	err    error
	kinds  []string
	params []map[string]any
}

func (p *capturingPublisher) PublishAdminTrigger(_ context.Context, kind string,
	params map[string]any) (string, error) {
	if p.err != nil {
		return "", p.err
	}
	p.kinds = append(p.kinds, kind)
	p.params = append(p.params, params)
	return p.jobID, nil
}

func TestAdminTriggers_PublishAndReturn202(t *testing.T) {
	cases := []struct {
		name      string
		target    string
		call      func(*AdminHandler, http.ResponseWriter, *http.Request)
		wantKind  string
		wantParam string
		wantValue float64
	}{
		{"daily summary", "/?hour=8", (*AdminHandler).TriggerDailySummary,
			AdminTriggerKindDailySummary, "hour", 8},
		{"daily catchup", "/?lookback_days=5", (*AdminHandler).TriggerDailyCatchup,
			AdminTriggerKindDailyCatchup, "lookback_days", 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pub := &capturingPublisher{jobID: "trigger-123"}
			h := NewAdminHandler(&mockAdminRepository{}).
				WithAuditor(&recordingAuditor{}).
				WithTriggerPublisher(pub)

			rec := httptest.NewRecorder()
			tc.call(h, rec, adminReq(t, http.MethodPost, tc.target, testAdmin()))

			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want 202 (the work is handed to the "+
					"scheduler role, not done in the request): %s",
					rec.Code, rec.Body.String())
			}

			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v (%s)", err, rec.Body.String())
			}
			if body["job_id"] != "trigger-123" {
				t.Errorf("job_id = %v, want the published id", body["job_id"])
			}
			if body["kind"] != tc.wantKind {
				t.Errorf("kind = %v, want %q", body["kind"], tc.wantKind)
			}

			if len(pub.kinds) != 1 {
				t.Fatalf("published %d triggers, want exactly 1", len(pub.kinds))
			}
			if pub.kinds[0] != tc.wantKind {
				t.Errorf("published kind = %q, want %q", pub.kinds[0], tc.wantKind)
			}
			// The parameter must survive the hop — a trigger that loses its
			// hour or its lookback window runs the wrong job silently.
			got, ok := pub.params[0][tc.wantParam]
			if !ok {
				t.Fatalf("published params %v carry no %q", pub.params[0], tc.wantParam)
			}
			if n, _ := got.(int); float64(n) != tc.wantValue {
				t.Errorf("published %s = %v, want %v", tc.wantParam, got, tc.wantValue)
			}
		})
	}
}

// No publisher configured is a 503, the same answer the missing scheduler used
// to give: not wired is not a reason to pretend the trigger ran.
func TestAdminTriggers_WithoutPublisherAre503(t *testing.T) {
	h := NewAdminHandler(&mockAdminRepository{}).WithAuditor(&recordingAuditor{})

	for _, call := range []func(*AdminHandler, http.ResponseWriter, *http.Request){
		(*AdminHandler).TriggerDailySummary,
		(*AdminHandler).TriggerDailyCatchup,
	} {
		rec := httptest.NewRecorder()
		call(h, rec, adminReq(t, http.MethodPost, "/", testAdmin()))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", rec.Code)
		}
	}
}

// A publish that fails is reported, not swallowed into a 202 the operator will
// read as "it is running".
func TestAdminTriggers_PublishFailureIsReported(t *testing.T) {
	pub := &capturingPublisher{err: errors.New("redis is gone")}
	h := NewAdminHandler(&mockAdminRepository{}).
		WithAuditor(&recordingAuditor{}).
		WithTriggerPublisher(pub)

	rec := httptest.NewRecorder()
	h.TriggerDailyCatchup(rec, adminReq(t, http.MethodPost, "/", testAdmin()))

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 when the trigger could not be published", rec.Code)
	}
}

// The trigger is a cross-tenant mutating action, so it keeps auditOrRefuse's
// rule: an unrecordable action does not run. Pinned here because the publish
// path is new code and the audit call is one line inside it.
func TestAdminTriggers_RefusedWhenUnauditable(t *testing.T) {
	pub := &capturingPublisher{jobID: "trigger-123"}
	h := NewAdminHandler(&mockAdminRepository{}).
		WithAuditor(&recordingAuditor{err: errors.New("audit table is gone")}).
		WithTriggerPublisher(pub)

	rec := httptest.NewRecorder()
	h.TriggerDailySummary(rec, adminReq(t, http.MethodPost, "/", testAdmin()))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 when the action cannot be recorded", rec.Code)
	}
	if len(pub.kinds) != 0 {
		t.Fatalf("published %d triggers despite the audit write failing", len(pub.kinds))
	}
}

// Bad input is still rejected before anything is published.
func TestAdminTriggers_RejectBadParamsBeforePublishing(t *testing.T) {
	cases := []struct {
		target string
		call   func(*AdminHandler, http.ResponseWriter, *http.Request)
	}{
		{"/?hour=99", (*AdminHandler).TriggerDailySummary},
		{"/?lookback_days=0", (*AdminHandler).TriggerDailyCatchup},
		{"/?lookback_days=31", (*AdminHandler).TriggerDailyCatchup},
	}

	for _, tc := range cases {
		pub := &capturingPublisher{jobID: "trigger-123"}
		h := NewAdminHandler(&mockAdminRepository{}).
			WithAuditor(&recordingAuditor{}).
			WithTriggerPublisher(pub)

		rec := httptest.NewRecorder()
		tc.call(h, rec, adminReq(t, http.MethodPost, tc.target, testAdmin()))

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", tc.target, rec.Code)
		}
		if len(pub.kinds) != 0 {
			t.Errorf("%s: published a trigger for invalid input", tc.target)
		}
	}
}
