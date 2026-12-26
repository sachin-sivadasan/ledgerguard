package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// ?force=true on the daily-summary trigger must survive the publish hop and
// must be distinguishable in the audit record from an ordinary trigger — the
// whole reason to add force is to let an operator deliberately re-send past
// the sent_notifications claim, and the record of who did that must say so,
// not look identical to a routine (deduped) trigger.
func TestAdminTriggers_DailySummaryForceParam(t *testing.T) {
	cases := []struct {
		name      string
		target    string
		wantForce bool
	}{
		{"omitted defaults to false", "/?hour=8", false},
		{"explicit false", "/?hour=8&force=false", false},
		{"explicit true", "/?hour=8&force=true", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pub := &capturingPublisher{jobID: "trigger-123"}
			auditor := &recordingAuditor{}
			h := NewAdminHandler(&mockAdminRepository{}).
				WithAuditor(auditor).
				WithTriggerPublisher(pub)

			rec := httptest.NewRecorder()
			h.TriggerDailySummary(rec, adminReq(t, http.MethodPost, tc.target, testAdmin()))

			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
			}

			if len(pub.params) != 1 {
				t.Fatalf("published %d triggers, want 1", len(pub.params))
			}
			if got := pub.params[0]["force"]; got != tc.wantForce {
				t.Errorf("published params[\"force\"] = %v, want %v", got, tc.wantForce)
			}

			// The audit row is what makes a forced re-send distinguishable
			// after the fact from a routine trigger — same action
			// (AuditActionAdminTriggerSummary), but its recorded details
			// must carry the force flag an operator actually used.
			if len(auditor.rows) != 1 {
				t.Fatalf("audited %d rows, want 1", len(auditor.rows))
			}
			if got := auditor.rows[0].details["force"]; got != tc.wantForce {
				t.Errorf("audited details[\"force\"] = %v, want %v — the audit record does not "+
					"distinguish a forced re-send from a routine one", got, tc.wantForce)
			}
		})
	}
}

// An unparseable force value is rejected before anything is published, same
// rule as the existing hour/lookback_days validation.
func TestAdminTriggers_RejectsBadForceParam(t *testing.T) {
	pub := &capturingPublisher{jobID: "trigger-123"}
	h := NewAdminHandler(&mockAdminRepository{}).
		WithAuditor(&recordingAuditor{}).
		WithTriggerPublisher(pub)

	rec := httptest.NewRecorder()
	h.TriggerDailySummary(rec, adminReq(t, http.MethodPost, "/?force=maybe", testAdmin()))

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if len(pub.kinds) != 0 {
		t.Error("published a trigger despite an unparseable force value")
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

// A full queue is 503, not 502 and emphatically not 202. Nothing is broken —
// the scheduler role is simply not draining — and "accepted" would be a lie
// about a trigger that was refused.
func TestAdminTriggers_FullQueueIs503(t *testing.T) {
	pub := &capturingPublisher{err: fmt.Errorf("%w: 100 queued, cap 100", ErrAdminTriggerQueueFull)}
	h := NewAdminHandler(&mockAdminRepository{}).
		WithAuditor(&recordingAuditor{}).
		WithTriggerPublisher(pub)

	rec := httptest.NewRecorder()
	h.TriggerDailySummary(rec, adminReq(t, http.MethodPost, "/", testAdmin()))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when the trigger queue is full: %s",
			rec.Code, rec.Body.String())
	}
}

// The audit row written to authorize the trigger describes an action that then
// did not happen. A trail saying an operator triggered a job that never existed
// is a false record, so the failure is recorded too.
func TestAdminTriggers_PublishFailureIsAlsoRecorded(t *testing.T) {
	auditor := &recordingAuditor{}
	pub := &capturingPublisher{err: errors.New("redis is gone")}
	h := NewAdminHandler(&mockAdminRepository{}).
		WithAuditor(auditor).
		WithTriggerPublisher(pub)

	rec := httptest.NewRecorder()
	h.TriggerDailyCatchup(rec, adminReq(t, http.MethodPost, "/?lookback_days=4", testAdmin()))

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if len(auditor.rows) != 2 {
		t.Fatalf("a failed publish wrote %d audit rows, want 2 (the authorization "+
			"and the outcome); one row alone says the trigger happened", len(auditor.rows))
	}

	outcome := auditor.rows[1]
	if published, ok := outcome.details["published"].(bool); !ok || published {
		t.Errorf("the second row does not record published=false: %v", outcome.details)
	}
	if outcome.details["error"] == nil {
		t.Errorf("the second row does not name the cause: %v", outcome.details)
	}
	if outcome.details["lookback_days"] == nil {
		t.Errorf("the second row dropped the parameters: %v", outcome.details)
	}
	if outcome.action != auditor.rows[0].action {
		t.Errorf("the outcome row uses action %v, want the same action as the "+
			"authorization row %v", outcome.action, auditor.rows[0].action)
	}
}
