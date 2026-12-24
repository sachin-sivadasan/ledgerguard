# Shopify webhook ingress

Verified against ledgerguard@5a066fb, 2026-12-24.

**This chain explains what a Shopify webhook is allowed to change in LedgerGuard, and what
had to be true for it to be allowed — given that a Shopify webhook, as received here, says
which *shop* it concerns and never which *app*.** Five endpoints are mounted outside the
authenticated router; two of them mutate subscription state, two are built and deliberately
inert, and one dispatches to the other four. If you read one section, read *Nobody asked
Shopify to send these*: it settles whether any of this is a live path or an unused door, and
the answer governs how you read every step below.

This chain starts where the sync pipeline stops: the Partner API is poll-only and
[`sync-pipeline.md`](sync-pipeline.md) covers the scheduled path. Webhooks exist because a
cancellation is worth knowing before tonight. The risk vocabulary the writes below assign is
derived in [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md) and is not re-derived here.

```
① WANT: a partner learns a store cancelled without waiting for tonight's sync
        └─ need: a channel Shopify can push on, because the Partner API is poll-only and
                 the only scheduled run is the 03:00 catch-up
           ⟹ ADD: five routes under /webhooks/shopify, mounted OUTSIDE the authenticated
                  router — a sender holds no session and cannot be given one
                  backend/internal/interfaces/http/router/router.go:137-145
                  ⚠ The comment above the group reads "no auth - validated via HMAC"
                    (:136). No handler validates an HMAC — see ⑬. The comment is the
                    only place the validation exists.

② WANT: one deployment serves every topic Shopify might send, not one service per topic
        └─ need: a dispatcher keyed on something in the request, since four of the five
                 routes are topic-specific and the fifth must serve the rest
           ⟹ ADD: ProcessEvent — a switch over four topic strings, defaulting to a log
                  backend/internal/application/service/webhook_service.go:521-534
                  ⚠ Only the generic route reaches it; the four specific routes call
                    their handler directly, so the dispatcher and the routes are two
                    independent spellings of the same table.

③ WANT: the handler knows which shop the delivery is about
        └─ need: an identity on the request, since the payloads differ per topic and only
                 some of them name the shop
           ⟹ ADD: WebhookEvent.ShopID, read from X-Shopify-Shop-Domain by all five
                  handlers
                  backend/internal/interfaces/http/handler/webhook.go:39, :57, :87, :111,
                  :135, :159
                  ⚠ Unvalidated. It is the scope in ⑤ and it is a header the caller
                    chooses.

④ WANT: the handler knows which APP the delivery is about
        └─ need: an app identity on the request — and Shopify does not put one there. The
                 delivery carries a per-delivery UUID (X-Shopify-Webhook-Id) and an API
                 version, neither of which identifies an app
           ⟹ ADD (NOT BUILT): appGIDFromWebhook, which returns "" and logs that the
                  handler cannot act, naming F74
                  backend/internal/application/service/webhook_service.go:368-375
                  ⚠ This is the hinge of the whole chain. ⑧ and ⑨ consume it, and an
                    empty GID matches no row (FindAllByPartnerAppID filters
                    WHERE partner_app_id = $1, app_repository.go:226-235), so both are
                    inert BY CONSTRUCTION, not by accident.
                  ⚠ What F80 fixed was the silence, not the inertness. The field was
                    called AppID and documented "Shopify app GID"; no caller ever put one
                    in it, and both handlers looked apps up by it. The rename to
                    WebhookID plus this function make the gap loud. The handlers still do
                    nothing.

⑤ WANT: a webhook cannot mutate a subscription belonging to someone else
        └─ need: a scope to check the named subscription against — and the app is
                 unavailable (④), so the shop domain is the only one left
           ⟹ ADD: subscriptionForEvent — resolve by GID, then require a case-insensitive
                  match on myshopify_domain, returning (nil, nil) when it cannot apply
                  backend/internal/application/service/webhook_service.go:233-265
                  ⚠ FindByShopifyGID has NO tenant filter — it resolves by GID across the
                    whole table (persistence/subscription_repository.go:176-187). Since
                    migration 000045 a subscription GID is unique only per app, so the
                    one strings.EqualFold at :256 is the entire thing standing between a
                    delivery and another tenant's row.
                  ⚠ An empty ShopID is treated as unverifiable and refused (:249-254) —
                    the generic path is the one that can omit it.

⑥ WANT: a status Shopify reports is believed
        └─ need: the status to be one the risk classifier can read, since Shopify's
                 AppSubscription enum is wider than the five statuses modelled here
           ⟹ ADD: NormalizeShopifyStatus, and a REFUSAL when it does not map — the row
                  keeps the last status we understood
                  backend/internal/domain/valueobject/subscription_status.go:57
                  refused at backend/internal/application/service/webhook_service.go:300-308
                  ⚠ payload.Status used to be assigned verbatim, so a DECLINED webhook —
                    a payment failure — wrote a status that then parsed to ACTIVE and
                    read as SAFE (F131). Refusing is the safe direction: the next sync
                    reconciles from events.

⑦ WANT: the risk state a page shows agrees with the status a webhook just wrote
        └─ need: the webhook to use the same classifier the sync uses, or the two disagree
                 about the same store
           ⟹ ADD: sub.RiskState = sub.RiskFromStatusAndTiming(now)
                  backend/internal/application/service/webhook_service.go:318
                  ⚠ This was a hand-rolled switch mapping FROZEN to TWO_CYCLES_MISSED
                    while the canonical engine maps it to AT LEAST ONE_CYCLE_MISSED — and
                    it had no default, so an unhandled status changed Status and left
                    RiskState on its previous value (F135, ADR-058).

⑧ WANT: a store that reinstalls stops looking churned
        └─ need: the install event to find the subscription the previous install left
                 behind, which needs the app (④)
           ⟹ ADD: ProcessAppInstalled — PENDING + SAFE + Restore() on a row previously
                  UNINSTALLED or CANCELLED
                  backend/internal/application/service/webhook_service.go:139-226
                  ⚠ UNREACHABLE. Its first act is the ④ lookup, which matches nothing.
                    The code is correct and runs for no delivery.

⑨ WANT: a store that uninstalls stops being counted as a payer
        └─ need: the same app identity, for the same reason
           ⟹ ADD: ProcessAppUninstalled — UNINSTALLED + CHURNED + SoftDelete()
                  backend/internal/application/service/webhook_service.go:378-441
                  ⚠ UNREACHABLE, by ④.
                  ⚠ It is the only writer of SoftDelete on this path, so the soft-delete
                    resurrection behaviour F75 fixed in the sync has no producer here.

⑩ WANT: a failed payment shows up before the store is 30 days overdue
        └─ need: a rule the delivery alone can drive, since a billing-failure event
                 carries no new charge date to re-time against
           ⟹ ADD: a transition ladder — SAFE→ONE_CYCLE_MISSED→TWO_CYCLES_MISSED→CHURNED,
                  one rung per delivery
                  backend/internal/application/service/webhook_service.go:474-481
                  ⚠ FINDING (F146, S2): this is the ⑦ defect surviving in the sibling
                    handler, and it is wrong before any security framing. Shopify dunning
                    emits SEVERAL legitimate failures over days for one declined card, so
                    three of them churn a paying store — 60 days before the canonical
                    rule would, and in direct contradiction of the 30-day grace that
                    exists to absorb Shopify's retry window
                    (domain/entity/subscription.go:177-178).
                  ⚠ A classifier is idempotent; a transition is not. ⑫ and ⑪ then fire on
                    the change, and neither is retractable.

⑪ WANT: the partner is told, rather than finding out on the dashboard next week
        └─ need: a push of its own, since the whole point of ① was not waiting
           ⟹ ADD: sendRiskChangeNotification, fired on any risk change from ⑨ or ⑩
                  backend/internal/application/service/webhook_service.go:538
                  wired only when partnerRepo AND notificationService both exist
                  backend/cmd/server/main.go:714-716
                  ⚠ Optional by construction — degradation-policy covers the pattern. A
                    deployment without it loses the alert silently.
                  ⚠ Not retractable. ⑩'s escalation sends a real churn alert that no
                    later sync withdraws.

⑫ WANT: there is a record of what a webhook changed, afterwards
        └─ need: a write that survives the ledger rebuild, because the subscription row
                 itself is recomputed every sync
           ⟹ ADD: subscription_events rows via NewSubscriptionEvent, written by ⑦, ⑧, ⑨
                  and ⑩
                  backend/internal/application/service/webhook_service.go:484-498 and the
                  three siblings
                  ⚠ This path is the ONLY writer of subscription_events anywhere in the
                    tree. Nothing else produces a row, so with ⑧ and ⑨ inert the table is
                    fed by ⑦ and ⑩ alone.
                  ⚠ It is also genuinely unrecoverable — no sync re-derives an event
                    history (durability-and-recovery §0). So ⑩'s row, which carries the
                    payload's error_code and error_message VERBATIM (:485), is permanent
                    in a way the risk_state column is not: the column is overwritten by
                    the next rebuild (risk_state = EXCLUDED.risk_state,
                    persistence/subscription_repository.go:56), the event is not.

⑬ WANT: a delivery that did not come from Shopify changes nothing
        └─ need: a shared secret per app and a signature check, because ① put these
                 endpoints outside authentication deliberately
           ⟹ ADD (NOT BUILT): ValidateHMAC and RegisterWebhookSecret exist and have ZERO
                  callers tree-wide, tests included
                  backend/internal/application/service/webhook_service.go:123, :118
                  ⚠ RegisterWebhookSecret is the only writer of the map ValidateHMAC
                    reads, so even if the check were wired it would return false for
                    every app — the secret store is permanently empty.
                  ⚠ The generic handler READS X-Shopify-Hmac-Sha256 and warns when it is
                    absent, then proceeds either way (handler/webhook.go:40, :48-52, with
                    the reason recorded in-line: "In production, validate HMAC ... For now,
                    we log but don't reject to support development"). The four specific
                    handlers do not read the header at all.
                  ⚠ So ⑤'s domain equality is not a layer of defence on top of
                    authentication. It is the only check there is.

⑭ WANT: Shopify actually delivers to ①
        └─ need: a webhook subscription registered against the app, since Shopify sends
                 only where it has been told to
           ⟹ ADD (NOT BUILT): nothing. There is no webhookSubscriptionCreate, no topic
                  registration, and no caller of ⑬'s RegisterWebhookSecret anywhere in
                  the repository.
                  ⚠ See the centrepiece. This is what makes ① a door rather than a path.

CONSUMER: the subscription row itself, read by every surface that shows risk or status
          (handler/risk_handler.go, store_handler.go — both using the PERSISTED value and
          explicitly not re-running the engine); the partner, via ⑪; and
          subscription_events, read by SubscriptionDetailService for the risk timeline
          (application/service/subscription_detail_service.go:61) and by the chat GraphQL
          resolver (chat/graphql/resolver.go:20). The public Revenue API read model is NOT
          republished by this path — a webhook-written status reaches API consumers only
          after the next sync's status_sync wave.
```

## Nobody asked Shopify to send these

The question this document exists for is whether the endpoints in ① are a live ingestion
path or an unused door. **They are a door.** Nothing in the repository ever registers a
webhook subscription with Shopify: there is no `webhookSubscriptionCreate` call, no topic
registration, and no caller of `RegisterWebhookSecret` — the function whose map is the only
place a signing secret could come from.

Three things follow, and they are easy to get backwards:

**It does not make the endpoints harmless.** They are routed, the handler is constructed
whenever the database is up (`main.go:706-717`), and two of them mutate subscription state
and fire an unretractable alert. An endpoint nobody legitimately calls, with no signature
check, is strictly worse than one that is called — because any delivery that does arrive is
by definition not from a configured integration.

**It does change what F146 is.** The at-least-once retry argument needs a real producer, and
there is none; a duplicate delivery is possible but not routine. What survives without a
producer is the correctness defect: the ladder in ⑩ is the wrong rule whatever delivers to
it, and the moment registration *is* wired, a single declined card walks a paying store to
CHURNED in three legitimate events. **Wiring ⑭ before fixing ⑩ turns a dormant defect into a
live one.**

**And it explains why ④ reads the way it does.** An unregistered webhook could not carry an
app identity even in principle, because nothing chose which app to register it for. F74 is
not a missing header — it is the absence of the step that would have decided what the header
should say. A per-app endpoint or a per-app secret both answer ④ and ⑬ at once, which is why
those two findings are one decision and not two.

*A note on what is checked, because the shape invites the wrong reading.* ⑤ looks like
tenant scoping layered on authentication. There is no authentication (⑬), and
`FindByShopifyGID` has no tenant filter, so a single case-insensitive string comparison on a
caller-supplied header is the whole boundary. That is a defensible design for a *verified*
sender and nothing at all for an unverified one.

## Detail

<details><summary>④ — why there is no app identity, and what the field used to claim</summary>

`WebhookEvent` had a field called `AppID`, documented as "Shopify app GID". Four handlers
set it from `X-Shopify-Webhook-Id` (a per-delivery UUID) and the generic one set it from
`X-Shopify-API-Version`. Two handlers then resolved apps by it against
`apps.partner_app_id`, a column holding `gid://partners/App/N`, so neither could ever match.

The install handler's event recording, the uninstall handler's soft delete, its lifecycle
event and its churn notification were therefore all unreachable — the finding was F80, and
its mechanism was a field whose *name* asserted something no caller supplied.

The rename to `WebhookID`, the doc comment saying it is "NOT an app identity and must never
be used as one", and `appGIDFromWebhook`'s explicit warning are what shipped. They convert a
silent miss into a logged refusal. **They do not make the handlers work**, and the steps say
so where a reader will see it rather than only here.

</details>

<details><summary>⑩ — the ladder, and why it is not simply a seventh opinion</summary>

Every other risk write on this path either calls the canonical classifier (⑦) or assigns a
fixed terminal value that agrees with it by construction (⑧, ⑨). ⑩ is the only rule on the
webhook surface that decides from the *current state* rather than from the store's facts.

That shape fails on repetition in a way a classifier cannot. `RiskFromStatusAndTiming` run
three times gives one answer; the ladder run three times gives three. Shopify's dunning
behaviour supplies exactly that repetition legitimately, which is why this is a correctness
defect first and an unauthenticated-endpoint problem second.

The grace period it contradicts is explicit and reasoned in the code it bypasses: 30 days
past due is still SAFE because that window "absorbs Shopify's own retry window"
(`domain/entity/subscription.go:177-178`). The ladder reaches CHURNED inside that window.

</details>

<details><summary>⑫ — the one table on this path that a re-sync cannot rebuild</summary>

`daily_metrics_snapshot` is a derived cache and `subscriptions` is rebuilt from transactions
every sync (ADR-062, ADR-054). `subscription_events` is neither. No sync re-derives an event
history, and this path is its only producer, so the rows written here are the only record of
what a webhook did — and they are listed as unrecoverable in
[`durability-and-recovery.md`](durability-and-recovery.md) §0.

The consequence for ⑩ is the one worth carrying: the `risk_state` it corrupts is overwritten
by the next rebuild, so the *column* self-heals. The event row, carrying `error_code` and
`error_message` straight from the payload, does not. Neither does ⑪'s alert. **The durable
damage on this path is the record and the notification, not the state.**

</details>

<details><summary>⑬ — HMAC, and the comment that is the only place it exists</summary>

`ValidateHMAC` is a correct implementation: HMAC-SHA256 over the raw body, base64, compared
with `hmac.Equal`. It is unreachable, and the map it reads has no writer with a caller, so it
would answer `false` universally even if called.

Three records in the repository describe a validation that does not run: the route group's
comment "no auth - validated via HMAC" (`router.go:136`), the generic handler's in-line
"In production, validate HMAC using the webhook secret / For now, we log but don't reject to
support development" (`handler/webhook.go:48-49`), and the function's own doc comment. The
second of those is the honest one — it records a deliberate development-time choice and its
reason. The first reads as a statement of fact and is not.

</details>

<details><summary>Why every handler answers 200, including on failure</summary>

All five return `http.StatusOK` unconditionally, and the generic one does so explicitly after
a processing error, with the reason recorded: "Return 200 to prevent Shopify from retrying"
(`handler/webhook.go:66-68`).

This is a real trade-off, not an oversight: a 500 invites redelivery, and with no idempotency
on this path (nothing reads `WebhookID` except a log field) a redelivery of ⑩ is a second
escalation. Answering 200 is the correct choice *given* the missing dedup, and it is also why
Shopify's retry mechanism cannot be the thing that corrupts a store — a point F146's first
draft got wrong.

The cost is that a genuine processing failure is invisible to the sender, and the only record
is a log line.

</details>

## The reusable core = 7 pieces

Strip the Shopify names out and any push-ingestion path needs the same seven, in this order:

1. **An unauthenticated route**, because a sender holds no session — and therefore a
   signature check as its *only* admission control.
2. **A registration step** that tells the sender where to deliver and establishes the shared
   secret. It is the step that makes the route a path, and the step that decides what
   identity a delivery can carry.
3. **A dispatcher** keyed on whatever names the event — usually a header, not the body.
4. **A tenant scope** derived from something the registration fixed, never from something the
   caller supplies.
5. **A normaliser that refuses**, because an upstream enum is always wider than the one you
   model, and the dangerous default is the one that reads as healthy.
6. **One classifier shared with the polled path**, so push and poll cannot disagree about the
   same entity. State-transition rules belong nowhere near an at-least-once channel.
7. **An idempotency key**, read and not merely logged — which is what lets a handler answer
   honestly instead of answering 200 to suppress retries.

The ordering is the argument. (2) before (4) is why an unregistered webhook cannot be scoped;
(6) before (7) is why a non-idempotent rule on this channel is a defect even with perfect
authentication.

## What this does not include

- **The Razorpay billing webhook** (`POST /webhooks/razorpay`) — a different sender, a
  different secret, and it *does* verify its signature. [`free-to-paid.md`](free-to-paid.md)
  derives it.
- **The polled path.** How a status actually reaches a subscription today is
  `status_sync`, in [`sync-pipeline.md`](sync-pipeline.md) and
  [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md).
- **The risk vocabulary itself** — what SAFE and CHURNED mean, and the cancel trap the
  classifier is built around. [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md).
- **App-level events.** `app_events` is written by the sync's event pass as well as by ⑧;
  only ⑧'s write is in scope here.
- **Whether webhooks should be registered at all.** That is a product decision (F74) and this
  chain deliberately stops at showing what it would unblock and what must be fixed first.
