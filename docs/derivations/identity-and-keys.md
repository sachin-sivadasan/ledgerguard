# Identity and keys

Verified against ledgerguard@7e4d225, 2026-12-20.
Re-verified against ledgerguard@de15eef, 2026-12-24 — **②'s and ③'s defects are both fixed,
and ③'s was the one this chain called the sharpest.**

> **Closed since, 2026-12-24.**
> - **F73 (②)** — `partner_accounts` resolution was single-row with no `ORDER BY` and no
>   `LIMIT`, so an org holding two partner accounts resolved an arbitrary one. **Fixed in two
>   of the three finders.** `FindByOrgID` (`partner_account_repository.go:77-78`) and
>   `FindByPartnerID` (`:102-103`) are ordered and limited; **`FindByUserID` (`:54-62`) is
>   not**, and it is a live path — `handler/app_lookup.go:43`,
>   `revenue_api/.../usage_status_service.go:169`, `subscription_status_service.go:165`,
>   `scheduler/notification_scheduler.go:130`. F73 is reopened in part. *An earlier version
>   of this note said "now ordered deterministically" flat; review found the third finder.*
>   The step's wider point stands and is why it mattered: *every* tenant check in
>   `auth-and-tenancy` ⑨ rests on this resolution, so an arbitrary answer here is an
>   arbitrary answer everywhere downstream.
> - **F84** — the same table's `partner_id` has no UNIQUE constraint, only a plain index, so
>   the uniqueness F73's fix was ordering *around* is still not enforced by the schema. Fixed
>   as an ordering guarantee rather than a constraint, deliberately:
>   `TestPartnerID_HasNoUniqueConstraint` reopens the question rather than letting it settle
>   silently (`future.md`) — though it reads only `migrations/000002`, so a UNIQUE added by a
>   *later* migration would not trip it. The guard is narrower than its name suggests.
> - **F70 (③)** — `api_usage_status` had no `app_id` and a globally unique index on
>   `shopify_gid` alone, so two apps sharing a usage-record GID overwrote each other in the
>   read model the **public** Revenue API serves. Migration 000052 adds `app_id`, backfills
>   it from `subscriptions`, deletes the unresolvable rows and swaps the index to
>   `(app_id, shopify_gid)`.
>
>   **Why it survived the sibling fix is the part worth keeping.** `api_subscription_status`
>   got exactly this treatment in migration 000045, five weeks earlier, and a guard test —
>   `TestUpsertsAreScopedByAppID` — was written to stop it recurring. The guard was
>   package-local, and its own doc comment said so **"by design", naming the file with the
>   same bug and citing F70**. The guard knew, and was scoped not to look. It now walks the
>   whole backend tree.
> - **F4, F24, F75** — closed; see the steps that cite them.
>
> **Still open:** ③'s second ⚠ — `api_usage_status.subscription_id` is a plain UUID with no
> FK, and the conflict's SET list does not update it, so a row written once keeps its first
> parent forever. Migration 000052 scoped the *upsert*; it did not give that column a
> constraint.

**Review changed what this document concludes.** An independent verifier opened every cite
and found none wrong, and confirmed all seven new defects — but three of its corrections
changed conclusions, not wording: the centrepiece's "of the six keys, exactly one is stable"
was an unenumerated count with the wrong scope and a counter-example in ③; the claim that the
shop GID "appears in no recorded consideration" was too strong (`ledger-rebuild.md` ② names
it); and `stable_domain_key` is a namespaced UUIDv5, not a SHA1 digest, feeding ⑩'s mutable
attribute rather than ⑨'s key. Each is recorded as a dated correction in the step it belongs
to.

**This chain explains what identifies each level of the system — partner account, app, shop,
subscription, transaction, usage record — what grain each is stored on, and what happens at
the four events that move a key.** If you read one section, read *"The four events that move
a key"*: three defects closed this week (ADR-048, ADR-054, F74) were one question answered
three incompatible ways, and that section is the single answer they were missing.

The rebuild that turns transactions into subscriptions is
[`ledger-rebuild.md`](ledger-rebuild.md) and is not re-derived here; ⑧–⑭ below name the
step they reach into. Who may *see* a given app is
[`auth-and-tenancy.md`](auth-and-tenancy.md) ⑨–⑪; this chain is about what a thing *is*, not
who may read it.

```
① WANT: a developer connects their Shopify Partner organization once and never again
        └─ need: a handle to that organization that Shopify issues, because LedgerGuard
                 cannot name a Partner org and every API call must carry Shopify's own id
           ⟹ ADD: partner_accounts.partner_id — the Partner organization ID, stored
                  alongside the encrypted token
                  backend/migrations/000002_create_partner_accounts_table.up.sql:6
                  read back as ProcessorContext.OrganizationID
                  internal/infrastructure/queue/processor_context.go:60
                  ⚠ FINDING: not unique and not constrained — two rows may carry the same
                    partner_id, and FindByPartnerID is a single-row QueryRow over it
                    (persistence/partner_account_repository.go:74-82).

② WANT: a co-founder or a bookkeeper reads the same partner's revenue
        └─ need: the token's owner is the team, not whichever person pasted it, because the
                 person who pasted it may leave
           ⟹ ADD: partner_accounts.org_id, backfilled from the pasting user's personal org
                  and then made NOT NULL
                  backend/migrations/000037_backfill_organizations.up.sql:42-50, :75
                  ⚠ Resolution is single-row with no ORDER BY and no LIMIT
                    (partner_account_repository.go:64-72), so an org holding two partner
                    accounts resolves an arbitrary one — finding F73, FIXED 2026-12-23
                    (deterministic ordering; the column still has no UNIQUE constraint,
                    which is F84 and is deliberate — see the header note). Every tenant
                    check in auth-and-tenancy ⑨ rests on this resolution, which is why an
                    arbitrary answer here was an arbitrary answer everywhere downstream.

③ WANT: a partner with four apps sees each app's money separately
        └─ need: a per-app key scoped to the account, since the Partner API numbers apps
                 per organization and two organizations may hold the same number
           ⟹ ADD: apps.partner_app_id with UNIQUE (partner_account_id, partner_app_id)
                  backend/migrations/000003_create_apps_table.up.sql:5, :9
                  ⚠ The scope is the ACCOUNT, so two accounts may legally hold the same
                    Partner app — ADR-048 traced 88 lost paying stores to exactly that.
                    Every per-app constraint from ⑥ and ⑨ exists because of this line.
                  ⚠ The value is a GID string whose casing Shopify will not accept back
                    as stored, repaired on every job
                    (processor_context.go:52-54, "gid://partners/app/" to ".../App/").

④ WANT: a client asking for an app's data cannot ask for someone else's by guessing
        └─ need: exactly one wire form for "which app", so there is one place to check it
           ⟹ ADD: resolveAppFromRequest parses the URL's appID as a UUID and rejects
                  anything else, then checks ownership
                  internal/interfaces/http/handler/app_lookup.go:64-67 (parse), :86-94 (own)
                  ⚠ So an app has three names at once — the internal UUID, the
                    gid://partners/App/N it is synced by, and the bare N that ListApps
                    publishes as "id" (handler/app.go:254-257, :277-283). ADR-036 made the
                    UUID the only one a client may send. Derived in auth-and-tenancy ⑩.

⑤ WANT: a payout line from Shopify is recorded once, however many times it is fetched
        └─ need: a key the Partner API itself guarantees stable for that line, because the
                 fetch window overlaps on every catch-up sync
           ⟹ ADD: transactions.shopify_gid = the node's own GID
                  internal/infrastructure/external/shopify_partner_client.go:726
                  (node.ID into NewTransaction), stored at entity/transaction.go:102
                  backend/migrations/000004_create_transactions_table.up.sql:5

⑥ WANT: one app's sync never silently overwrites another app's money
        └─ need: the uniqueness the upsert conflicts on names the tenant, because a bare
                 ON CONFLICT (shopify_gid) resolves to the other tenant's row with no error
           ⟹ ADD: UNIQUE (app_id, shopify_gid) on transactions, and the matching composite
                  conflict target on both writers
                  backend/migrations/000048_transaction_gid_unique_per_app.up.sql:13-14
                  persistence/transaction_repository.go:40 (Upsert), :108 (UpsertBatch)
                  ⚠ Recorded twice, done once: ADR-048 listed it as a follow-up in 2026-07
                    and it shipped 2026-12-17 as finding F4, five months after the
                    subscriptions half (migration 000045).
                  ⚠ FINDING: ADR-033 is obsolete and still reads "Accepted" — it added
                    app_id = EXCLUDED.app_id so a re-created app could re-parent its
                    transactions, and this step removed both the conflict and the SET entry
                    that made that work. See the fifth event in the centrepiece.

⑦ WANT: a stored transaction belongs to the app whose sync fetched it
        └─ need: the row's tenant comes from something the request controls, not from a
                 field in the response body
           ⟹ ADD: appID is a parameter of parseTransaction, never read from the payload
                  shopify_partner_client.go:695 (signature), :724-734 (the only use)
                  the server-side filter is the appId GraphQL variable (:587-590)
                  ⚠ FINDING: the payload's own app GID is parsed into
                    Transaction.PartnerAppGID (:758) and dropped — no migration adds that
                    column — and FilterTransactionsByApp, which would cross-check it, has
                    ZERO callers including tests (entity/transaction.go:161-175).

⑧ WANT: a partner sees which STORES pay them, not which charges cleared
        └─ need: a key in the transaction stream that identifies a customer, because the
                 Partner API exposes no subscriptions collection to read one from
           ⟹ ADD: groupTransactionsByDomain — the grain is myshopify_domain
                  internal/domain/service/ledger_service.go:163-168, called at :96
                  derived as ledger-rebuild ②; not re-derived here
                  ⚠ CHOICE, not forced: the same transaction carries two other candidate
                    shop keys — the shop GID (:706) and the subscription GID (:761-763) —
                    and the shop GID is the only one Shopify neither re-mints nor renames.
                    Reason unrecorded. ledger-rebuild ② names it as an available grain and
                    also says "Reason unrecorded"; it is weighed nowhere. Detail ⑧.
                  ⚠ Corrected 2026-12-20: an earlier draft said the shop GID "appears in
                    NO recorded consideration", two lines after citing the document that
                    names it. Named but never weighed is the true form.

⑨ WANT: a store keeps one row with one id across every rebuild
        └─ need: the key the database enforces is the key the rebuild computes, or the
                 rebuild inserts a second row and prunes the first
           ⟹ ADD: UNIQUE (app_id, myshopify_domain) and that pair as the conflict target
                  backend/migrations/000049_subscription_identity_per_domain.up.sql:42-43
                  persistence/subscription_repository.go:45
                  ⚠ Recorded in full — ADR-054, including the alternative it rejected and
                    why. Before it the table keyed on (app_id, shopify_gid) while the
                    rebuild grouped on the domain: the grain split ledger-rebuild's
                    centrepiece measures at 90 rows.
                  ⚠ This step closes that split, so finding F24 is its previously-recorded
                    form and is now superseded — it still reads "Reviewed".
                  ⚠ The CHOICE marked at ⑧ is inherited here: this makes the database
                    agree with ⑧'s grain, it does not re-decide it.

⑩ WANT: a store that upgrades its plan keeps that row
        └─ need: nothing in the key may be a value Shopify re-mints, and the
                 AppSubscription GID is re-minted on every plan change
           ⟹ ADD: shopify_gid demoted into the DO UPDATE SET list — an attribute of the
                  row, not its identity
                  persistence/subscription_repository.go:46, with the reason at :32-37
                  the GID's source is node.ChargeID (shopify_partner_client.go:761-763)
                  ⚠ Recorded, and recorded honestly: an adversarial review of the ADR-054
                    proposal caught this before any code was written. Detail ⑩.
                  ⚠ ADR-031 and migration 000035 both say the GID changes on REINSTALL. It
                    changes on an upgrade too — as common, and in neither document.

⑪ WANT: a GID collision cannot freeze an app's subscriptions until someone edits the DB
        └─ need: the table carries no unique constraint the upsert does not handle, since
                 an unhandled unique_violation aborts the whole ReplaceForApp transaction
                 and a deterministic rebuild then aborts identically forever
           ⟹ ADD: UNIQUE (app_id, shopify_gid) DROPPED from subscriptions
                  backend/migrations/000049_subscription_identity_per_domain.up.sql:44-45
                  reasoned at :17-29 of the same file
                  ⚠ The dropped constraint is migration 000045's, added by ADR-048 to BE
                    the conflict target. Once it is not the target, one app holding a GID
                    on two rows is harmless and the abort is not. Amended into ADR-054
                    after review of the implementation.

⑫ WANT: a renamed shop converges back to one row instead of splitting in two
        └─ need: a stored transaction's domain follows the incoming domain, because the
                 rebuild groups over every stored row and would otherwise see two stores
           ⟹ ADD: myshopify_domain = EXCLUDED.myshopify_domain in the transactions SET list
                  persistence/transaction_repository.go:41 (Upsert), :109 (UpsertBatch)
                  ⚠ It only converges rows the sync RE-FETCHES, and no SCHEDULED path
                    re-fetches everything: a catch-up fetches LookbackDays, hardwired to 2
                    (transaction_processor.go:88-91, daily_catchup_scheduler.go:39,
                    :107-110). So a rename splits a store into two rows, both legal under
                    ⑨, until a human triggers a full sync. Detail ⑫.

⑬ WANT: a store that genuinely leaves stops being counted, without taking a live store
        with it
        └─ need: the delete is scoped to the identity ⑨ computes and runs in the same
                 transaction as the upserts
           ⟹ ADD: ReplaceForApp — upsert the incoming set, then delete only the domains
                  not in it
                  persistence/subscription_repository.go:105-132 (:122-126 the prune)
                  ⚠ Supersedes ledger-rebuild ⑪, which describes the DeleteByAppID-then-
                    upsert shape that finding F10 replaced on 2026-12-17.
                  ⚠ A departed store still loses its row and its events. Deliberate, and
                    recorded as out of scope in ADR-054.

⑭ WANT: churn analysis can say WHEN a subscription changed, not only what it is now
        └─ need: the event rows hang off a subscription id that outlives a rebuild
           ⟹ ADD: id and created_at held OUT of the upsert's SET list, so a surviving row
                  keeps the primary key its events reference
                  persistence/subscription_repository.go:36-37 (the reason), :45-60 (the
                  SET list, with neither column in it)
                  the FK is migrations/000023_create_subscription_events_table.up.sql:5
                  ⚠ Closes finding F3 — every sync used to cascade the whole event history
                    away. Supersedes ledger-rebuild ⑭, which marked this ADD unbuilt.
                  ⚠ entity.NewSubscription still mints a fresh uuid.New() per rebuild
                    (entity/subscription.go:57). The upsert discards it for a surviving
                    row, so the in-memory slice the rebuild returns carries ids that are
                    in no table. ADR-054 calls them phantom ids; nothing reads them.

⑮ WANT: a store that uninstalls and comes back is recognisable as the same store
        └─ need: a key derived from something that survives the uninstall, since both the
                 subscription GID and the row id are replaced by it
           ⟹ ADD: subscriptions.stable_domain_key = "lg_sub_" + UUIDv5(DNS,
                  myshopify_domain) — uuid.NewSHA1(uuid.NameSpaceDNS, domain), a namespaced
                  UUID, not a bare digest
                  internal/domain/service/ledger_service.go:248
                  backend/migrations/000035_add_stable_domain_key_to_subscriptions.up.sql:4
                  ⚠ FINDING: nothing reads it. Written, upserted, scanned and indexed, and
                    no query filters on it, no DTO carries it, no handler emits it.
                  ⚠ Its only live use is as the fallback VALUE for ⑩'s mutable shopify_gid
                    when a charge carries no chargeId (ledger_service.go:251-254). The
                    purpose IS recorded (ADR-031; future.md:72-73 as P2/P3); the feature
                    is not.
                  ⚠ It is derived from the domain alone, so two apps' rows for one store
                    carry the same key, and a renamed store's key changes — the same
                    rename-fragility ⑫ exists to paper over.
                  ⚠ Corrected 2026-12-20: an earlier draft wrote SHA1(domain), and twice
                    called this "⑨'s GID fallback" — phrasing carried from ledger-rebuild
                    ⑧, where the GID WAS the key, and so reinstating the error this chain
                    exists to correct.

⑯ WANT: a store's logo, country and currency show next to its revenue
        └─ need: shop attributes keyed on something a ledger row can join on, fetched from
                 the Storefront API rather than the Partner API
           ⟹ ADD: the shops table, UNIQUE on myshopify_domain, with NO app_id column
                  backend/migrations/000029_create_shops_table.up.sql:3
                  written at persistence/shop_repository.go:32, read by domain only (:62-73)
                  ⚠ It is therefore a GLOBAL cache: one row per store for the whole
                    installation, whoever fetched it. Stated as a fact in the code at
                    admin_repository.go:214-218, after ResetAppData's unqualified
                    DELETE FROM shops wiped every tenant's (finding F2, fixed 2026-12-17).
                  ⚠ Keyed on the domain, so a rename orphans the old row and creates a
                    second one. ResetAppData above is the only delete path there is.

⑰ WANT: a partner sees when each store installed and uninstalled
        └─ need: a per-shop event key that dedupes a re-fetched event stream
           ⟹ ADD: app_events with UNIQUE (app_id, shopify_shop_gid, event_type, occurred_at)
                  backend/migrations/000034_create_app_events_table.up.sql:15
                  ⚠ That column does not hold a shop GID. The writer stores the DOMAIN when
                    the shop has a subscription, else the shop NAME, else the GID
                    (queue/processors/event_processor.go:101-108), so one column holds
                    three kinds of value and the dedupe key depends on which fallback fired.
                  ⚠ FINDING: so the storeDomain filter returns nothing for exactly the
                    charged shops (handler/event_handler.go:52-64,
                    persistence/app_event_repository.go:96-109). Detail ⑰.

⑱ WANT: an external integrator asks "is this store paid up" using the Shopify id it holds
        └─ need: a read model keyed by that id, since the integrator has a GID and not a
                 LedgerGuard UUID
           ⟹ ADD: api_subscription_status, unique per (app_id, shopify_gid)
                  backend/migrations/000013_create_api_subscription_status_table.up.sql:2-19
                  re-keyed by migrations/000045_subscription_gid_unique_per_app.up.sql:13-14
                  built at revenue_api/application/service/read_model_builder.go:68-88
                  ⚠ This is the one place the GID is legitimately the key, and the one
                    place nothing prunes.
                  ⚠ FINDING: the builder never deletes and DeleteByAppID has zero callers
                    (revenue_api/.../subscription_status_repository.go:248-252), so ⑩'s
                    re-minted GID leaves a permanent stale row per plan change. Detail ⑱.
                  ⚠ FINDING: GetByShopifyGID is an app-unscoped single-row QueryRow over a
                    column unique only per app, widening to a suffix LIKE for a bare
                    numeric id (:123-135). Detail ⑱.

⑲ WANT: the same answer for a usage record
        └─ need: usage rows resolve to the subscription that incurred them, so the caller
                 can be checked against that subscription's app
           ⟹ ADD: api_usage_status, carrying subscription_id and the parent's GID
                  backend/migrations/000014_create_api_usage_status_table.up.sql:5-6
                  populated at revenue_api/.../read_model_builder.go:192-202
                  ⚠ No app_id column, and its unique index is on shopify_gid ALONE,
                    globally (migration 000014:15), with ON CONFLICT (shopify_gid) on both
                    writers (revenue_api/.../usage_status_repository.go:33, :68) — so two
                    apps sharing a usage-record GID overwrite each other. Finding F70 —
                    FIXED 2026-12-23 by migration 000052: app_id added and backfilled, the
                    index swapped to (app_id, shopify_gid), both writers conflicting on the
                    pair. The guard that should have caught it five weeks earlier was
                    scoped not to look; see the header note.
                  ⚠ Its tenancy therefore runs entirely through subscription_id, which is
                    a plain UUID with no FK (migration 000014:6) — and the conflict's SET
                    list does not update it, so a row written once keeps its first parent
                    forever.

⑳ WANT: a store's cancellation shows up at once, not at the next sync
        └─ need: the webhook delivery identifies both the app and the shop it is about
           ⟹ ADD (NOT BUILT): a per-app webhook endpoint, or a per-app webhook secret, so
                  the delivery itself names the app — F74's own fix statement, in
                  docs/DERIVATION_FINDINGS.md:134
                  ⚠ What is there instead: WebhookEvent.AppID is filled from
                    X-Shopify-Webhook-Id, a per-delivery UUID (handler/webhook.go:89,
                    :113, :137, :161), or from X-Shopify-API-Version (:41), and no HMAC is
                    verified (:49-53; ValidateHMAC has zero callers, webhook_service.go:113).
                  ⚠ The only scope available is therefore the shop domain, which is what
                    subscriptionForEvent checks (webhook_service.go:204-255) — why F5 could
                    only be mitigated, not fixed.
                  ⚠ FINDING: the install and uninstall paths still match that delivery UUID
                    against apps.partner_app_id, a GID string (webhook_service.go:139, :341
                    against app_repository.go:222-231), so neither can ever fire. Detail ⑳.

CONSUMER: every read path in the product resolves an app UUID (④), then queries on app_id
alone — 51 routes under /apps per auth-and-tenancy's CONSUMER line. The ledger rebuild
consumes ⑤-⑦ and produces ⑨-⑮. The public Revenue API consumes ⑱ and ⑲ by GID. The Flutter
client holds the app UUID and the subscription UUID (⑭) and nothing else; push
notifications deep-link to /subscriptions/$id, which only became a durable link at ⑭.
```

## The four events that move a key

Four *merchant* actions change something this system treats as an identifier — these are the
only four, in the sense that no other ordinary merchant action alters a value a table keys
on. A fifth event is not a merchant action at all and has its own row below the table. Each
column is what happens **after** the change, not what should.

| | Plan change (upgrade/downgrade) | Shop rename | Uninstall → reinstall | Cancel → resubscribe |
|---|---|---|---|---|
| **What Shopify changes** | new AppSubscription GID | new `myshopifyDomain` | new AppSubscription GID | new AppSubscription GID |
| `transactions` (⑤⑥) | nothing — keyed on the transaction's own GID | old rows keep the old domain until re-fetched (⑫) | nothing | nothing |
| `subscriptions` (⑨) | row survives, `shopify_gid` updated in place | **splits into two rows** until a full sync | row survives | row survives |
| `subscription_events` (⑭) | survive | the old domain's row keeps the history; the new one starts empty | survive | survive |
| `stable_domain_key` (⑮) | unchanged | **changes** — it is derived from the domain | unchanged, and still read by nothing | unchanged |
| `shops` (⑯) | nothing | second row created, old one orphaned | nothing | nothing |
| `app_events` (⑰) | nothing | dedupe key changes for charged shops | duplicate install rows possible | nothing |
| `api_subscription_status` (⑱) | **stale row kept forever** under the old GID | a second row appears alongside the split | stale row kept | stale row kept |
| `api_usage_status` (⑲) | parent GID on existing rows goes stale | — | — | — |
| Webhook for the event (⑳) | dropped: the new GID matches no stored row | — | dropped: install handler cannot match an app | dropped |

**The fifth event — an app row deleted and re-created — is not a merchant action and is not
in the table.** It moves `app_id` itself. ADR-033 existed for exactly it: the upsert used to
carry `app_id = EXCLUDED.app_id` so a re-created app could re-parent its transactions. With
`app_id` in the conflict target and out of the SET list (⑥), there is no longer anything to
re-parent them — a re-created app row re-fetches its history under a new `app_id`, and the
old rows stand under the dead one until that app row's own `ON DELETE CASCADE` takes them.
Migration 000048's comment is silent on this, and so is ADR-048.

**Stated as what it means, not as a count.** Of the eight shop- or subscription-level keys in
the table above — `transactions` `(app_id, shopify_gid)`, `subscriptions`
`(app_id, myshopify_domain)`, `subscription_events.subscription_id`, `stable_domain_key`,
`shops.myshopify_domain`, `app_events` `(app_id, shopify_shop_gid, event_type, occurred_at)`,
`api_subscription_status` `(app_id, shopify_gid)` and `api_usage_status.shopify_gid` —
**exactly one is stable under all four events: the transactions row's
`(app_id, shopify_gid)`.** The operative reason is not "a historical fact versus a live
relationship": `apps.(partner_account_id, partner_app_id)` (③) names a live ongoing
relationship and is stable too. The reason is narrower and specific to these eight: *all four
events are shop- or subscription-level*, and a transaction row is an immutable fact about one
moment rather than a statement about an ongoing arrangement, so nothing a merchant does to
the arrangement reaches it. It only became immutable at migration 000048, when `app_id`
entered the conflict target and left the SET list (⑥) — before that, the second half of the
key was itself writable by another app's sync.

*Corrected 2026-12-20, after review:* an earlier draft said "of the six keys in this
database, exactly one", named no six, and gave the historical-fact/live-relationship
generalisation as the reason. The count was never enumerated, the scope silently excluded ①
and ③ while claiming the whole database, and the generalisation has a counter-example in ③.
The per-row fact survived; the sentence around it did not.

The second reading is narrower and more useful: **the rename column is the only one with a
split in it, and the plan-change column is the only one with a permanent stale row.** Those
are two different failure shapes and they need two different fixes. ⑫ addresses the split
and does not finish it (it converges only what a sync re-fetches, and in queue mode nothing
schedules the sync that would). Nothing addresses the stale row, because ⑱'s prune exists
and has no callers.

The system also holds **four** contradictory statements about whether the domain is stable at
all. ADR-031 says it is "permanent". `ledger-rebuild.md` ⑧'s need-line says "the domain is
permanent, the subscription GID is not". Migration 000035's comment says `stable_domain_key`
is "stable across reinstalls" — true, and silent on renames. Migration 000049's comment, five
months later, reasons explicitly from "if a shop is renamed". The last is the one written
from the code.

*Corrected 2026-12-20, after review:* an earlier draft counted three and omitted
`ledger-rebuild.md` ⑧ — in the same section as the six-keys count, and the same mistake:
an unverified enumeration reads as exhaustive.

## Detail

<details><summary>⑧ — the shop key that was named but never weighed</summary>

Four approaches to subscription identity were written down and weighed
(`docs/superpowers/specs/2026-12-20-subscription-identity-design.md:51-74`): the
subscription GID, the domain, dropping the cascade, and re-keying the events table on
`stable_domain_key`. `shopify_shop_gid` — present on every transaction
(`shopify_partner_client.go:706`), stored on both `transactions` and `subscriptions`
(migrations 000020:5, 000022:2), and already the grain of `app_events` (migration 000034:15)
— is in none of the four.

It is **named** elsewhere: `ledger-rebuild.md` ② lists it among the grains that were
available and records "Reason unrecorded" against the choice. So the accurate verdict is
*named but never weighed* — absent from every ADR, from the design spec's four approaches,
and from the commit bodies.

It is the key that survives a rename, which is the one event the chosen key does not survive.
It is also nullable on both tables and absent from `ReferralTransaction` nodes, so it is not
free; whether that cost is worth paying is exactly the trade that was never written down.

*Corrected 2026-12-20, after review:* an earlier draft of this toggle was titled "the shop
key that was never on the list" and the step above asserted it "appears in NO recorded
consideration" — two lines after citing `ledger-rebuild.md` ②, which names it. The
"where I looked" list below also omitted `docs/derivations/`, the one directory that
contained the counter-example.

**Where I looked, before calling this unrecorded:** `DECISIONS.md` (ADR-031, ADR-033,
ADR-048, ADR-054, plus a full-file grep for `shop_gid`), `IMPLEMENTATION_LOG.md`,
`future.md`, `TEST_PLAN.md`, `verification.md`, `DATABASE_SCHEMA.md`, `docs/designs/`,
`docs/prds/`, `docs/developer/` (12-subscription-management.md states the dual identity as
settled), `docs/derivations/` (ledger-rebuild ② names it and weighs nothing),
the migration comments for 000020, 000022, 000029, 000034, 000035, 000045, 000048
and 000049, the code comments in `ledger_service.go` and `subscription_repository.go`, and
`git log -S shopify_shop_gid`. The only reason recorded anywhere for the domain is
ADR-054's, and it is a *consistency* reason — the rebuild already groups by domain, so the
database should stop disagreeing — which inherits the grouping choice's silence rather than
replacing it.

</details>

<details><summary>⑩ — what a subscription GID actually identifies</summary>

`Transaction.SubscriptionGID` is `node.ChargeID` (`shopify_partner_client.go:761-763`), the
`gid://shopify/AppSubscription/...` of the charge that produced that payout line. Shopify
cancels the old `AppSubscription` and creates a new one on a plan change, so the charges
before and after an upgrade carry different GIDs for one continuous relationship.

So it is **the identity of a billing agreement, not of a customer.** A store has one domain
and a sequence of agreements. Keying the customer row on the newest agreement replaces the
row whenever the agreement changes — which is why the rejected approach "fails for exactly
the stores whose history matters most": a store that has upgraded is a store that is
growing. The row holds it as a latest-known attribute (⑩); the only place it is legitimately
a key is `api_subscription_status` (⑱), where the caller supplies it and the row is a
projection rather than the entity.

This was caught by an adversarial review of the ADR-054 proposal **before any code was
written**. The first version of that ADR would have keyed on `(app_id, shopify_gid)`,
needed no migration — which is what made it tempting — and declared finding F3 fixed while
leaving it open under a different name.

</details>

<details><summary>⑫ — why no scheduled sync converges a rename</summary>

A full sync fetches from `SyncHistoryStart` and so rewrites every stored row's
`myshopify_domain`; a catch-up fetches only `LookbackDays`
(`queue/processors/transaction_processor.go:88-91`). No scheduled path is a full sync:

- The 12-hour full-sync scheduler is skipped whenever the queue is enabled
  (`cmd/server/main.go:292-299`) — that is finding F33.
- The nightly catch-up that does run hardwires `lookbackDays: 2`
  (`application/scheduler/daily_catchup_scheduler.go:39`), and `RunOnce` clamps a
  non-positive override back to that field (`:107-110`), so no scheduled path can emit
  `LookbackDays == 0` and reach the full-history branch.

A rename therefore leaves the store split across two `subscriptions` rows — both legal under
⑨, one of them drifting towards CHURNED on charges it will never see — until a human triggers
a full sync by hand.

*Corrected 2026-12-20, after review:* the step's hazard cited only `main.go:292-299`, which
shows the legacy scheduler being skipped and names nothing that runs in its place. A reader
would have concluded that nothing syncs at all in queue mode.

</details>

<details><summary>⑰ — one column, three kinds of value</summary>

`app_events.shopify_shop_gid` is `VARCHAR(255) NOT NULL` and part of the table's unique index
(migration 000034:4, :15). Two writers fill it:

- `EventProcessor` (`queue/processors/event_processor.go:101-108`) prefers the **domain**,
  resolved through a GID→domain map built from the app's subscriptions (:71-76); falls back
  to the event's **shop name**; falls back to the **GID**. The comment at :64-66 says so
  plainly, and says why: "so their events keep a domain identifier the Store timeline /
  Events page can match on".
- `WebhookService.ProcessAppInstalled` (`webhook_service.go:148`) passes `event.ShopID`,
  which is the `X-Shopify-Shop-Domain` header — a **domain**, always. (That path cannot fire
  today; see ⑳.)

The reader disagrees. `EventHandler` resolves a `?storeDomain=` filter into shop GIDs and
filters on those, and the domain branch is reachable only when no GID resolved
(`event_handler.go:52-64`, `app_event_repository.go:96-109`, an `else if` at :104). A shop
with a subscription always resolves a GID — so for charged shops the filter matches on GIDs
while the writer stored domains, and returns zero rows. For never-charged shops no GID
resolves, the ILIKE-on-domain branch runs, and it works.

`IMPLEMENTATION_LOG.md:21` records this as a fixed bug, with the reason inverted: "the
`app_events.shopify_shop_gid` column stores Shopify **shop GIDs**…, not myshopify domains,
yet the filter compared the raw domain against that column via ILIKE". The ILIKE comparison
was the branch that worked. **A recorded-but-wrong reason is the stronger finding:** the
next reader has a citation telling them the column holds GIDs and a writer telling them it
holds domains. The display path accepts either (`event_handler.go:112-118`), which is why
the Events page looks correct while its filter does not.

</details>

<details><summary>⑱ — the read model that only grows</summary>

`ReadModelBuilder.rebuildSubscriptionStatuses` reads the app's subscriptions, maps each to a
status row with a fresh `uuid.New()`, and batch-upserts on `(app_id, shopify_gid)`
(`read_model_builder.go:68-88`, `:104-118`). There is no delete. `DeleteByAppID` exists, is
commented "for rebuild", and has zero callers — a tree-wide grep returns the definition and
the interface declaration and nothing else
(`revenue_api/.../subscription_status_repository.go:248-252`,
`revenue_api/domain/repository/subscription_status_repository.go:37-38`). The usage model's
`DeleteBySubscriptionID` is dead the same way (`usage_status_repository.go:211-216`).

The consequence is specific to ⑩: when a store changes plan, the subscription row's
`shopify_gid` is updated in place and the next read-model rebuild writes a row under the new
GID. The row under the old GID stays, with its last-known risk state and status, forever,
and a GID lookup returns it with HTTP 200 and no staleness signal. This is not F4 or F70,
which are about two apps colliding; it is one app accumulating its own history as live rows.

The lookup that serves it is itself unscoped. `GetByShopifyGID` is a single-row `QueryRow`
with no `ORDER BY`, no `LIMIT` and no app predicate, over a column unique only per app since
migration 000045, and it widens to a suffix `LIKE '%/' || $1` when the caller passes a bare
numeric id (`revenue_api/.../subscription_status_repository.go:123-135`). The access check
then runs against whichever row came back, so a caller who owns app A but not B — where both
hold that GID — is served or refused by row order. The batch sibling filters correctly
against the user's whole app set (`subscription_status_service.go:103-109`), so this is the
single-GID path only: a correctness and availability defect, not a leak. Same shape as
findings F5 and F73, on the read model.

</details>

<details><summary>⑳ — the trap that is documented and still live in two handlers</summary>

`subscriptionForEvent` carries an unusually explicit comment (`webhook_service.go:204-221`):
scoping was moved to the shop domain because "a Shopify webhook as received here carries no
app identity: X-Shopify-Webhook-Id is a per-delivery UUID and the generic handler reads
X-Shopify-API-Version. An earlier version of this check matched event.AppID against
apps.partner_app_id and therefore matched nothing, which would have silently dropped every
subscription-update and billing-failure webhook — worse than the bug it fixed."

`ProcessAppInstalled` (`:139`) and `ProcessAppUninstalled` (`:341`) do exactly that. They
call `FindAllByPartnerAppID(ctx, event.AppID)`, whose query is `WHERE partner_app_id = $1`
(`app_repository.go:222-231`) against a column holding `gid://partners/App/N`
(`entity/app.go:13`, normalised at `processor_context.go:54`). A delivery UUID cannot equal
that string. The install path logs a warning and returns nil (`:140-143`); the uninstall
path iterates an empty slice and returns nil (`:348-392`) — so the soft delete, the
lifecycle event and the churn notification inside that loop are all unreachable, as is
finding F75's resurrection behaviour, which depends on them.

F74 records the header problem and that the domain is the only available scope. It does not
record that two handlers are consequently inert. Both are also unreachable for a second
reason — nothing delivers these webhooks today (F26 notes the same of
`webhook_service.go:293`) — so this is latent rather than active.

One correction to F74 while here: it says "`VerifyWebhookSignature` exists and is called by
nothing". The function with that name is Razorpay's and **is** called
(`infrastructure/external/razorpay_client.go:157`, from `billing_service.go:181`). The
Shopify one that has no callers is `WebhookService.ValidateHMAC`
(`webhook_service.go:113-125`), and `RegisterWebhookSecret` (`:108-110`), which is the only
thing that would populate the secret map it reads, has none either.

</details>

<details><summary>Which tables carry no app_id, and what each relies on instead</summary>

**Method, so the number can be re-derived:** take the tables that hold per-app or per-shop
sync data — `transactions`, `subscriptions`, `subscription_events`, `shops`,
`daily_metrics_snapshot`, `daily_insight`, `sync_jobs`, `app_events`, `app_reviews`,
`app_plan_labels`, `app_mobile_links`, `api_subscription_status`, `api_usage_status` — and
grep each creating migration for `app_id`. Thirteen tables; **three have none**:

| Table | What it relies on instead | Strength |
|---|---|---|
| `subscription_events` | `subscription_id` → `subscriptions(id)`, a real FK with `ON DELETE CASCADE` (migration 000023:5) | enforced |
| `api_usage_status` | `subscription_id`, a bare `UUID NOT NULL` with no FK (migration 000014:6), and never updated on conflict | by convention only |
| `shops` | nothing — there is no path from a `shops` row to an app or an org (migration 000029) | none; it is global by design (⑯) |

Counted on 2026-12-20 against the 49 migrations at `7e4d225`. `app_mobile_links` and
`app_plan_labels` key on `app_id` plus their own natural key; `sync_jobs` additionally
carries `user_id`, which is the key auth-and-tenancy ⑫ checks.

</details>

## The reusable core = 6 pieces

Strip the Shopify names out and the shape anyone could lift is:

1. **A separate key for the relationship and for the agreement.** The upstream system names
   the agreement (a subscription, a contract, a session) and re-mints it whenever its terms
   change. The customer row must key on the party, and hold the agreement id as a mutable
   attribute. Getting this backwards destroys history for your best customers first.
2. **Every multi-tenant uniqueness constraint carries the tenant.** A conflict target that
   omits it does not error — it updates the other tenant's row. The failure is silent, looks
   like a successful run, and is found months later by counting.
3. **A conflict target is the only unique constraint the table may have.** Any other one is
   an unhandled `unique_violation` that aborts the whole batch, and a deterministic batch
   then aborts identically on every retry — worse than the bug being fixed.
4. **A row's primary key is a public interface once anything references it.** Events, deep
   links and foreign keys all depend on it. Hold `id` and `created_at` out of the upsert's
   SET list, deliberately, with a comment saying why.
5. **A projection keyed by an upstream id needs a prune, not just an upsert.** Upstream ids
   are retired; rows under them are not. A prune that exists with no callers is the same as
   no prune, and it reads as if the problem is handled.
6. **A column's name is not its contract.** When writers disagree about what goes in it,
   the dedupe key and every filter over it become conditional on which writer ran. Test the
   filter against data the real writer produced, not against data the column's name implies.

## What this does not include

- **Who may read a given app's data.** Resolution points, denial codes and the admin gate
  are [`auth-and-tenancy.md`](auth-and-tenancy.md); ④ cites it and stops.
- **How transactions become subscriptions.** The ten inference rules, the price, the risk
  state and the snapshots are [`ledger-rebuild.md`](ledger-rebuild.md) ①–⑱. This chain
  supersedes that document's ⑨, ⑪, ⑫, ⑬, ⑭ and its centrepiece — and, as its own head note now
  records in full, ⑰'s second and third hazards, ⑧'s hazard, four Detail toggles and the first
  piece of its reusable core. **Read `ledger-rebuild.md`'s head note rather than this list**: it is
  maintained there. (*Corrected 2026-12-21:* this list named five steps and the centrepiece, which
  was incomplete in the same way that note was before a cross-document review extended it. The
  biggest omission was the toggle on what a reader sees mid-rebuild, whose whole argument rests on
  the rebuild not being transactional.) All of it predates ADR-054
  and migrations 000048/000049; it does not restate the rest. ⑬ is the subtle one: its ⚠ says
  "every sync changes both" the row's uuid and its `created_at`, which ⑭ here makes false for
  a surviving row — ADR-054's Consequences flag exactly that. ⑩'s ADD still stands, but its
  need-line ("the only date the subscription record otherwise carries is CreatedAt… so it is
  an ingestion timestamp and never a business date") is weakened the same way.
  *Corrected 2026-12-20, after review:* an earlier draft of this list omitted ⑬.
- **Whether a cancel is churn** ([`risk-and-cancel-trap.md`](risk-and-cancel-trap.md)), and
  **identity of LedgerGuard's own users and orgs** beyond ①–② (auth-and-tenancy ①–⑦).
- **How a Revenue API caller is identified.** ⑱ and ⑲ say what those endpoints key on, not
  how the API key authenticates.
- **Whether the data is correct** — a stable key says nothing about the amounts on the row.
  That is [`earnings-and-fees.md`](earnings-and-fees.md) and
  [`plan-and-price.md`](plan-and-price.md).
- **A migration path for existing data.** Migration 000049 has no dedupe pass and is safe
  only because this database is empty; against populated data it must be preceded by a merge
  of duplicate `(app_id, myshopify_domain)` rows. Its own comment says so, at :34-37.
