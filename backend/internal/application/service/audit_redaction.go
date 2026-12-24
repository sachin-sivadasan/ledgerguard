package service

import "github.com/sachin-sivadasan/ledgerguard/pkg/redact"

// RedactErrorForAudit strips credential-shaped substrings from an error message
// before it is stored in the audit log.
//
// The patterns moved to pkg/redact on 2026-12-24 so the live sync-failure path
// could use them too. They were written for THIS function, which has exactly
// one caller — LogSyncFailed — and LogSyncFailed has no callers at all, while
// sync_jobs.error_message was being written raw from ten places. The redaction
// was guarding the path nobody used.
//
// Kept as a name because the audit call site and its tests read better for it,
// and because deleting it would quietly drop the test that proves the CALL SITE
// redacts (TestLogSyncFailed_RedactsBeforeStoring) rather than just the
// function.
func RedactErrorForAudit(msg string) string {
	return redact.Error(msg)
}
