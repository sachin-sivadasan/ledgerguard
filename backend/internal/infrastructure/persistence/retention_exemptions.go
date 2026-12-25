package persistence

// retentionExempt lists every table that deliberately has no registered
// NamedAuditPruner, mapped to the reason, in its own words, that pruning it
// does not apply. TestEveryTableIsEitherPrunedOrExemptWithAReason requires
// every table the migrations create to be in exactly one of two places: a
// NamedAuditPruner in main.go, or here. An empty or whitespace-only reason
// fails that test on purpose — the point is that nobody can wave a table
// through without writing down why.
//
// A reason here is not automatically a good one. Some of these tables are
// append-only and unpruned for no better reason than that nobody built the
// pruner yet (the processed_webhooks lesson, F-tagged in future.md); those
// say so, and the follow-up is logged in future.md rather than hidden behind
// a reassuring-sounding sentence.
var retentionExempt = map[string]string{
	// --- Current-state tables: one row per real-world entity, mutated in
	// place for its lifetime. Age is not a signal that a row should go; the
	// entity it describes still exists. ---

	"users": "one row per user account; updated in place (plan_tier, role) for as long as the account exists.",

	"apps": "one row per tracked Shopify app; updated in place (name, tracking_enabled), never duplicated.",

	"partner_accounts": "one row per connected Partner API credential; the token is rotated in place, not re-inserted.",

	"subscriptions": "current subscription state per Shopify shop (status, risk_state); every sync rebuilds it in place from transactions, it does not insert a new row per sync.",

	"shops": "one row per myshopify_domain; profile fields (name, logo, currency) are refreshed in place on each sync.",

	"device_tokens": "one row per registered push token; re-registering the same token updates it (UNIQUE on device_token), it does not accumulate.",

	"notification_preferences": "one row per user (UNIQUE user_id); settings are edited in place, never re-inserted.",

	"user_preferences": "one row per user (UNIQUE user_id); dashboard widget choices are edited in place.",

	"api_keys": "revocation is in-place (revoked_at is set, the row stays) so a security review can see which key was used before it was revoked; the set of keys is bounded by how many a user actually creates, not by a sync or background job.",

	"api_subscription_status": "CQRS read model keyed by shopify_gid (UNIQUE idx_api_sub_status_gid); each sync upserts the existing row, it does not insert a new one.",

	"api_usage_status": "CQRS read model keyed by shopify_gid (UNIQUE idx_api_usage_status_gid); each sync upserts the existing row, same shape as api_subscription_status.",

	"billing_subscriptions": "one row per Razorpay subscription a user has started; status/period fields are updated in place as Razorpay's webhooks arrive.",

	"organizations": "one row per org; settings (webhook config, SSO, plan_tier) are edited in place.",

	"org_members": "one row per (org, user) membership (UNIQUE org_id,user_id); role/status changes update that row, they do not add another.",

	"scheduler_runs": "one row per named scheduler (PRIMARY KEY name, Task 7); the watermark is advanced by a conditional UPDATE, never inserted again for the same name.",

	"app_mobile_links": "one row per app (PRIMARY KEY app_id); the iOS/Android store identifiers are edited in place when a developer changes them.",

	// --- Bounded by a real-world event, not by a sync or background job: new
	// rows appear only when something outside the system happens, at a pace
	// nowhere near table-growth-guard territory. ---

	"app_plan_labels": "a new row appears only when a developer actually changes their app's price (UNIQUE app_id,billing_interval,price_cents) or relabels a tier; mid-life price changes are rare real events, not a per-sync insert.",

	"app_reviews": "one row per real Shopify/App-Store review (UNIQUE app_id,source_review_id); re-scraping the same review upserts it in place, growth tracks actual reviews left by actual users.",

	"org_invitations": "one row per invite an org admin actually sends; growth tracks human invite actions, not sync volume, and a status change (ACCEPTED/EXPIRED/REVOKED) updates the existing row.",

	// --- Deliberately kept forever: documented elsewhere as the system's
	// source of truth, where the data has to survive precisely because
	// something else is re-derived from it. ---

	"transactions": "the immutable ledger: CLAUDE.md's Ledger Rebuild Strategy (step 2, 'store raw transactions (immutable)') requires full history to stay so every sync can rebuild subscriptions/snapshots from scratch deterministically. Pruning it would make the rebuild wrong, not just smaller.",

	"daily_metrics_snapshot": "derived, not a log: every sync replays the whole series from transactions and overwrites it, and ResetAppData plus ON DELETE CASCADE both delete it already (ADR-062, F92, see CLAUDE.md §9). An age-based pruner would fight the replay it depends on for trends/forecasting.",

	// --- Append-only and currently unpruned. These are real findings, not
	// settled design: logged to future.md with the migration that created
	// them, same as processed_webhooks was before Task 9 gave it a pruner.
	// This map entry keeps the guard honest about the CURRENT state (no
	// pruner exists yet) without pretending that's fine long-term. ---

	"fx_rates": "append-only by design (ADR-067: 'Never UPDATE: a correction is a new row with a later observed_at') and has no pruner. Unlike processed_webhooks, nobody has registered one yet — logged in future.md (migration 000058).",

	"app_events": "append-only external-event log (UNIQUE app_id,shopify_shop_gid,event_type,occurred_at) with no pruner; nothing currently deletes old rows — logged in future.md (migration 000034).",

	"subscription_events": "append-only lifecycle-transition log kept 'for churn analysis and auditing' with no pruner; it is audit-shaped but was missed by the old name-matching guard because it isn't named *audit* — logged in future.md (migration 000023).",

	"sync_jobs": "append-only job-execution history; rows are updated while a job runs but the row itself is never deleted once the job finishes, and there is no pruner — logged in future.md (migration 000033).",

	"daily_insight": "one new row per app per day forever (UNIQUE app_id,date), never updated once written, and no pruner exists — logged in future.md (migration 000007).",
}
