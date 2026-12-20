# Durability and recovery

Verified against ledgerguard@055892d, 2026-12-20. Corrections applied 2026-12-21.

**Review changed what this document concludes.** An independent verifier reproduced the
27-table count exactly and confirmed all four reasons behind the centrepiece, but four of its
corrections changed conclusions rather than wording: the centrepiece's list of differences
was incomplete and stated as exhaustive (a fifth, the revenue window's cut-off, was already
written down in this repo); `app_reviews` and `shops` were in the wrong class, and `shops`
contradicted this document's own cost toggle; ⑦ said no authenticated route survives a
Firebase-less boot when the API-key surface does, which is a more interesting failure and
changes what ⑦ means; and ⑰ said nothing re-creates `org_members`, which is false — the
owner's row comes back and is precisely why a re-provisioned team is N separate orgs. Each
is recorded as a dated correction in the step it belongs to.

**One correction was not applied, and the reason is recorded** at the centrepiece's sixth
difference: the verifier asked for the 1016-vs-926 grain step from `future.md:387-392` as a
sixth structural difference, and migration 000049 — on this branch, two commits back —
closed the mechanism that produced it. Reinstating it would have re-introduced the exact
defect that migration exists to fix.

**This chain explains which of LedgerGuard's data a re-sync from Shopify can reproduce,
which it cannot, what is supposed to preserve the rest, and how anyone would learn that the
preserving had stopped.** It is written from a standing start: in 2026-09 the Hetzner host
was cancelled for non-payment, its Postgres and Redis volumes went with it, and the product
has been offline since. If you read one section, read *"Not re-derivable is the wrong
verdict, and the right one is worse"* — the one table the runbook writes off as lost is
rebuilt on every full sync, into a different series, with nothing on the row saying so.

**The whole backup path in ⑧–⑪ and ⑬ is built and not installed.** It was written on
2026-12-17 against a host that does not exist, and each of those steps says so in the step
rather than in a footnote. ⑫ is the exception in that range: its ADD is live shipped code.
*Corrected 2026-12-21: an earlier draft said "⑧–⑬ … each step says so", which is false for
⑫ and would have had a reader hunt for a marker that is correctly absent.*

**Path convention in the cites below:** a path with no prefix is relative to `backend/`
(Go sources) or to the repo root (`docs/`, `deploy/`, `scripts/`, `.env.example`), and is
shortened to the shortest form that identifies one file. Where a basename matches both a
`domain/repository/` interface and its `infrastructure/persistence/` implementation, the
implementation is the one cited and carries a `persistence/` prefix.

The mechanism the re-derivation rests on is not re-derived here: the job pipeline is
[`sync-pipeline.md`](sync-pipeline.md) ①–④ and ⑰, and the transactions→subscriptions→
snapshots rebuild is [`ledger-rebuild.md`](ledger-rebuild.md) ①–② and ⑯–⑱. What a restored
or rebuilt row is *keyed on* is [`identity-and-keys.md`](identity-and-keys.md); ⑰ and the
centrepiece below name the steps they reach into.

```
① WANT: a developer whose host is gone has the product running again on a new box
        └─ need: everything needed to stand it up lives somewhere other than the box,
                 because the box is the thing that was lost
           ⟹ ADD: the entire runtime is a git-tracked compose file plus a migrator that
                  runs on API start, so a clone and one command rebuild the schema
                  deploy/cohost/docker-compose.cohost.yml:8-110
                  backend/cmd/server/main.go:93-104 (migrator.Up at :98)
                  ⚠ A failed migration is a Warn and the server keeps going
                    (main.go:96, :99). The schema gate is in /health instead (⑫), not at
                    boot, so a half-created database starts and serves.

② WANT: the developer's year of payout history comes back without re-typing any of it
        └─ need: an upstream system still holds the authoritative copy of the money, since
                 nothing LedgerGuard stores about a payout originates with LedgerGuard
           ⟹ ADD: SyncHistoryStart = 2010-01-01 as the from-date of a full sync, so the
                  fetch and the rebuild both mean "the entire history"
                  backend/internal/domain/service/ledger_service.go:29 (the var), with the
                  reason at :21-28
                  used for the fetch at backend/internal/infrastructure/queue/processors/
                  transaction_processor.go:91
                  derived as sync-pipeline ①-④ and ledger-rebuild ①; not re-derived here
                  ⚠ This is the single claim the runbook's whole "rebuildable" column rests
                    on (docs/DISASTER_RECOVERY.md:14), and ③-④ are its preconditions.

③ WANT: that re-fetch still reaches Shopify, however long the product has been down
        └─ need: the API version the client puts in the URL is one Shopify still serves on
                 the day of the rebuild, because Shopify retires versions on a schedule
           ⟹ ADD: partnerAPIVersion, one constant, bumped deliberately
                  backend/internal/infrastructure/external/shopify_partner_client.go:111
                  (in the URL at :365, :592, :893, :1294)
                  ⚠ The RISK IS LATENT, NOT PRESENT: the constant is already at 2026-04,
                    the current stable. It has failed once — its own comment records
                    2025-07 falling out of support and returning
                    {"errors":[{"message":"Invalid API version"}]} with a 404 (:106-110) —
                    which is what makes it a durability dependency rather than a bug: a
                    404 here makes every row in ②'s column unobtainable, not merely stale,
                    and the longer the product is down the likelier it is.
                  ⚠ FINDING: future.md:9 still says the constant "is currently 2025-07"
                    and that bumping it is "not urgent — 2025-07 works today", months
                    after it stopped working and after the bump. A recorded-but-wrong
                    reason, in the only place the END-OF-SUPPORT SCHEDULE is tracked as
                    work to do.
                  ⚠ Corrected 2026-12-21: an earlier draft read as though the 404 were
                    current, and called future.md:9 "the only place the version's
                    end-of-support is tracked". The code comment at :106-110 tracks it,
                    and more accurately than future.md does.

④ WANT: the re-fetch can authenticate as that partner organization
        └─ need: a Partner API token, which lived only in the lost database
           ⟹ ADD: the manual re-connect path — the user re-pastes the token and it is
                  encrypted and stored against their partner account
                  internal/interfaces/http/handler/manual_token.go:57 (Encrypt), :100
                  (Create), the column is migrations/000002:7
                  ⚠ The re-connecting user's org becomes the token's org
                    (identity-and-keys ②), so a team that re-connects through a different
                    person gets a differently-owned token than it had.

⑤ WANT: a Partner token restored from a backup is still readable
        └─ need: the key that encrypted it is byte-for-byte the key the new box decrypts
                 with, because AES-256-GCM authenticates and a wrong key cannot be
                 distinguished from corrupt ciphertext
           ⟹ ADD: ENCRYPTION_MASTER_KEY, supplied only through the environment — not in
                  git, and not in any database dump
                  deploy/.env.example:40-43, compose :75, read at
                  backend/internal/infrastructure/config/config.go:269-270
                  used at backend/cmd/server/main.go:132-133,
                  backend/pkg/crypto/aes.go:19-35
                  ⚠ FINDING, AND IT IS ONE-SIDED. .env.example covers both cases correctly:
                    "REUSE the existing 32-hex-char master key so already-encrypted data
                    stays decryptable" (:40-41) and "Only generate a new one for a fresh DB
                    with no encrypted data" (:42). DISASTER_RECOVERY.md:34-35 says generate
                    a FRESH key because "the old ciphertext is gone anyway" and names no
                    other case — it was written for total loss and was not revisited when
                    §5 added a restore path. Following the RUNBOOK after a RESTORE makes
                    every restored partner token permanently undecryptable while leaving
                    the rows in place. Detail ⑤.
                  ⚠ Corrected 2026-12-21: an earlier draft said "neither says which
                    situation it assumes", which is false of .env.example:42 and unfair to
                    the one file that got it right. The defect is the runbook's alone.

⑥ WANT: a key the new box cannot use is noticed before the product looks fine
        └─ need: the boot either refuses to start or reports, by name, the capability it
                 just dropped
           ⟹ ADD (NOT BUILT): nothing does this. Config validation accepts any key of
                  length >= 32 (config.go:398) while NewAESEncryptor requires exactly 32
                  (aes.go:20-21), so a 40-character key passes validation, fails
                  construction, and main.go:134-135 logs one Warn and continues with
                  encryptor == nil.
                  ⚠ encryptor == nil then un-registers the token handler, the app handler,
                    the sync service and the whole queue pipeline by nil-guard
                    (main.go:204, :225, :254, :753). The API is up, /health is green, and
                    the product cannot sync. This is finding F53's shape
                    (docs/DERIVATION_FINDINGS.md:88) reached by a different route.
                  ⚠ A key that is 32 bytes but the WRONG 32 bytes fails later and louder:
                    the encryptor builds, and every decrypt site errors —
                    sync_service.go:167, queue/processor_context.go:47 and
                    handler/app.go:91 — so each sync fails rather than silently not
                    existing. The dangerous case is the unusable key, not the wrong one.

⑦ WANT: somebody can sign in at all once the new box is up
        └─ need: the Firebase service-account file is on the new box, because it is the
                 only thing that verifies an ID token and it is deliberately not in git
           ⟹ ADD: a read-only bind mount of a repo-root firebase-credentials.json, listed
                  as a prerequisite of the deploy procedure
                  deploy/cohost/docker-compose.cohost.yml:69, :87
                  deploy/cohost/README.md:15, :34 (the scp step); .gitignore:35
                  ⚠ FINDING: DISASTER_RECOVERY.md §2 never mentions it. Its clone-and-up
                    block (:25-30) and its ".env values to set" list (:31-33) are complete
                    for the container's environment and silent on the one file beside it.
                    Follow the runbook literally and the bind source does not exist,
                    NewFirebaseAuthService fails, main.go:111-113 warns and continues, and
                    main.go:899 never builds the auth middleware — so every cfg.AuthMW
                    guard in interfaces/http/router/router.go skips its route group. It
                    fails CLOSED, not open, including the bare r.With at that file's :476,
                    which sits inside the :435 guard.
                  ⚠ But NOT "no authenticated route". The Revenue API group is gated on
                    cfg.APIKeyAuthMW (same file, :543-545), built from apiKeySvc with no
                    Firebase dependency at all (main.go:557, :570, :1011). So a
                    Firebase-less boot still registers and SERVES the API-key integrator
                    endpoints (:553-562) while every human-facing route is gone — and after
                    a rebuild those endpoints serve with no valid key in the table to
                    accept, because ⑰'s key_hash rows do not come back.
                  ⚠ The mechanism that makes this SILENT: chi.NewRouter() is built with no
                    NotFound handler (same file, :84), so an unregistered route answers with
                    chi's default plain "404 page not found" — not a 401. An operator sees a
                    wrong URL, not an auth outage, and F53 records the Flutter client
                    rendering exactly those 404s as "Connect Your First App".
                  ⚠ Corrected 2026-12-21: an earlier draft said "router.go registers no
                    authenticated route at all" and stopped before saying what an
                    unregistered route returns. Both halves changed what the step means.

⑧ WANT: the data a re-sync cannot reproduce outlives the host it is stored on
        └─ need: a copy of the database on a machine that is not this machine, because the
                 2026-09 loss took the volume and anything beside it
           ⟹ ADD (BUILT, NOT INSTALLED): a nightly pg_dump piped to gzip and copied to an
                  rclone remote, installed to /usr/local/sbin with a 02:30 UTC cron entry
                  scripts/backup/pg-backup.sh:137-139 (dump), :165-170 (off-box copy)
                  scripts/backup/install-backup.sh:20-33
                  ⚠ NOT INSTALLED ANYWHERE. There is no host. This is finding F9, open
                    since the runbook first specified a nightly dump months before anything
                    implemented one (docs/DERIVATION_FINDINGS.md:29).
                  ⚠ Log rows are excluded by --exclude-table-data=logs (:78) for a logs
                    table that no migration creates — ADR-052 is PROPOSED with no code
                    (DECISIONS.md:1161). The flag is harmless (pg_dump ignores a
                    non-matching exclude pattern) and the script's comment says it is
                    anticipatory (:76-77).

⑨ WANT: a dump that is secretly broken is not filed as a backup
        └─ need: success is asserted only after the archive has been proved readable, since
                 a pg_dump that dies mid-stream still produces a perfectly valid gzip of a
                 truncated file
           ⟹ ADD (BUILT, NOT INSTALLED): four verification gates between the dump and the
                  archive being given its real name — PIPESTATUS on pg_dump, gzip -t, a
                  byte floor, and a CREATE TABLE grep
                  pg-backup.sh:140-148, :151, :153-155, :157-160; mv at :162
                  the five gates, each with its reason, are enumerated in Detail ⑨
                  ⚠ FOUR of the five gates have a test that fails without them —
                    gate 1 at test-pg-backup.sh:99-107, gate 3 at :108-113, gate 4 at
                    :115-120, gate 5 at :122-127. GATE 2, gzip -t, HAS NO TEST: the five
                    cases are happy, dumpfail, tiny, noschema and remotefail (:90, :100,
                    :109, :116, :123), and none corrupts a well-formed archive.
                    Re-derived: 20 assertions here plus 11 in test-restore-check.sh = the
                    31 F9 claims.
                  ⚠ Corrected 2026-12-21: an earlier draft said "every gate is covered by
                    a test that fails without it", citing a range that covers three of
                    them. The untested gate is the one whose absence is hardest to notice,
                    because gates 1 and 3 catch most of what it would.

⑩ WANT: a backup that never left the box does not report success
        └─ need: the success signal is emitted after the off-box copy, not after the write,
                 because a local-only backup is precisely the September failure
           ⟹ ADD (BUILT, NOT INSTALLED): the fifth gate — a failed rclone copy calls die(),
                  and the heartbeat ping is the last thing before success is declared
                  pg-backup.sh:167-168 (the die, with that reason in its message), :177-181
                  ⚠ Corrected 2026-12-21: "the last statement in the script" was wrong —
                    the prune runs at :174, before it, and log "OK" at :183, after.
                  ⚠ FINDING: the gate is conditional on configuration. BACKUP_REMOTE is
                    empty in the example env (deploy/.env.example:17); unset, preflight
                    logs two WARNING lines (:91-96) and the run proceeds to ping the
                    success heartbeat with no copy having been attempted. So the default
                    configuration produces a green heartbeat for a local-only backup — the
                    exact state the gate exists to refuse. No test case covers an unset
                    remote; all five in test-pg-backup.sh set BACKUP_REMOTE (:55).

⑪ WANT: somebody learns that backups have stopped, without anyone remembering to look
        └─ need: the absence of a signal is itself the alarm, and it is judged off the box,
                 because nothing running on a box can report that the box is gone
           ⟹ ADD (BUILT, NOT CONFIGURED): a dead-man's switch — BACKUP_HEARTBEAT_URL pinged
                  only after ⑩, and <url>/fail pinged immediately on any failure
                  pg-backup.sh:42-49 (notify_fail, inside die rather than an ERR trap,
                  with the reason at :35-40), :177-181
                  ⚠ NOTHING IS MONITORING IT TODAY. BACKUP_HEARTBEAT_URL is empty in the
                    example (deploy/.env.example:22); no monitor account exists;
                    DISASTER_RECOVERY.md §5a (:120-143) is a setup instruction, not a
                    resource, and verification.md:333 carries it as an unchecked box
                    assigned to the user. Unset, preflight warns that "nothing will notice
                    when backups stop" (:97-99) and the run continues.

⑫ WANT: an operator can tell an API that answers from an API that works
        └─ need: the health endpoint asserts something the process cannot fake by being
                 alive — specifically that the schema is applied and not dirty
           ⟹ ADD: a SchemaChecker branch in the health handler that degrades to 503 on a
                  dirty or unapplied schema
                  backend/internal/interfaces/http/handler/health.go:57-71, wired
                  main.go:196
                  ⚠ That is the whole of it. Redis, the encryptor (⑥), the Firebase
                    credentials (⑦) and "has any sync ever succeeded" are all outside it,
                    and each of those failures leaves /health at 200 with
                    {"status":"ok","database":"connected","schema":"migrated (v49)"} —
                    whose "status":"ok" is exactly what DISASTER_RECOVERY.md:136-137 tells
                    the uptime monitor to match on.
                  ⚠ Corrected 2026-12-21: an earlier draft quoted the healthy body without
                    the schema field, wording carried from deploy/cohost/README.md:45. On a
                    live database the SchemaChecker branch always fills it (handler/health.go:69,
                    serialised at :29), so the two-field form is never what is returned.
                  ⚠ Its "not configured" branch is unreachable: main.go:87 sets a typed nil
                    that makes h.db != nil true, so a dead database panics into a 500
                    rather than reporting ok. That is finding F52
                    (docs/DERIVATION_FINDINGS.md:87) — and it means the one failure the
                    uptime check does catch, it catches by accident.

⑬ WANT: the backup is known to restore, rather than assumed to
        └─ need: a restore actually performed against a real archive, and asserting rows
                 rather than tables, because an empty restore succeeds
           ⟹ ADD (BUILT, NEVER RUN): restore-check.sh — create a throwaway database,
                  restore with ON_ERROR_STOP=1, count five tables, fail if subscriptions
                  and transactions are both zero, drop the scratch database
                  scripts/backup/restore-check.sh:49-57, :60-67, :69-77 (the empty trap),
                  :42-47 (cleanup on every exit path)
                  ⚠ Its cadence is a human calendar entry and nothing else —
                    DISASTER_RECOVERY.md:109-110 says so in as many words ("a backup that
                    has never been restored is a hypothesis"). verification.md:335 carries
                    "First quarterly restore test" unchecked.
                  ⚠ It checks five of the 27 tables (:60). partner_accounts — the one whose
                    contents ⑤ can render unreadable — is not among them.

⑭ WANT: whoever runs the rebuild knows which tables a re-sync refills and which it does not
        └─ need: the authored/derived split is written down somewhere, since nothing in the
                 schema or the code marks a table as one or the other
           ⟹ ADD: the classification table at the top of the runbook
                  docs/DISASTER_RECOVERY.md:10-17, with its accepted losses at :145-148
                  ⚠ It is a document, not a mechanism: no column, comment or constraint
                    anywhere records provenance, so the table is the only copy and nothing
                    fails when it drifts.
                  ⚠ Checked against the 27 tables the migrations create, it is incomplete
                    in both directions and wrong about its one named loss. The whole
                    comparison is the centrepiece below.

⑮ WANT: the trend line is there again when the partner signs back in
        └─ need: a snapshot per past day, each derived from the transactions known as of
                 that day, because a single point is not a trend
           ⟹ ADD: BackfillHistoricalSnapshots — walk day by day from the earliest stored
                  transaction, re-running the rebuild over the cumulative slice
                  internal/domain/service/ledger_service.go:365-427, run at
                  queue/processors/snapshot_processor.go:59-60, :79
                  derived as ledger-rebuild ⑯; the mechanism is not re-derived here
                  ⚠ So ⑭'s "not re-derivable — accepted loss" for daily_metrics_snapshot is
                    false as written. A writer exists, runs on every full sync, and
                    produces a DIFFERENT series. See the centrepiece.

⑯ WANT: the fee audit still tells the truth after a rebuild
        └─ need: what Shopify actually deducted is a property of the payout line, not of a
                 local setting, so it comes back with the transaction
           ⟹ ADD: per-transaction gross / shopify_fee / processing_fee / tax_on_fees / net
                  columns, filled from the Partner API node
                  backend/migrations/000017_add_revenue_share_tier.up.sql:16-29, with the
                  column comments at :36-42
                  ⚠ The audit compares them against apps.revenue_share_tier, which is
                    AUTHORED — set by a handler (handler/app.go:312-318) and read by the
                    audit (handler/fee_audit_report_handler.go:89, fee_handler.go:43,
                    :206). A rebuild does not restore it.
                  ⚠ FINDING: the two creation paths disagree on the default, and one of
                    them is dead. entity.NewApp sets SMALL_DEV_0 — 0% (entity/app.go:31)
                    and has exactly ONE caller (handler/app.go:185); the single INSERT INTO
                    apps passes revenue_share_tier as a bind parameter
                    (persistence/app_repository.go:26, :37), so migration 000017:3's
                    DEFAULT 'DEFAULT_20' can never fire. After a rebuild every app audits
                    against a 0% expectation, with no provenance field and no warning —
                    the gap itself is loud in the report, a large actual-vs-expected on
                    every transaction, but nothing says the baseline was reset.
                  ⚠ Compounded: future.md:152 records that the reduced plan is a lifetime
                    $1M THRESHOLD, not a static tier, so a single restored or defaulted
                    value cannot be right across an app's history anyway.

⑰ WANT: an integrator's API key keeps working across the rebuild
        └─ need: the stored secret is what authenticates, and only a restored row can
                 supply it, because the plaintext key was shown once and is not kept
           ⟹ ADD: api_keys.key_hash with a unique index on the hash
                  backend/migrations/000012_create_api_keys_table.up.sql:5, :13
                  written at backend/internal/revenue_api/infrastructure/persistence/
                  api_key_repository.go:29
                  ⚠ So ⑭'s "re-provisioned (auto on login / manual)" is wrong for this
                    class of row. There is no local action that restores a key: every
                    integrator must be issued a new one and must change their own
                    configuration. That is a coordination cost on third parties, not a
                    manual re-entry — and per ⑦ the endpoints those keys authenticate are
                    registered and serving before a single valid key exists.
                  ⚠ The team splits for a RELATED but different reason. A first sign-in
                    calls CreateOrganization (middleware/auth.go:113-114), which goes to
                    CreateWithOwner and inserts the organization AND the caller's OWNER
                    membership in one transaction (application/service/org_service.go:85,
                    persistence/org_repository.go:55, the INSERT at :85). So owner rows DO
                    come back — one per person, each in their own new org — and that is
                    exactly why a re-provisioned team is N separate orgs rather than one.
                    What does not come back is the invited-member rows.
                  ⚠ Corrected 2026-12-21: an earlier draft said "nothing re-creates
                    org_members", which is literally false and happens to be the reason the
                    conclusion holds. The repository interface's own comment names the
                    invariant — "an organization with no members is an" orphan — at
                    domain/repository/organization_repository.go:20-27 (the F11 fix).

⑱ WANT: the box is not cancelled for non-payment a second time
        └─ need: the invoice gets paid without anyone remembering, and a failed payment
                 reaches a person, because this is the cause that actually fired
           ⟹ ADD (NOT BUILT): billing auto-pay on a monitored address, plus an
                  invoice/low-balance alert.
                  ⚠ RECORDED, UNOWNED, UNVERIFIED — not unrecorded. It appears three times:
                    DISASTER_RECOVERY.md:22 (in §1, as a provisioning bullet), :114-116
                    ("the highest-value item on the page"), and verification.md:336-337 as
                    an unchecked box. In no ADR, no test, no scheduler, no code. Nothing
                    checks whether it was done and nothing will notice if it lapses again.
                  ⚠ NO STEP ABOVE ADDRESSES THIS CAUSE. ⑧-⑬ would have preserved the data
                    through the event; none of them would have prevented it, and ⑪'s
                    heartbeat would have reported the outage after the fact rather than the
                    unpaid invoice before it.

CONSUMER: nobody, yet. Every step from ⑧ down is unexercised: no host, no cron, no monitor,
no restore ever performed. ①-⑦ are the live path and have been walked exactly once, in
reverse, by the incident. The intended consumers are the operator following
docs/DISASTER_RECOVERY.md §1-§4 and an off-box monitor that does not exist; the eventual
consumer of a successful rebuild is every read surface in the product, which cannot tell a
replayed row from an observed one (⑮, ⑯).
```

## "Not re-derivable" is the wrong verdict, and the right one is worse

`docs/DISASTER_RECOVERY.md:15` marks `daily_metrics_snapshot` **❌ lost · point-in-time; not
re-derivable — accepted loss**, and §6 repeats it (:146). Both are false as written.
`BackfillHistoricalSnapshots` re-creates a row for (almost) every past day, from the stored
transactions, on every full sync (⑮, `ledger_service.go:365-427`). The history comes back.

What does not come back is **the same series**. Six differences are structural rather than
incidental, and the ordering below is by how hard each is to notice — reason 1 is the one an
independent verifier called the strongest-verified claim in this document, and reason 6 is
the one that *used* to be the largest and is now closed:

1. **Every replayed day is risk-bucketed by charge recency alone.** The backfill passes
   `snapshotDate` into the same `rebuildSubscriptions` the live path uses
   (`ledger_service.go:407`), with no reconciliation against Shopify's reported subscription
   status — because Shopify reports status *now*, not as of a past date. Only today's row is
   status-reconciled, by a separate writer that runs after `status_sync`
   (`RefreshTodaySnapshot`, `:429-455`, and the comment at `:429-434` states exactly this).
   So the rows that were *observed* each had one reconciled day in them; the replayed rows
   have none. The series does not merely shift, it changes kind.
2. **`total_subscriptions` is monotonic by construction.** The per-day subscription list is
   built from a cumulative slice that only grows (`:384`, `:395-398`), so a replayed series
   can never show a store leaving — only moving risk bucket. Recorded, as ledger-rebuild ⑯'s
   hazard and at `future.md:393`.
3. **The series has different ends.** The walk starts at the first transaction date and
   stops at the last (`:377-378`, `:387`), and skips days before any transaction exists
   (`:400-403`). Days after the final payout get no row at all, so the trend line ends where
   the money ended rather than today.
4. **The replay inherits every risk in ② and ③.** "Lost, accepted" and "rebuildable" read as
   two independent verdicts in §0's table. They are not: the snapshot replay reads the
   transactions, so if the Partner API version is retired (③) or the token is unrecoverable
   (④, ⑤), the snapshot history is not approximately recoverable, it is unobtainable.
5. **The revenue window has a different cut-off, so every replayed row under-reports its own
   last day.** A replayed row's trailing 30 days ends at `snapshotDate`, which is that day's
   **midnight** (`ledger_service.go:410-411`); the observed row's ends at `now`, intraday
   transactions included. The code states the difference itself, at `:445-447`, and
   ledger-rebuild ⑯ carries it as "One row, two different cut-offs". *Added 2026-12-21 after
   review: the first draft listed four differences and called them structural rather than
   incidental, which reads as exhaustive. This one was already written down in two places in
   this repo.*
6. **The denominator was on a different grain, and no longer is.**
   `RefreshTodaySnapshot` counts the **persisted** subscriptions (`:441`); the backfill
   counts its **in-memory per-domain** list (`:407`). `future.md:387-392` measures the gap on a real
   app — 1016 per-domain against 926 persisted, a ~10% step — and roots it in
   `ON CONFLICT (shopify_gid)` collapsing several domains onto one GID. **Migration 000049
   removed that mechanism**: the conflict target is now `(app_id, myshopify_domain)`
   (`persistence/subscription_repository.go:45`) and the prune is on the domain too (`:123`),
   which is identity-and-keys ⑨. The two sides now agree on grain, so the step is gone and
   the denominators match. What survives is smaller and still live: the persisted set has
   been pruned of departed domains (identity-and-keys ⑬) while the cumulative slice can never
   drop one, so today's reconciled row can sit **below** the replayed series' final point.

**Is the list complete?** For the snapshot table, these six are every difference I can
derive between `BackfillHistoricalSnapshots` and `RefreshTodaySnapshot` by reading both
writers end to end plus `ComputeAllMetrics`. **I am not claiming it is exhaustive** — two of
the six were missed on the first pass and both were already documented elsewhere in this
repo, which is the base rate this process actually has. Treat it as "six found, by that
method", not "six exist".

**And nothing on a row says which kind it is.** `migrations/000006` has no provenance
column, and the write is `ON CONFLICT (app_id, date) DO UPDATE` on both paths
(`persistence/daily_metrics_snapshot_repository.go:30`, `:108`), so a replayed day
overwrites an observed one in place. The table's own comment calls it an "immutable audit
trail … never deleted" (`migrations/000006:2`, `:37`), and CLAUDE.md §9 repeats it. Both are true of the value —
ledger-rebuild ⑱ makes that point — and false of `DELETE`, by **two** paths, not one:
`ResetAppData` deletes it by `app_id` like any other sync artifact
(`persistence/admin_repository.go:238-244`), and `app_id` carries
`REFERENCES apps(id) ON DELETE CASCADE` (`migrations/000006:5`), so deleting an app row takes
its whole snapshot history with it. *Corrected 2026-12-21: an earlier draft said ResetAppData
"is the only delete path there is".*

So the accurate verdict is not "lost". It is: **re-derived into a different series, written
over the old one, indistinguishable from it afterwards.** That is worse than a loss, because
a loss is visible.

### All 27 tables, and what §0 does not say about them

**Method, so the count can be re-derived:** `grep -h 'CREATE TABLE' backend/migrations/*.up.sql`
over the 49 migrations at `055892d` yields **27 tables**. For each, `grep -rn 'INSERT INTO
<table>' backend/internal/` finds its writer, and the class is what that writer reads from.
Four classes are needed, not §0's three — the fourth is the one above. The class is decided
by what the writer READS, which is why two tables moved between classes under review: a
writer that re-asks a live third party cannot be class A however deterministic its code is.

| Class | Tables | Count |
|---|---|---|
| **A — re-derived exactly** (writer reads Shopify's immutable record or stored transactions, deterministically) | `transactions`, `subscriptions`, `app_events`, `api_subscription_status`, `api_usage_status`, and the Partner-API columns of `apps` | 5 + part of `apps` |
| **B — re-derived differently** (a writer runs and produces another value) | `daily_metrics_snapshot`, `shops`, `app_reviews` | 3 |
| **C — re-authored** (a person or an external org must supply it again) | `users`, `organizations`, `partner_accounts`, `notification_preferences`, `user_preferences`, `device_tokens`, `app_plan_labels`, `app_mobile_links`, `billing_subscriptions`, and the user-set columns of `apps` | 9 + part of `apps` |
| **D — gone** (no writer can produce the lost rows) | `org_members`, `org_invitations`, `org_audit_log`, `audit_log`, `api_audit_log`, `api_keys`, `daily_insight`, `subscription_events`, `sync_jobs` | 9 |

5 + 3 + 9 + 9 = 26, with `apps` counted in both A and C — the one table whose split is
**per column, not per table** (`persistence/app_repository.go:26`; `revenue_share_tier` and
`app_store_slug` are user-set per ⑯, and
`queue/processors/event_processor.go:120-124` writes the install count with a targeted update
specifically so a sync cannot clobber them).

*Corrected 2026-12-21, after review:* `shops` and `app_reviews` were in class A, and both are
class B for the same reason — **their writer asks a live third party what is true today, not
what was true then.** `shops` brand data is fetched per domain from the live storefront
(`queue/processors/store_processor.go:146`), so a store that has gone offline since never
gets its row back, which contradicted this document's own cost toggle. `app_reviews` is
re-scraped from the live App Store listing (`application/service/sync_service.go:247`,
`queue/processors/review_processor.go:65`) and so returns reviews as they stand today, edits
and deletions included. `app_reviews` additionally sits behind a class-C precondition: both
writers refuse to run while `app.AppStoreSlug == ""` (`sync_service.go:247`,
`review_processor.go:54`), and that slug is user-set — so the table stays empty until a human
re-types it, and is then repopulated with a different set of reviews.

Set against §0's six rows, which name roughly ten of the 27:

- **Class D is almost entirely absent from both §0 and §6.** The three audit logs
  (`audit_log`, `org_audit_log`, `api_audit_log`), `daily_insight` and `org_invitations`
  appear in neither. `daily_insight` is the interesting one: it is an LLM's prose about a
  day's snapshot (`persistence/daily_insight_repository.go:27`, migration 000007:17-18), so it is
  non-reproducible twice over — the model's output is not deterministic, and the snapshot it
  described is now a class-B replay.
- **`sync_jobs` is class D and worthless**, which is why losing it costs nothing: recovery
  reads it to re-enqueue in-flight work (sync-pipeline ⑰), and after a total loss there is
  no in-flight work to recover.
- **`subscription_events` is class D in principle and empty in practice.** Its only writers
  are four `subEventRepo.Create` calls in `webhook_service.go` (`:189`, `:313`, `:381`,
  `:456`), and nothing delivers those webhooks (F26; two of the four handlers also cannot
  match an app at all — identity-and-keys ⑳). The table F3 was reopened to protect survives
  a rebuild now and has nothing in it to survive with.
- **Three live-third-party reads are in neither §0 nor §6** — `shops`, `app_reviews` and,
  by the same logic, anything else re-asked rather than re-read. §0's "rebuildable" column
  quietly assumes the upstream is an immutable ledger. It is for `transactions`; it is not
  for a storefront or a review listing.
- **Redis is in no class and is in §0 nowhere**, correctly: `lg_redisdata` holds queue
  contents, locks, progress and the metrics cache, all of which Postgres' `sync_jobs` and the
  startup recovery sweep re-establish (sync-pipeline ⑰-⑲). It is the one volume whose loss
  genuinely costs nothing.

*The list above is complete against the 27 tables as enumerated by that grep at `055892d`,
and will be wrong the first time a migration adds a table. The class definitions survive
that; the counts do not.*

## Detail

<details><summary>⑤ — what a regenerated master key makes permanently unreadable</summary>

`AESEncryptor` is AES-256-GCM with the nonce prepended (`pkg/crypto/aes.go:39-47`). `Open`
authenticates, so decryption under the wrong key returns an error, not garbage
(`:58-61`) — there is no silent-wrong-plaintext failure mode, and equally no way to tell a
wrong key from a corrupt ciphertext.

Exactly one column holds ciphertext today:
`partner_accounts.encrypted_access_token` (`migrations/000002:7`), written at
`manual_token.go:57` and read at `:132`. A key change makes every such row a permanent
error: the row stays, `GetToken` 500s, and the only repair is for the user to re-paste the
token, which overwrites it (`:68-72`).

This is why the contradiction in ⑤ matters in exactly one scenario, and it is the scenario
the runbook is for. **After a total loss** — the case the runbook's §0 assumes — the
ciphertext is gone with the volume and a fresh key costs nothing; the runbook is right.
**After a restore from ⑧'s dump** — the case the whole of §5 exists to make possible —
reusing the key is mandatory and the runbook's instruction is destructive; `.env.example` is
right. The two documents each describe one branch as if it were the only one, and the
runbook is the one a person reads under pressure.

**Where I looked, before calling the branch distinction unrecorded:** `DECISIONS.md`
(full-file grep for `ENCRYPTION`, `master key`, `encrypt`), `IMPLEMENTATION_LOG.md`,
`future.md`, `TEST_PLAN.md`, `verification.md`, `DATABASE_SCHEMA.md`, `docs/designs/`,
`docs/prds/`, `docs/developer/`, `docs/derivations/` (no existing chain covers encryption at
rest), `docs/DERIVATION_FINDINGS.md`, the comments in `pkg/crypto/aes.go` and
`config.go:393-402`, migration 000002's comments, and `git log -S ENCRYPTION_MASTER_KEY`.
The restore branch is named nowhere except `.env.example:41-43`, which does not mention the
runbook, and the runbook does not mention it.

</details>

<details><summary>⑨ — the five gates, and the failure each one is for</summary>

The script's own header states the principle: "a backup nobody checks is not a backup", and
a script that reports success on a broken dump "also silences the monitor"
(`pg-backup.sh:7-11`). The gates are between the dump and the success report, and in this
order:

| # | Gate | Cite | The failure it is for |
|---|---|---|---|
| 1 | `PIPESTATUS[0]` on `pg_dump` | `:140`, `:143-148` | A dump that dies mid-stream still produces a perfectly valid gzip of a truncated file, so `pipefail` alone reports the pipeline's status without saying which half failed (`:133-135`). |
| 2 | `gzip -t` | `:151` | The archive is corrupt on disk even though both processes exited 0. |
| 3 | `wc -c` ≥ `BACKUP_MIN_BYTES` | `:153-155` | A dump that produced almost nothing. The floor defaults to 10 KiB and `.env.example:25-27` tells you to raise it once the real size is known, "a floor far below the true size catches nothing". |
| 4 | `grep -q 'CREATE TABLE'` | `:157-160` | A dump with no schema. It restores clean and empty — the single most deceptive outcome, because every naive check passes. |
| 5 | `rclone copy` succeeded | `:165-170` | A local-only backup, which is the September failure verbatim; its `die` message says so. |

Only after all five does `:177-181` ping the heartbeat. A failure at any of them calls
`die()`, which pings `<url>/fail` first (`:50-54`). `notify_fail` lives inside `die` rather
than in an `ERR` trap, and the comment records why: most failures here are raised as
`cmd || die "…"`, which does not fire `ERR`, and an earlier version pinged `/fail` for some
failures and silently skipped it for others — "including the off-box copy" (`:35-40`).

Three bugs found by writing the tests are recorded at `IMPLEMENTATION_LOG.md:2986-2993`,
along with the test harness fooling itself once: 400 repeated bytes gzip to about 30, so the
size-floor case was passing a dump that should have cleared the floor. The padding is now
`/dev/urandom` (`test-pg-backup.sh:84-86`).

Gate 5's conditionality is the gap, and it is ⑩'s finding rather than this toggle's: all
five test cases set `BACKUP_REMOTE` (`test-pg-backup.sh:55`), and the unset path — the
example file's default — reaches the success ping with no copy attempted.

</details>

<details><summary>Which .env a rebuild should write, and the one place it says the other thing</summary>

Four sources name the file the backup scripts read, and three agree:

- `deploy/cohost/README.md:33` — `cp deploy/.env.example .env` at the repo root, cloned to
  `/opt/ledgerguard` (`:31`). Its compose line passes `--env-file /opt/ledgerguard/.env`
  explicitly, with a comment warning that `-f deploy/cohost/…` makes Compose look for `.env`
  *in that directory* instead (`:40-42`).
- `deploy/.env.example:2` — `cp deploy/.env.example .env`, repo root.
- `pg-backup.sh:21` and `restore-check.sh:14` — default `/opt/ledgerguard/.env`.
- `install-backup.sh:13` — default `$REPO_DIR/.env`, the same file.

`docs/DISASTER_RECOVERY.md:27` says `cp deploy/.env.example deploy/cohost/.env` — the one
location the deploy README warns against, and the one location none of the three backup
scripts will find. Compose still works, because `:28` passes that path to `--env-file`. The
backup install does not: `install-backup.sh:18` exits with "env file not found", which is at
least loud. §5's own install block (`:93-97`) assumes the repo-root file, so the runbook
disagrees with itself across two sections.

A second, quieter gap in the same place: `:31-33` tells you to "grep the compose for the
full list" of `.env` values. That instruction is sound for the container — all 22 `${VAR}`
references in `docker-compose.cohost.yml` are present in `deploy/.env.example`, verified by
diffing the two key sets. But the five `BACKUP_*` variables are read by the scripts and not
by the container, so they appear in no compose file; grepping the compose finds none of
them, and §2's inline list does not name them either. §5, two pages later, depends on all
five.

**And one value in §2's list exists nowhere else at all.** `ELASTIC_PASSWORD`
(`DISASTER_RECOVERY.md:33`) appears in no compose file and is not in `deploy/.env.example` —
a tree-wide grep returns that one line and nothing more. It is a leftover from ADR-051's
Elasticsearch stack, which was never deployed and whose host was the one that was lost
(`DECISIONS.md:1182-1184`). So an operator rebuilding under pressure is told to set a seventh
secret, is told to grep the compose for the full list, and will find neither the variable nor
anything that consumes it.

</details>

<details><summary>What a full re-sync costs, and why "rebuildable" is not free</summary>

Re-derivation is not a restore: it is a full sync per app, from `SyncHistoryStart` (②),
through the whole wave pipeline. Concretely, per app:

- **Every transaction is re-fetched over the Partner API** with cursor pagination from
  2010-01-01 (`transaction_processor.go:88-91`), not a trailing window. The scheduled daily
  catch-up cannot do this — it hardwires `lookbackDays: 2` and clamps a non-positive
  override back to it (`application/scheduler/daily_catchup_scheduler.go:39`, `:107-110`), so
  a rebuild requires a deliberate full sync, by hand or by the app-selection trigger
  (`DISASTER_RECOVERY.md:51-53`).
- **The snapshot backfill then replays one rebuild per day** over a cumulative slice (⑮).
  For an app with a year of history that is ~365 rebuilds, batch-upserted in chunks of 50
  (`persistence/daily_metrics_snapshot_repository.go:66-78`).
- **Shop brand data is fetched per new domain** from the live storefront, 500-at-a-time
  progress, concurrency-limited (`queue/processors/store_processor.go:124-160`). After a
  total loss every domain is new, so this is the full set — and a store that has since gone
  offline never gets its brand row back.
- **Only one app syncs at a time**, held by a per-app distributed lock (sync-pipeline ⑥),
  and a full sync is minutes rather than seconds (sync-pipeline ④). A partner with four apps
  rebuilds them serially.

None of that is recorded as a recovery cost anywhere; §4 presents the rebuild as three
numbered steps and a `curl` (`:46-58`). The honest summary is that "rebuildable" means
*obtainable again by running the product for a while*, and that the window in which the
numbers are wrong-but-serving is the length of that while.

</details>

## The reusable core = 6 pieces

Strip the Shopify and Hetzner names out and the shape anyone could lift is:

1. **Classify data by what re-creates it, not by whether it is important.** Three classes is
   the tempting number — safe, lost, rebuildable — and it hides the fourth: *re-created
   differently*. That class is the dangerous one, because the row comes back, looks
   authoritative, and is not the row you lost.
2. **A derived row needs a provenance marker or the classification is unenforceable.** If
   nothing on the row says whether it was observed or replayed, the only record of the
   difference is a document, and documents drift silently while schemas do not.
3. **A backup reports success only after the copy has left the machine.** Every gate before
   that is about the archive being readable; the last one is about it existing somewhere the
   failure cannot reach. A gate that is skipped when its configuration is absent is not a
   gate — it is a default.
4. **Silence is the alert, and the thing that judges the silence cannot live on the box.**
   A heartbeat is the only monitor that reports "nothing happened", and a monitor hosted on
   the subject reports nothing when the subject dies.
5. **Separate the key from the data it protects, then say which branch you are on.** Advice
   to reuse a key and advice to regenerate one are both correct, for opposite situations, and
   whichever one is written in the document people read under pressure is the one that gets
   followed.
6. **Name the cause that actually fired, and check whether your fix addresses it.** This
   outage was an unpaid invoice. Every control built afterwards reduces the damage of the
   next one and prevents none; writing that sentence down is what stops a backup script
   being mistaken for a solution.

## What this does not include

- **How a sync is executed, locked, recovered or reported.** The queue, the waves, the
  per-app lock and the crash-recovery sweep are [`sync-pipeline.md`](sync-pipeline.md); ②,
  ⑮ and the cost toggle cite it and stop. Whether a *completed* sync can be trusted is Task
  3's `sync-truthfulness.md`, not this chain.
- **How transactions become subscriptions, MRR and snapshots.** The inference rules, the
  price, the risk state and the snapshot writers are
  [`ledger-rebuild.md`](ledger-rebuild.md) ①-⑱. This chain reaches into ⑯-⑱ for the replay
  and adds nothing to the mechanism.
- **What a restored or rebuilt row is keyed on**, and what a rename, a plan change or a
  reinstall does to it — [`identity-and-keys.md`](identity-and-keys.md), whose four events
  are orthogonal to this one.
- **Whether the numbers are right.** A recovered row says nothing about the amount on it;
  that is [`earnings-and-fees.md`](earnings-and-fees.md) and
  [`plan-and-price.md`](plan-and-price.md). ⑯ covers only the fee *baseline* a rebuild
  resets.
- **Any backup of anything that is not Postgres.** `firebase-credentials.json` (⑦), the
  `.env` (⑤), the TLS material and the Firebase Hosting build are each outside the dump and
  outside this chain's only ADD at ⑧; the first two are named in steps, the last two are
  re-created from scratch per §3 (`DISASTER_RECOVERY.md:39-44`).
- **Log durability.** ADR-051 and ADR-052 are planned and proposed respectively, with no
  code; ⑧ excludes a `logs` table that does not exist. What logs there are go to
  `docker logs` and die with the container.
- **Point-in-time recovery, replication or any RPO better than 24 hours.** The design is one
  nightly dump with 14 days of local retention (`.env.example:23-24`); a loss at 02:29 UTC
  loses the day. No alternative was weighed anywhere, and nothing records a target RPO.
