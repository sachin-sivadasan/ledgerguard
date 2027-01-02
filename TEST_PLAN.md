# Test Plan – LedgerGuard

> ## ⚠ The ✓ column is not evidence — audited 2026-12-21
>
> **6 of 20 randomly sampled ✓ rows are true as stated.** Sample drawn with seed `20261221` over
> all 597 ✓ rows, no cherry-picking; each row audited against the code by an agent that had to
> return `file:line` evidence and read the test body, not just match its name. The 95% interval is
> **15%–52%**. That interval was computed before the backend half was sampled separately and its
> *floor* no longer stands: at the backend lower bound of 62%, the 266 backend rows alone yield
> **≥165** true rows, so the whole-file total cannot be as low as the 15% bound implies. The
> conclusion is unchanged at every point in the range that survives: **a ✓ in this file does not,
> on its own, mean the behaviour is covered.**
>
> | Verdict | n | What it means |
> |---|---|---|
> | TRUE | 6 | A test exists, drives the behaviour, and asserts the stated outcome |
> | **DEAD-APP** | 9 | The only covering test is in `frontend/app/` — the Bloc app, not deployed. For `FW-*` rows a ✓ means "was true of the Bloc app in 2025"; this file never recorded the switch to `frontend-flutter/` |
> | PARTIAL | 4 | The first clause of the Expected Result is asserted and the second is not — "200" without "account updated", "marked failed" without "with error_message" |
> | FALSE — unreachable | 1 | A test exists whose fixture cannot reach the claimed path (RC-002) |
> | FALSE — no test | 0 | Nothing in the sample was fabricated outright |
>
> Plus two rows found false **before** the sample and therefore not in it: **Q-034** (no test at all
> *— covered as of 2026-12-23, see the row*)
> and **Q-035** (its test builds a job type that cannot enter the branch it claims).
>
> ### What changed since that audit — 2026-12-23
>
> **The sampled figures above were NOT re-estimated.** They were measured with a recorded seed
> over the 597 ✓ rows as the file stood on 2026-12-21; re-stating them without re-drawing the
> sample would be the exact failure this banner is about. They still describe the file as of
> that date.
>
> What has been corrected row-by-row since, each with the row itself now carrying the truth
> rather than the banner carrying it for them:
>
> | Rows | Was | Now |
> |---|---|---|
> | O-001…O-007 | ✓ for a flow deleted in `76dc996` | struck through, **DELETED CODE** (F114) |
> | Q-080…Q-084 | ✓ | **NOT TESTED — needs a DB harness** (F115) |
> | Q-024, Q-062 | ✓ for constants no test uses | ✓ **mechanism only**, with the untested part named (F116) |
> | FW-065 | claimed the opposite of its own test | corrected to what the test asserts (F113) |
> | Q-034, Q-090 | ✓ with no test | genuinely covered as of 2026-12-23, with the files cited (F99, F115) |
> | §10 | unsampled | a table showing which chat modules have tests (F117) |
>
> **One guard now runs on every build:** `TestPlanNamesNoDeletedSymbols` fails if this file names
> a backticked identifier that exists nowhere in the tree. That is the F114 / RC-004 class, and
> it is the only part of the ✓ column a scan can honestly check — it makes **no** claim about
> whether a ✓ means the behaviour is tested. Nothing detects the reverse drift, either: a row
> marked NOT TESTED that later gains a test stays marked. Said plainly rather than implied.
>
> **Three systematic causes, not one bad section:**
> 1. **The app switch was never recorded.** **No test in `frontend-flutter/test/` pumps a real
>    screen.** Its 20 files are models, parsers and providers plus two using `testWidgets`, and
>    neither covers a screen: `report_hero_layout_test.dart` rebuilds `LgPage`'s layout chain by
>    hand and its own comment says it "guards the *pattern*, not any specific screen — removing
>    `IntrinsicHeight` from a real `_HeroRow` would still regress prod without failing here", and
>    `widget_test.dart`'s app-renders smoke test ends `}, skip: true` (`:79`) pending Firebase test
>    mocks, so it never runs. Every `testWidgets` test that pumps a page lives in the stale Bloc
>    app. Four of the nine DEAD-APP rows describe behaviour that still ships, untested; two
>    describe widgets that no longer exist anywhere.
>
>    *(Corrected 2026-12-21, after review: an earlier version of this banner said "no page or
>    widget tests at all", which is false — one widget test exists — and called the skipped smoke
>    test "coverage", which is the exact error this document indicts. It also contradicted itself
>    thirty lines later. Both found by a review of this PR's own claims.)*
> 2. **A ✓ was awarded for a test whose *name* matched the row**, without checking that every clause
>    of the Expected Result is asserted. Several PARTIALs are *unfalsifiable*: the mock's `Update` is
>    `return nil` with no call counter, or the fixture's data structure makes the claimed invariant
>    impossible to violate.
> 3. **Fixtures that identify things differently from production.** RC-002's fixture names a
>    transaction kind by GID substring; production switches on `__typename`. **No test anywhere sets
>    `__typename: "AppUsageSale"`**, so the USAGE branch of revenue classification is never executed
>    — and RC-001 passes only because `default:` also returns RECURRING, i.e. it would pass if the
>    whole mapping were deleted. CLAUDE.md §7 requires RECURRING and USAGE never to be mixed.
>
> ### Legend, added 2026-12-21
>
> - **`✓ Bloc`** — the covering test is in `frontend/app/`, the Bloc app, which is **not deployed**.
>   Not evidence about `frontend-flutter/`, the app that ships. **327 rows** carry this: FW 200,
>   FB 94, FE 19, FBLOC 5, FS 6, FD 3. The prefix→app mapping was confirmed before the relabel — fifteen
>   rows sampled across the five prefixes (FBLOC and FD exhaustively), every one resolving to
>   `frontend/app/test/`, zero to `frontend-flutter/test/`. No prefix is mixed.
>   **(Extended 2026-12-21, same day: `FS` — 6 rows, `SnackbarService` — was missed by the first
>   pass, which took its prefix list from the audit sample instead of from this file's structure.
>   It confirmed those five prefixes were Bloc-era and never asked whether they were all of them.
>   `SnackbarService` exists only in `frontend/app/`, lib and test both. `FR` and `FU` are also
>   inside the Flutter block but carry no ✓ at all, so there was nothing to relabel. Total is
>   therefore **327**, not 321.)**
>   Most of these describe behaviour that **still ships and is untested in the live app**, not dead
>   code: `RiskSummary` and `NotificationPreferences` both live on in `frontend-flutter/lib/`
>   without tests. The live suite's two `testWidgets` files are a hand-built layout-pattern guard
>   and a **skipped** smoke test; neither pumps a real screen and neither corresponds to any `FW`
>   row.
> - **`✓`** — the covering test is in the Go backend or `scripts/`. **Audited separately: 31 of 40
>   randomly sampled backend rows are true** (seed `20261221003`, drawn over all 266, 95% CI
>   **62%–88%**). The backend half is genuinely better than the whole-file figure above, which was
>   dominated by the Bloc rows — but it is **not uniformly** better, and the breakage is
>   concentrated rather than diffuse. Verdicts: 31 TRUE, 5 PARTIAL, 3 FALSE-no-test, 1
>   FALSE-unreachable.
>
> ### Where the backend ✓ fails — §11, the queue
>
> **All five queue rows in the sample came back PARTIAL or FALSE; 14 of the 15 non-queue rows
> hold.** Two mechanisms, and only one of them is fixable by writing a better assertion:
>
> 1. **The constant lives in `main.go` and the test passes a different one.** Q-024 claims "Redis
>    every 2s, DB every 30s"; those numbers exist only at `cmd/server/main.go:945`, and every test
>    passes the two intervals *equal* (`0, 0` or `1h, 1h`) — so a bug swapping them would pass.
>    Q-062 claims "job recovered when TTL expires"; `heartbeatTTL = 20m` is asserted nowhere and
>    **no test in the repo advances miniredis time**, so TTL expiry is inferred from "key absent",
>    never exercised. The ✓ was awarded for the mechanism; the row was written about the
>    configuration.
> 2. **The behaviour is in SQL and there is no database.** Q-082 and Q-090 are the two outright
>    FALSEs. `ErrStatusConflict` appears in **no test file at all** — verified independently — and
>    `recoverStuckJobs`, the periodic path Q-090 describes, is called by no test. Both sit behind
>    `RowsAffected() == 0` or the periodic loop. These are not assertion failures; they need a DB
>    harness, the same gap §17.2's UPS-002 and §20's LED-012 already admit as `Pending (no host)`.
>    **The whole §11.9 block (Q-080…Q-084) rests on this untested code.**
>
> ### What holds, and why
>
> Every one of the 31 TRUEs is a row whose truth lives *inside* a unit — the risk engine, the
> metrics engine, `maskToken`, the role middleware, `parseAmounts`, the ledger atomicity guards.
> Code that takes values and returns values, where a test can assert the actual answer. The
> failures are all rows whose truth depends on something *outside* it: how `main.go` wires a
> dependency, what a real provider returns, a constant only production sets, a flow that no longer
> exists.
>
> **The Go mocks are mostly good.** The signature that sank the Flutter half — asserting a status
> code against a mock whose write is `return nil` with no call counter — is largely **absent**
> here: `m.created = user`, `upsertBatchTxs = txs`, `subRepo.subscriptions`, real `deleteCalls`
> and `upsertCalls` counters. That is why the rate is what it is.
>
> **Era cuts the opposite way from the Flutter half.** The two rows written alongside their code in
> December 2026 — MON-005 and LED-010 — are the two best-evidenced rows in the whole sample. The
> oldest §4 and §5 rows also hold, largely because their Expected Results are modest ("400, bad
> request"). The era that fails is the §11 hardening batch, where rows were written as a
> *specification of the fix* and the ✓ marks the fix landing, not a test covering it.
>
> **Caution for anyone editing this file:** `FB` IDs are **not unique** — `FB-080`…`FB-091` appear
> twice, under both `F1.6 AppSelectionBloc` and `F8. NotificationPreferencesBloc Tests`. A match on
> `| FB-085 |` hits two different scenarios. Key edits on prefix and line, not on the ID.
>
> ### Stale rows: §3.1 describes deleted code
>
> **All seven OAuth rows (O-001…O-007) still carry a ✓ for a flow that no longer exists.** Commit
> `76dc996` ("remove dead OAuth flow") deleted it, and `shopify_oauth.go:14-16` now states that
> *"The Shopify Partner API has no OAuth authorization flow; access tokens are created manually in
> the Partner Dashboard."* One row was sampled; the other six were not audited but describe the
> same removed feature. **Left in place deliberately rather than deleted, so the decision is yours
> and visible.**
>
> Also unmeasured and adjacent: four of the six chat modules — `metrics`, `store_health`,
> `subscriptions`, `earnings` — have **no test files at all**, which bears on §10's rows.
>
> **Until a row is re-verified, treat its ✓ as a claim.** Recorded as **F111**. The two solid rows in
> the sample (`Q-074`, `RST-003`) were both written against real mechanisms — Lua against miniredis,
> and a stubbed `docker` asserting an exit code — which is the shape worth copying.


## Testing Strategy

### Unit Tests
- Test individual functions and methods in isolation
- Mock external dependencies (database, APIs)
- Located alongside source files (`*_test.go`)

### Integration Tests
- Test component interactions
- Use test database or in-memory implementations
- Located in `*_integration_test.go` files

### End-to-End Tests
- Test full API flows
- Run against test environment
- Located in `e2e/` directory (future)

---

## Test Scenarios

### 1. Infrastructure

#### 1.0 Auth Middleware – DB Error Handling
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| AUTH-001 | User lookup fails with `ErrUserNotFound` | Auto-creates user, returns 200 | ✓ |
| AUTH-002 | User lookup fails with DB connection error | Returns 503 "service temporarily unavailable" | ✓ |
| AUTH-003 | User create fails with DB error | Returns 503 "service temporarily unavailable" | ✓ |

#### 1.0b App Lookup – DB Error Handling
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| AL-001 | `resolvePartnerAccount` with `ErrPartnerAccountNotFound` | Returns 404 | ✓ |
| AL-002 | `resolvePartnerAccount` with DB connection error | Returns 503 | ✓ |
| AL-003 | `resolvePartnerAccount` (org path) with `ErrPartnerAccountNotFound` | Returns 404 | ✓ |
| AL-004 | `resolvePartnerAccount` (org path) with DB connection error | Returns 503 | ✓ |
| AL-005 | `resolveAppFromRequest` with `ErrAppNotFound` | Returns 404 | ✓ |
| AL-006 | `resolveAppFromRequest` with DB connection error | Returns 503 | ✓ |
| AL-007 | `resolveAppFromRequest` with nil app (no error) | Returns 404 | ✓ |

#### 1.0c Frontend Dashboard – Service Unavailable (Bloc)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FD-001 | API returns 503 | Emits `DashboardServiceUnavailable` state | ✓ Bloc |
| FD-002 | Auto-retry after 503 succeeds | Emits `DashboardLoaded` after retry | ✓ Bloc |
| FD-003 | Max retries exhausted (3×) | Stops retrying after 4 total calls | ✓ Bloc |

#### 1.1 Health Endpoint
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| H-001 | GET /health with healthy DB | 200, status: "ok", database: "connected" | ✓ |
| H-002 | GET /health with unhealthy DB | 503, status: "degraded", database: "disconnected" | ✓ |
| H-003 | GET /health with no DB configured | 200, status: "ok", database: "not configured" | ✓ |

#### 1.2 Configuration
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| C-001 | Load config with defaults | Uses default values | ✓ |
| C-002 | Load config from YAML file | Reads all values from file | ✓ |
| C-003 | Env vars override file | Env takes precedence over file | ✓ |
| C-004 | Load config from env vars only | Uses env var values | ✓ |
| C-005 | Generate valid DSN | Correct PostgreSQL connection string | ✓ |

---

### 2. Authentication

#### 2.1 Auth Middleware
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| A-001 | Missing Authorization header | 401, unauthorized | ✓ |
| A-002 | Invalid Authorization format | 401, unauthorized | ✓ |
| A-003 | Invalid/expired token | 401, unauthorized | ✓ |
| A-004 | Valid token, existing user | 200, user in context | ✓ |
| A-005 | Valid token, new user | 200, user auto-created with OWNER role | ✓ |
| A-006 | Valid token, user creation fails | 500, internal error | ✓ |

#### 2.2 Role Middleware
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| R-001 | No user in context | 401, unauthorized | ✓ |
| R-002 | ADMIN accessing ADMIN route | 200, allowed | ✓ |
| R-003 | OWNER accessing ADMIN route | 200, allowed (OWNER is superset) | ✓ |
| R-004 | ADMIN accessing OWNER-only route | 403, forbidden | ✓ |
| R-005 | Multiple roles allowed | 200, allowed if user has any | ✓ |

---

### 3. Integrations

#### 3.1 Shopify OAuth
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
> **This whole flow was deleted.** Commit `76dc996` removed it; `shopify_oauth.go:14-16` records
> that the Partner API has no OAuth authorization flow and tokens are entered manually. The
> functions these rows describe — StartOAuth, OAuthCallback, GenerateOAuthURL, ExchangeCode (named
> without backticks deliberately: they are not symbols in this codebase any more) — return **zero
> hits** across the tree, so no surviving test is possible. The
> rows outlived their code by one commit and nobody swept the table (F114). Kept, struck through,
> because the history of what was once tested is the useful part.

| O-001 | ~~Generate OAuth URL~~ | — | **DELETED CODE** (F114) |
| O-002 | ~~Exchange code for token (success)~~ | — | **DELETED CODE** (F114) |
| O-003 | ~~Exchange code for token (error)~~ | — | **DELETED CODE** (F114) |
| O-004 | ~~StartOAuth handler~~ | — | **DELETED CODE** (F114) |
| O-005 | ~~Callback missing code~~ | — | **DELETED CODE** (F114) |
| O-006 | ~~Callback no user in context~~ | — | **DELETED CODE** (F114) |
| O-007 | ~~Callback success~~ | — | **DELETED CODE** (F114) |

#### 3.2 Encryption
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| E-001 | Encrypt and decrypt | Original data recovered | ✓ |
| E-002 | Same plaintext different ciphertext | Non-deterministic (random IV) | ✓ |
| E-003 | Invalid key length | Error returned | ✓ |
| E-004 | Invalid ciphertext | Error returned | ✓ |
| E-005 | Wrong key decryption | Error returned | ✓ |

#### 3.3 Manual Token (ADMIN only)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| M-001 | Add token success | 201, token encrypted, masked in response | ✓ |
| M-002 | Add token missing token | 400, bad request | ✓ |
| M-003 | Add token missing partner_id | 400, bad request | ✓ |
| M-004 | Add token no user | 401, unauthorized | ✓ |
| M-005 | Add token updates existing | 200, account updated | ✓ |
| M-006 | Get token success | 200, masked token returned | ✓ |
| M-007 | Get token not found | 404, not found | ✓ |
| M-008 | Get token no user | 401, unauthorized | ✓ |
| M-009 | Revoke token success | 200, token deleted | ✓ |
| M-010 | Revoke token not found | 404, not found | ✓ |
| M-011 | Revoke token no user | 401, unauthorized | ✓ |
| M-012 | Mask token function | Correctly masks last 4 chars | ✓ |

#### 3.4 Shopify Partner Client
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| P-001 | Fetch apps success | Returns list of apps | ✓ |
| P-002 | Fetch apps GraphQL error | Returns error | ✓ |
| P-003 | Fetch apps HTTP error | Returns error | ✓ |
| P-004 | Fetch apps empty | Returns empty list | ✓ |

#### 3.5 App Management
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| AP-001 | Get available apps success | 200, apps from Partner API | ✓ |
| AP-002 | Get available apps no partner account | 404, not found | ✓ |
| AP-003 | Get available apps no user | 401, unauthorized | ✓ |
| AP-004 | Select app success | 201, app created | ✓ |
| AP-005 | Select app already exists | 409, conflict | ✓ |
| AP-006 | Select app missing fields | 400, bad request | ✓ |
| AP-007 | Select app no user | 401, unauthorized | ✓ |
| AP-008 | List apps success | 200, user's apps | ✓ |
| AP-009 | List apps no partner account | 404, not found | ✓ |
| AP-010 | List apps no user | 401, unauthorized | ✓ |

---

### 4. Domain

#### 4.1 LedgerService
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| LS-001 | Rebuild from transactions success | Subscriptions created, MRR calculated | ✓ |
| LS-002 | Separates RECURRING and USAGE | MRR = RECURRING only, Usage separate | ✓ |
| LS-003 | Computes expected renewal date | next_charge = last_charge + interval | ✓ |
| LS-004 | Classifies risk state | 31-60 days past due = ONE_CYCLE_MISSED | ✓ |
| LS-005 | Separate revenue by type | Returns recurring/usage arrays | ✓ |
| LS-006 | Deterministic rebuild | Same input → same output | ✓ |
| LS-007 | No transactions | Returns empty result | ✓ |
| LS-008 | Detects annual billing | 365-day pattern = ANNUAL | ✓ |

#### 4.2 Risk Engine
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RE-001 | Active with future charge date | SAFE | ✓ |
| RE-002 | 0-30 days past due (grace period) | SAFE | ✓ |
| RE-003 | 31-60 days past due | ONE_CYCLE_MISSED | ✓ |
| RE-004 | 61-90 days past due | TWO_CYCLES_MISSED | ✓ |
| RE-005 | >90 days past due | CHURNED | ✓ |
| RE-006 | No expected charge date | SAFE (default) | ✓ |
| RE-007 | DaysPastDue nil charge date | Returns 0 | ✓ |
| RE-008 | DaysPastDue future charge date | Returns 0 | ✓ |
| RE-009 | DaysPastDue past charge date | Returns correct days | ✓ |
| RE-010 | RiskStateFromDaysPastDue boundary | Correct state at boundaries | ✓ |
| RE-011 | ClassifyAll batch operation | All subscriptions classified | ✓ |
| RE-012 | CalculateRiskSummary | Correct counts per state | ✓ |
| RE-013 | CalculateRevenueAtRisk | ONE_CYCLE + TWO_CYCLES MRR | ✓ |
| RE-014 | IsAtRisk helper | true for ONE/TWO CYCLE MISSED | ✓ |

#### 4.3 Metrics Engine
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ME-001 | Calculate Active MRR | Sum of SAFE subscription MRR | ✓ |
| ME-002 | Calculate Active MRR annual | Annual / 12 = monthly | ✓ |
| ME-003 | Calculate Revenue at Risk | ONE_CYCLE + TWO_CYCLES MRR | ✓ |
| ME-004 | Calculate Usage Revenue | Sum of USAGE transactions | ✓ |
| ME-005 | Calculate Total Revenue | RECURRING + USAGE + ONE_TIME - REFUNDS | ✓ |
| ME-006 | Calculate Renewal Success Rate | SAFE / Total = decimal | ✓ |
| ME-007 | Renewal rate no subscriptions | Returns 0 | ✓ |
| ME-008 | Renewal rate all safe | Returns 1.0 | ✓ |
| ME-009 | Compute all metrics | Returns complete snapshot | ✓ |
| ME-010 | Compute metrics empty inputs | Returns zeros | ✓ |

#### 4.4 AI Insight Service
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| AI-001 | Generate insight Pro tier | 80-120 word brief returned | ✓ |
| AI-002 | Generate insight Free tier | ErrProTierRequired | ✓ |
| AI-003 | AI provider error | Error returned | ✓ |
| AI-004 | User not found | Error returned | ✓ |
| AI-005 | Build prompt | Contains key metrics | ✓ |

#### 4.5 Notification Service
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| NS-001 | Register device success | Token stored, preferences created | ✓ |
| NS-002 | Register device invalid platform | ErrInvalidPlatform | ✓ |
| NS-003 | Register device duplicate same user | No error, no duplicate | ✓ |
| NS-004 | Register device transfers to new user | Token moved to new user | ✓ |
| NS-005 | Unregister device success | Token removed | ✓ |
| NS-006 | Unregister device not found | ErrDeviceTokenNotFound | ✓ |
| NS-007 | Unregister other user's token | ErrDeviceTokenNotFound | ✓ |
| NS-008 | Send critical alert success | Notification sent to all devices | ✓ |
| NS-009 | Send critical alert disabled | No notification sent | ✓ |
| NS-010 | Send critical alert no devices | No error, no notification | ✓ |
| NS-011 | Send daily summary success | Summary sent to all devices | ✓ |
| NS-012 | Send daily summary disabled | No notification sent | ✓ |
| NS-013 | Get preferences existing | Returns user preferences | ✓ |
| NS-014 | Get preferences not found | Returns default preferences | ✓ |
| NS-015 | Update preferences success | Preferences updated | ✓ |

#### 4.7 Slack Notification Provider
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| SL-001 | Send slack message success | Message delivered, 200 OK | ✓ |
| SL-002 | Send slack empty webhook URL | ErrInvalidWebhookURL | ✓ |
| SL-003 | Send slack non-200 response | ErrSlackWebhookFailed | ✓ |
| SL-004 | Send slack invalid URL | Error returned | ✓ |
| SL-005 | Send slack timeout | Error returned | ✓ |
| SL-006 | Slack color constants valid | All hex codes valid | ✓ |
| SL-007 | Slack integration critical alert | Sends to Slack with danger color | ✓ |
| SL-008 | Slack integration no webhook | No Slack message sent | ✓ |
| SL-009 | Slack integration daily summary | Sends to Slack with info color | ✓ |
| SL-010 | Slack + Push both configured | Both receive notifications | ✓ |
| SL-011 | Slack fails, push continues | Push still sent despite Slack error | ✓ |

#### 4.8 Revenue Classification
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RC-001 | AppSubscriptionSale | RECURRING | ✓ re-verified 2026-12-21 |
| RC-002 | AppUsageSale | USAGE | ✓ re-verified 2026-12-21 |
| RC-003 | AppOneTimeSale | ONE_TIME | ✓ re-verified 2026-12-21 |
| RC-004 | ~~AppRefund~~ → `AppSaleAdjustment` and `AppSaleCredit` | REFUND | ✓ re-verified 2026-12-21 — **the row named a `__typename` that does not exist**; the two real ones are now covered |

---

### 5. Sync Engine

#### 5.1 SyncService
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| SS-001 | SyncApp success | Transactions fetched and stored | ✓ |
| SS-002 | SyncApp app not found | Error returned | ✓ |
| SS-003 | SyncApp fetch error | Error returned | ✓ |
| SS-004 | SyncApp no transactions | Success, 0 count | ✓ |
| SS-005 | SyncAllApps success | All apps synced, results returned | ✓ |

#### 5.2 SyncHandler
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| SH-001 | SyncAllApps success | 200, results array | ✓ |
| SH-002 | SyncAllApps no user | 401, unauthorized | ✓ |
| SH-003 | SyncAllApps no partner | 404, not found | ✓ |
| SH-004 | SyncApp success | 200, sync result | ✓ |
| SH-005 | SyncApp no user | 401, unauthorized | ✓ |
| SH-006 | SyncApp invalid ID | 400, bad request | ✓ |

#### 5.3 Transaction Sync (Future)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| S-001 | First sync (empty DB) | All transactions imported | Pending |
| S-002 | Incremental sync | Only new transactions added | Pending |
| S-003 | Duplicate transaction | Ignored (idempotent) | Pending |
| S-004 | API rate limit hit | Retry with backoff | Pending |

---

### 6. API Endpoints (Future)

#### 6.1 Workspaces
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| W-001 | Create workspace | 201, workspace created | Pending |
| W-002 | Get workspace (owner) | 200, workspace data | Pending |
| W-003 | Get workspace (no access) | 403, forbidden | Pending |

---

## Running Tests

```bash
# Run all tests
go test ./... -v

# Run with coverage
go test ./... -cover

# Run specific package
go test ./internal/delivery/http -v

# Run with race detection
go test ./... -race
```

---

## Coverage Goals

| Package | Target | Current |
|---------|--------|---------|
| internal/domain | 90% | - |
| internal/usecase | 80% | - |
| internal/delivery/http | 70% | - |
| internal/repository | 70% | - |
| Overall | 75% | - |

---

## Frontend Tests (Flutter)

### F1. Unit Tests (Bloc)

#### F1.1 AuthBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-001 | Initial state | AuthInitial | ✓ Bloc |
| FB-002 | AuthCheckRequested user logged in | [AuthLoading, Authenticated] | ✓ Bloc |
| FB-003 | AuthCheckRequested user not logged in | [AuthLoading, Unauthenticated] | ✓ Bloc |
| FB-004 | SignInWithEmail success | [AuthLoading, Authenticated] | ✓ Bloc |
| FB-005 | SignInWithEmail invalid credentials | [AuthLoading, AuthError] | ✓ Bloc |
| FB-006 | SignInWithEmail user not found | [AuthLoading, AuthError] | ✓ Bloc |
| FB-007 | SignInWithGoogle success | [AuthLoading, Authenticated] | ✓ Bloc |
| FB-008 | SignInWithGoogle cancelled | [AuthLoading, Unauthenticated] | ✓ Bloc |
| FB-009 | SignInWithGoogle failure | [AuthLoading, AuthError] | ✓ Bloc |
| FB-010 | SignOut success | [AuthLoading, Unauthenticated] | ✓ Bloc |
| FB-011 | SignOut failure | [AuthLoading, AuthError] | ✓ Bloc |

#### F1.2 OnboardingBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-020 | Connect Shopify Partner | Navigate to app selection | Pending |
| FB-021 | Select app success | Emit app selected state | Pending |
| FB-022 | Select app failure | Emit error state | Pending |

#### F1.3 DashboardBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-030 | Initial state | DashboardInitial | ✓ Bloc |
| FB-031 | Load metrics success | [Loading, Loaded] | ✓ Bloc |
| FB-032 | Load metrics failure | [Loading, Error] | ✓ Bloc |
| FB-033 | Load metrics empty | [Loading, Empty] | ✓ Bloc |
| FB-034 | Refresh metrics success | [Loaded(refreshing), Loaded] | ✓ Bloc |
| FB-035 | Refresh metrics failure | [Loaded(refreshing), Loaded] keeps data | ✓ Bloc |
| FB-036 | Refresh when not loaded | Triggers load | ✓ Bloc |
| FB-037 | Refresh returns empty | [Loaded(refreshing), Empty] | ✓ Bloc |

#### F1.4 SubscriptionBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-040 | Load subscriptions | Emit list of subscriptions | Pending |
| FB-041 | Filter by risk state | Emit filtered list | Pending |
| FB-042 | View subscription detail | Emit detail state | Pending |

#### F1.5 PartnerIntegrationBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-070 | Initial state | PartnerIntegrationInitial | ✓ Bloc |
| FB-071 | CheckStatus when connected | [Loading, Connected] | ✓ Bloc |
| FB-072 | CheckStatus when not connected | [Loading, NotConnected] | ✓ Bloc |
| FB-073 | CheckStatus failure | [Loading, Error] | ✓ Bloc |
| FB-074 | ConnectWithOAuth success | [Loading, Success] | ✓ Bloc |
| FB-075 | ConnectWithOAuth failure | [Loading, Error] | ✓ Bloc |
| FB-076 | SaveManualToken success | [Loading, Success] | ✓ Bloc |
| FB-077 | SaveManualToken invalid | [Loading, Error] | ✓ Bloc |
| FB-078 | Disconnect success | [Loading, NotConnected] | ✓ Bloc |
| FB-079 | Disconnect failure | [Loading, Error] | ✓ Bloc |

#### F1.6 AppSelectionBloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-080 | Initial state | AppSelectionInitial | ✓ Bloc |
| FB-081 | FetchApps success | [Loading, Loaded] | ✓ Bloc |
| FB-082 | FetchApps with previous selection | [Loading, Loaded(selectedApp)] | ✓ Bloc |
| FB-083 | FetchApps no apps | [Loading, Error] | ✓ Bloc |
| FB-084 | FetchApps failure | [Loading, Error] | ✓ Bloc |
| FB-085 | AppSelected updates state | Loaded with selectedApp | ✓ Bloc |
| FB-086 | AppSelected in wrong state | No change | ✓ Bloc |
| FB-087 | ConfirmSelection success | [Saving, Confirmed] | ✓ Bloc |
| FB-088 | ConfirmSelection failure | [Saving, Error] | ✓ Bloc |
| FB-089 | ConfirmSelection no selection | No change | ✓ Bloc |
| FB-090 | LoadSelectedApp exists | [Confirmed] | ✓ Bloc |
| FB-091 | LoadSelectedApp not exists | No change | ✓ Bloc |

---

### F2. UseCases

#### F2.1 Authentication
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FU-001 | GetCurrentUser | Returns user or null | Pending |
| FU-002 | SignInWithEmail | Returns user on success | Pending |
| FU-003 | SignOut | Clears user session | Pending |

#### F2.2 Metrics
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FU-010 | GetDashboardMetrics | Returns KPI snapshot | Pending |
| FU-011 | GetSubscriptions | Returns subscription list | Pending |
| FU-012 | GetSubscriptionDetail | Returns single subscription | Pending |

---

### F3. Repository Tests

#### F3.1 AuthRepository
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FR-001 | Sign in with Firebase | Returns user data | Pending |
| FR-002 | Token refresh | New token fetched | Pending |
| FR-003 | Sign out | Session cleared | Pending |

#### F3.2 MetricsRepository
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FR-010 | Fetch metrics from API | Returns parsed metrics | Pending |
| FR-011 | API error handling | Throws domain exception | Pending |

---

### F4. Widget Tests

#### F4.1 Core Widgets
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-001 | MetricCard renders | Shows value and label | Pending |
| FW-002 | RiskBadge colors | Correct color per state | Pending |
| FW-003 | SubscriptionTile | Shows subscription info | Pending |

#### F4.2 LoginPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-010 | Renders email and password fields | Two TextFormFields visible | ✓ Bloc |
| FW-011 | Renders login button | Sign In button visible | ✓ Bloc |
| FW-012 | Renders Google sign in button | Continue with Google visible | ✓ Bloc |
| FW-013 | Renders signup link | Don't have an account? + Sign Up | ✓ Bloc |
| FW-014 | Shows loading indicator | CircularProgressIndicator when AuthLoading | ✓ Bloc |
| FW-015 | Shows error message | Error text when AuthError | ✓ Bloc |
| FW-016 | Dispatches SignInWithEmail | Event added on button tap | ✓ Bloc |
| FW-017 | Dispatches SignInWithGoogle | Event added on Google button tap | ✓ Bloc |
| FW-018 | Disables buttons when loading | onPressed is null | ✓ Bloc |

#### F4.3 SignupPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-020 | Renders email and password fields | Two TextFormFields visible | ✓ Bloc |
| FW-021 | Renders create account button | Create Account button visible | ✓ Bloc |
| FW-022 | Renders Google sign up button | Continue with Google visible | ✓ Bloc |
| FW-023 | Renders login link | Already have an account? + Sign In | ✓ Bloc |
| FW-024 | Shows loading indicator | CircularProgressIndicator when AuthLoading | ✓ Bloc |
| FW-025 | Shows error message | Error text when AuthError | ✓ Bloc |
| FW-026 | Dispatches SignInWithGoogle | Event added on Google button tap | ✓ Bloc |
| FW-027 | Disables buttons when loading | onPressed is null | ✓ Bloc |

#### F4.4 RoleGuard Widget
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-030 | Shows child for owner when owner required | Child visible | ✓ Bloc |
| FW-031 | Hides child for admin when owner required | Child hidden | ✓ Bloc |
| FW-032 | Shows child for owner when admin required | Child visible | ✓ Bloc |
| FW-033 | Shows child for admin when admin required | Child visible | ✓ Bloc |
| FW-034 | Shows fallback when role not met | Fallback widget visible | ✓ Bloc |
| FW-035 | Shows nothing when role not loaded | SizedBox.shrink | ✓ Bloc |
| FW-036 | Shows loading when showLoading true | CircularProgressIndicator | ✓ Bloc |

#### F4.5 ProGuard Widget
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-040 | Shows child for Pro tier | Child visible | ✓ Bloc |
| FW-041 | Hides child for Starter tier | Child hidden | ✓ Bloc |
| FW-042 | Shows fallback for Starter tier | Fallback widget visible | ✓ Bloc |

#### F4.6 ManualIntegrationPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-050 | Shows content for owner | Form fields visible | ✓ Bloc |
| FW-051 | Shows content for admin | Form fields visible | ✓ Bloc |
| FW-052 | Shows loading while role loading | CircularProgressIndicator | ✓ Bloc |
| FW-053 | Shows access denied for non-admin | Access denied message | ✓ Bloc |

#### F4.7 PartnerIntegrationPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-060 | Renders page title | "Partner Integration" visible | ✓ Bloc |
| FW-061 | Renders OAuth connect button | "Connect Shopify Partner" visible | ✓ Bloc |
| FW-062 | Dispatches ConnectWithOAuth | Event added on button tap | ✓ Bloc |
| FW-063 | Shows Manual Token for admin | Form fields visible for admin | ✓ Bloc |
| FW-064 | Shows Manual Token for owner | Form fields visible for owner | ✓ Bloc |
| FW-065 | Manual Token section when role not loaded | **Form SHOWN** | ✓ Bloc — *corrected 2026-12-23 (F113)*: the row claimed "Form hidden" and its covering test is named `shows Manual Token section even when role not loaded` and asserts `findsOneWidget`. The test comment records the change ("shown to all users for development convenience"); the row was never updated. The test matched the code; the row did not |
| FW-066 | Dispatches SaveManualToken | Event added with form values | ✓ Bloc |
| FW-067 | Validates Partner ID required | Error message shown | ✓ Bloc |
| FW-068 | Validates API Token required | Error message shown | ✓ Bloc |
| FW-069 | Shows loading indicator | CircularProgressIndicator when loading | ✓ Bloc |
| FW-070 | Shows connected state | Partner ID and Disconnect visible | ✓ Bloc |
| FW-071 | Dispatches Disconnect | Event added on button tap | ✓ Bloc |
| FW-072 | Shows error message | Error text when error state | ✓ Bloc |
| FW-073 | Shows success state | Connected card visible | ✓ Bloc |
| FW-074 | Hides buttons when loading | Connect buttons not visible | ✓ Bloc |
| FW-075 | Checks status on init | Event added on page load | ✓ Bloc |

#### F4.8 AppSelectionPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-080 | Renders page title | "Select App" visible | ✓ Bloc |
| FW-081 | Fetches apps on init | FetchAppsRequested dispatched | ✓ Bloc |
| FW-082 | Shows loading indicator | CircularProgressIndicator when loading | ✓ Bloc |
| FW-083 | Shows error message | Error text when error state | ✓ Bloc |
| FW-084 | Dispatches FetchApps on retry | Event added on retry tap | ✓ Bloc |
| FW-085 | Shows list of apps | App names visible | ✓ Bloc |
| FW-086 | Shows app descriptions | Description text visible | ✓ Bloc |
| FW-087 | Shows install counts | Install count visible | ✓ Bloc |
| FW-088 | Dispatches AppSelected on tap | Event added with app | ✓ Bloc |
| FW-089 | Shows Confirm button when selected | "Confirm Selection" visible | ✓ Bloc |
| FW-090 | Hides Confirm button when not selected | Button not visible | ✓ Bloc |
| FW-091 | Dispatches ConfirmSelection | Event added on confirm tap | ✓ Bloc |
| FW-092 | Shows saving indicator | "Saving..." text visible | ✓ Bloc |
| FW-093 | Disables selection when saving | Taps don't dispatch events | ✓ Bloc |
| FW-094 | Shows selected app indicator | Check icon visible | ✓ Bloc |

#### F4.9 DashboardPage
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-100 | Renders page title | "Executive Dashboard" visible | ✓ Bloc |
| FW-101 | Fetches metrics on init | LoadDashboardRequested dispatched | ✓ Bloc |
| FW-102 | Shows loading indicator | CircularProgressIndicator when loading | ✓ Bloc |
| FW-103 | Shows error message | Error text when error state | ✓ Bloc |
| FW-104 | Dispatches LoadDashboard on retry | Event added on retry tap | ✓ Bloc |
| FW-105 | Empty state shows message | "No Metrics Yet" visible | ✓ Bloc |
| FW-106 | Empty state shows sync button | "Sync Data" button visible | ✓ Bloc |
| FW-107 | Empty state dispatches refresh | RefreshDashboardRequested on tap | ✓ Bloc |
| FW-108 | Empty state custom message | Custom message visible | ✓ Bloc |
| FW-109 | Displays Renewal Success Rate | Rate percentage visible | ✓ Bloc |
| FW-106 | Displays Active MRR | MRR value visible | ✓ Bloc |
| FW-107 | Displays Revenue at Risk | Risk value visible | ✓ Bloc |
| FW-108 | Displays Churned metrics | Churned value and count visible | ✓ Bloc |
| FW-109 | Displays Usage Revenue | Usage value visible | ✓ Bloc |
| FW-110 | Displays Total Revenue | Total revenue value visible | ✓ Bloc |
| FW-111 | Displays Revenue Mix chart | Recurring/Usage/One-time visible | ✓ Bloc |
| FW-112 | Displays Risk Distribution chart | Safe/At Risk/Critical visible | ✓ Bloc |
| FW-113 | Displays risk counts | Count numbers visible | ✓ Bloc |
| FW-114 | Shows refresh button | Refresh icon in app bar | ✓ Bloc |
| FW-115 | Dispatches Refresh on tap | RefreshDashboardRequested dispatched | ✓ Bloc |
| FW-116 | Shows loading when refreshing | Progress indicator when refreshing | ✓ Bloc |
| FW-117 | Disables refresh when refreshing | Refresh icon hidden | ✓ Bloc |
| FW-118 | Displays Primary KPIs header | Section header visible | ✓ Bloc |
| FW-119 | Displays Revenue & Risk header | Section header visible | ✓ Bloc |
| FW-120 | Shows settings button | Settings icon in app bar | ✓ Bloc |

#### F4.10 PreferencesBloc

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-070 | Initial state | PreferencesInitial | ✓ Bloc |
| FB-071 | Load preferences success | [Loading, Loaded] | ✓ Bloc |
| FB-072 | Load preferences failure | [Loading, Error] | ✓ Bloc |
| FB-073 | Add primary KPI | KPI added to preferences | ✓ Bloc |
| FB-074 | Add duplicate KPI | KPI not duplicated | ✓ Bloc |
| FB-075 | Max 4 KPIs enforced | No more than 4 KPIs | ✓ Bloc |
| FB-076 | Remove primary KPI | KPI removed | ✓ Bloc |
| FB-077 | Remove non-existent KPI | No change | ✓ Bloc |
| FB-078 | Reorder KPIs | KPIs reordered correctly | ✓ Bloc |
| FB-079 | Toggle secondary widget (disable) | Widget disabled | ✓ Bloc |
| FB-080 | Toggle secondary widget (enable) | Widget enabled | ✓ Bloc |
| FB-081 | Save preferences success | [Saving, Saved, Loaded] | ✓ Bloc |
| FB-082 | Save preferences failure | [Saving, Error, Loaded] | ✓ Bloc |
| FB-083 | Reset preferences | Defaults restored | ✓ Bloc |

#### F4.11 DashboardConfigDialog

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-130 | Shows loading state | CircularProgressIndicator visible | ✓ Bloc |
| FW-131 | Shows error with retry | Error message and retry button | ✓ Bloc |
| FW-132 | Shows preferences when loaded | Configuration UI visible | ✓ Bloc |
| FW-133 | Displays all primary KPIs | KPI list visible | ✓ Bloc |
| FW-134 | Displays all secondary widgets | Widget toggles visible | ✓ Bloc |
| FW-135 | Shows unsaved changes indicator | "Unsaved changes" text | ✓ Bloc |
| FW-136 | Remove KPI dispatches event | RemovePrimaryKpiRequested | ✓ Bloc |
| FW-137 | Toggle widget dispatches event | ToggleSecondaryWidgetRequested | ✓ Bloc |
| FW-138 | Save button disabled when no changes | Button disabled | ✓ Bloc |
| FW-139 | Save button enabled when changes | Button enabled | ✓ Bloc |
| FW-140 | Reset button dispatches event | ResetPreferencesRequested | ✓ Bloc |
| FW-141 | Shows KPI count | "(N/4)" format | ✓ Bloc |
| FW-142 | Shows Add KPI when under max | "Add KPI" button visible | ✓ Bloc |
| FW-143 | Hides Add KPI when at max | Button hidden | ✓ Bloc |
| FW-144 | Shows saving indicator | CircularProgressIndicator in button | ✓ Bloc |

#### F4.12 RiskBloc

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-090 | Initial state | RiskInitial | ✓ Bloc |
| FB-091 | Load success | [Loading, Loaded] | ✓ Bloc |
| FB-092 | Load returns null | [Loading, Empty] | ✓ Bloc |
| FB-093 | Load returns empty data | [Loading, Empty] | ✓ Bloc |
| FB-094 | Load fails | [Loading, Error] | ✓ Bloc |
| FB-095 | Refresh success | [Loaded(refreshing), Loaded] | ✓ Bloc |
| FB-096 | Refresh fails | [Loaded(refreshing), Loaded] with original data | ✓ Bloc |
| FB-097 | Refresh when not loaded | Triggers load | ✓ Bloc |

#### F4.13 RiskSummary Entity

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FE-010 | totalSubscriptions calculation | Sum of all counts | ✓ Bloc |
| FE-011 | percentFor calculation | Correct percentage | ✓ Bloc |
| FE-012 | atRiskCount calculation | oneCycle + twoCycles | ✓ Bloc |
| FE-013 | formattedRevenueAtRisk | Currency format | ✓ Bloc |
| FE-014 | hasData check | true when total > 0 | ✓ Bloc |

#### F4.14 RiskBreakdownPage

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-150 | Shows loading state | CircularProgressIndicator visible | ✓ Bloc |
| FW-151 | Shows empty state | "No Risk Data" message | ✓ Bloc |
| FW-152 | Shows error with retry | Error message and retry button | ✓ Bloc |
| FW-153 | Shows app bar title | "Risk Breakdown" visible | ✓ Bloc |
| FW-154 | Shows total subscriptions | Count displayed | ✓ Bloc |
| FW-155 | Shows revenue at risk | Currency value displayed | ✓ Bloc |
| FW-156 | Shows distribution section | Section header visible | ✓ Bloc |
| FW-157 | Shows breakdown by state | Section header visible | ✓ Bloc |
| FW-158 | Shows all risk states | SAFE, ONE_CYCLE_MISSED, etc. | ✓ Bloc |
| FW-159 | Shows legend items | Color legend visible | ✓ Bloc |
| FW-160 | Shows refresh button | Refresh icon in app bar | ✓ Bloc |
| FW-161 | Dispatches refresh on tap | RefreshRiskSummaryRequested | ✓ Bloc |
| FW-162 | Shows loading when refreshing | Progress indicator in app bar | ✓ Bloc |
| FW-163 | Shows pie chart | CustomPaint widget visible | ✓ Bloc |
| FW-164 | Shows risk state descriptions | Description text visible | ✓ Bloc |

---

### F5. RoleBloc Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-050 | Initial state | RoleInitial | ✓ Bloc |
| FB-051 | FetchRole success (owner) | [RoleLoading, RoleLoaded] | ✓ Bloc |
| FB-052 | FetchRole success (admin) | [RoleLoading, RoleLoaded] | ✓ Bloc |
| FB-053 | FetchRole profile not found | [RoleLoading, RoleError] | ✓ Bloc |
| FB-054 | FetchRole unauthorized | [RoleLoading, RoleError] | ✓ Bloc |
| FB-055 | ClearRole clears cache | [RoleInitial] | ✓ Bloc |
| FB-056 | RoleLoaded.isOwner for owner | true | ✓ Bloc |
| FB-057 | RoleLoaded.isOwner for admin | false | ✓ Bloc |
| FB-058 | RoleLoaded.isPro for pro tier | true | ✓ Bloc |
| FB-059 | RoleLoaded.isPro for starter tier | false | ✓ Bloc |
| FB-060 | RoleLoaded.hasRole checks permission | Correct permission check | ✓ Bloc |

---

### F6. InsightBloc Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-070 | Initial state | InsightInitial | ✓ Bloc |
| FB-071 | LoadInsight success | [InsightLoading, InsightLoaded] | ✓ Bloc |
| FB-072 | LoadInsight returns null | [InsightLoading, InsightEmpty] | ✓ Bloc |
| FB-073 | LoadInsight throws InsightException | [InsightLoading, InsightError] | ✓ Bloc |
| FB-074 | LoadInsight throws generic exception | [InsightLoading, InsightError] | ✓ Bloc |
| FB-075 | RefreshInsight success | [Loaded(refreshing), Loaded] | ✓ Bloc |
| FB-076 | RefreshInsight fails with InsightException | [Loaded(refreshing), Loaded(same)] | ✓ Bloc |
| FB-077 | RefreshInsight fails with generic exception | [Loaded(refreshing), Loaded(same)] | ✓ Bloc |
| FB-078 | RefreshInsight from non-loaded state | Triggers LoadInsight | ✓ Bloc |
| FB-079 | RefreshInsight returns null | [Loaded(refreshing), InsightEmpty] | ✓ Bloc |

#### F6.1 DailyInsight Entity

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FE-020 | fromJson parses correctly | All fields parsed | ✓ Bloc |
| FE-021 | fromJson handles missing key_points | Empty list | ✓ Bloc |
| FE-022 | fromJson handles missing summary | Empty string | ✓ Bloc |
| FE-023 | hasKeyPoints returns correct value | true/false based on list | ✓ Bloc |
| FE-024 | formattedGeneratedAt for recent | "X min ago" | ✓ Bloc |
| FE-025 | formattedGeneratedAt for hours ago | "X hours ago" | ✓ Bloc |

#### F6.2 InsightException Classes

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FE-030 | NoAppSelectedInsightException | Correct message and code | ✓ Bloc |
| FE-031 | UnauthorizedInsightException | Correct message and code | ✓ Bloc |
| FE-032 | ProRequiredInsightException | Correct message and code | ✓ Bloc |

---

### F7. AiInsightCard Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-170 | Shows nothing for InsightInitial | SizedBox.shrink | ✓ Bloc |
| FW-171 | Shows loading state with shimmer | Shimmer placeholders visible | ✓ Bloc |
| FW-172 | Shows nothing for InsightEmpty | Card hidden | ✓ Bloc |
| FW-173 | Shows nothing for InsightError | Card hidden | ✓ Bloc |
| FW-174 | Shows insight card when loaded | Card with summary visible | ✓ Bloc |
| FW-175 | Shows key takeaways when present | Bullet points visible | ✓ Bloc |
| FW-176 | Hides key takeaways when empty | Section not visible | ✓ Bloc |
| FW-177 | Shows AI icon | auto_awesome icon visible | ✓ Bloc |
| FW-178 | Shows refresh button when loaded | Refresh icon visible | ✓ Bloc |
| FW-179 | Shows spinner when refreshing | CircularProgressIndicator | ✓ Bloc |
| FW-180 | Can collapse and expand card | AnimatedCrossFade toggles | ✓ Bloc |
| FW-181 | Loads insight on init | LoadInsightRequested dispatched | ✓ Bloc |
| FW-182 | Triggers refresh on button tap | RefreshInsightRequested dispatched | ✓ Bloc |
| FW-183 | Shows generated time | "Generated X ago" visible | ✓ Bloc |

---

### F8. NotificationPreferencesBloc Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FB-080 | Initial state | NotificationPreferencesInitial | ✓ Bloc |
| FB-081 | Load success | [Loading, Loaded] | ✓ Bloc |
| FB-082 | Load fails | [Loading, Error] | ✓ Bloc |
| FB-083 | Load generic exception | [Loading, Error] | ✓ Bloc |
| FB-084 | Toggle critical alerts | Updates preferences | ✓ Bloc |
| FB-085 | Toggle daily summary | Updates preferences | ✓ Bloc |
| FB-086 | Update summary time | Updates preferences | ✓ Bloc |
| FB-087 | Save success | [Loaded(saving), Saved, Loaded] | ✓ Bloc |
| FB-088 | Save fails | [Loaded(saving), Error, Loaded] | ✓ Bloc |
| FB-089 | Does nothing when not loaded | No state change | ✓ Bloc |

#### F8.1 NotificationPreferences Entity

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FE-040 | fromJson parses correctly | All fields parsed | ✓ Bloc |
| FE-041 | fromJson handles missing values | Defaults used | ✓ Bloc |
| FE-042 | toJson serializes correctly | Correct JSON | ✓ Bloc |
| FE-043 | copyWith creates copy | Updated values | ✓ Bloc |
| FE-044 | formattedTime returns correct | "9:30 AM" format | ✓ Bloc |

---

### F9. NotificationSettingsPage Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-190 | Shows app bar title | "Notification Settings" visible | ✓ Bloc |
| FW-191 | Loads preferences on init | LoadRequested dispatched | ✓ Bloc |
| FW-192 | Shows loading indicator | CircularProgressIndicator | ✓ Bloc |
| FW-193 | Shows error state with retry | Error message and button | ✓ Bloc |
| FW-194 | Shows critical alerts section | Toggle visible | ✓ Bloc |
| FW-195 | Shows daily summary section | Toggle and time picker | ✓ Bloc |
| FW-196 | Shows save button | Save Changes visible | ✓ Bloc |
| FW-197 | Save disabled when no changes | onPressed is null | ✓ Bloc |
| FW-198 | Save enabled when has changes | onPressed is not null | ✓ Bloc |
| FW-199 | Shows unsaved changes indicator | Warning text visible | ✓ Bloc |
| FW-200 | Shows saving indicator | Progress in button | ✓ Bloc |
| FW-201 | Dispatches toggle critical | Event dispatched | ✓ Bloc |
| FW-202 | Dispatches toggle summary | Event dispatched | ✓ Bloc |
| FW-203 | Dispatches save | Event dispatched | ✓ Bloc |
| FW-204 | Time picker shows formatted time | "9:00 AM" visible | ✓ Bloc |
| FW-205 | Time picker disabled when summary off | onPressed is null | ✓ Bloc |
| FW-206 | Time picker enabled when summary on | onPressed is not null | ✓ Bloc |
| FW-207 | Shows correct switch values | Initial values shown | ✓ Bloc |
| FW-208 | Shows disabled switch values | Disabled values shown | ✓ Bloc |

---

### F10. ProfilePage Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-210 | Shows app bar title | "Profile" visible | ✓ Bloc |
| FW-211 | Shows loading when unauthenticated | CircularProgressIndicator | ✓ Bloc |
| FW-212 | Shows loading when role loading | CircularProgressIndicator | ✓ Bloc |
| FW-213 | Shows error state | Error message visible | ✓ Bloc |
| FW-214 | Shows user email | Email address visible | ✓ Bloc |
| FW-215 | Shows user initials in avatar | First 2 chars visible | ✓ Bloc |
| FW-216 | Shows role badge for owner | "Owner" badge visible | ✓ Bloc |
| FW-217 | Shows role badge for admin | "Admin" badge visible | ✓ Bloc |
| FW-218 | Shows plan badge for pro | "Pro" badge visible | ✓ Bloc |
| FW-219 | Shows plan badge for free | "Free" badge visible | ✓ Bloc |
| FW-220 | Shows upgrade card for free tier | "Upgrade to Pro" visible | ✓ Bloc |
| FW-221 | Hides upgrade card for pro tier | Upgrade card not visible | ✓ Bloc |
| FW-222 | Shows coming soon snackbar on upgrade | Snackbar message | ✓ Bloc |
| FW-223 | Shows notification settings link | Link visible | ✓ Bloc |
| FW-224 | Shows logout button | "Log Out" visible | ✓ Bloc |
| FW-225 | Shows logout confirmation dialog | Dialog with confirm/cancel | ✓ Bloc |
| FW-226 | Dismisses dialog on cancel | Dialog hidden | ✓ Bloc |
| FW-227 | Dispatches SignOutRequested on confirm | Event dispatched | ✓ Bloc |
| FW-228 | Shows account section | Section header visible | ✓ Bloc |
| FW-229 | Shows settings section | Section header visible | ✓ Bloc |

---

### F11. SnackbarService Tests

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FS-001 | showError displays error snackbar | Error icon and message visible | ✓ Bloc |
| FS-002 | showSuccess displays success snackbar | Check icon and message visible | ✓ Bloc |
| FS-003 | showInfo displays info snackbar | Info icon and message visible | ✓ Bloc |
| FS-004 | showWarning displays warning snackbar | Warning icon and message visible | ✓ Bloc |
| FS-005 | hide removes current snackbar | Snackbar dismissed | ✓ Bloc |
| FS-006 | Does nothing when not initialized | No crash, no snackbar | ✓ Bloc |

---

### F12. Shared Widgets Tests

#### F12.1 ErrorStateWidget
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-230 | Renders title and message | Both text visible | ✓ Bloc |
| FW-231 | Shows retry button when onRetry provided | Button visible and clickable | ✓ Bloc |
| FW-232 | Hides retry button when onRetry null | Button not visible | ✓ Bloc |
| FW-233 | Uses custom icon | Custom icon visible | ✓ Bloc |

#### F12.2 EmptyStateWidget
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-234 | Renders title, message, and icon | All visible | ✓ Bloc |
| FW-235 | Shows action button when provided | Button visible and clickable | ✓ Bloc |
| FW-236 | Hides action button when not provided | Button not visible | ✓ Bloc |

#### F12.3 SectionHeader
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-237 | Renders title | Title text visible | ✓ Bloc |
| FW-238 | Renders trailing widget | Trailing widget visible | ✓ Bloc |

#### F12.4 StatusBadge
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-239 | Renders label and color | Label with colored background | ✓ Bloc |
| FW-240 | Renders icon when provided | Icon visible | ✓ Bloc |

#### F12.5 RoleBadge
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-241 | Renders owner badge | "Owner" text with primary color | ✓ Bloc |
| FW-242 | Renders admin badge | "Admin" text with secondary color | ✓ Bloc |

#### F12.6 PlanBadge
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-243 | Renders pro badge | "Pro" text with star icon | ✓ Bloc |
| FW-244 | Renders free badge | "Free" text with star outline | ✓ Bloc |

#### F12.7 RiskBadge
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-245 | Renders safe badge | "Safe" text with green color | ✓ Bloc |
| FW-246 | Renders one cycle missed badge | Text with warning color | ✓ Bloc |
| FW-247 | Renders two cycles missed badge | Text with danger color | ✓ Bloc |
| FW-248 | Renders churned badge | "Churned" text with grey color | ✓ Bloc |

#### F12.8 InfoTile
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-249 | Renders icon, label, and value | All visible | ✓ Bloc |
| FW-250 | Renders trailing widget | Trailing visible | ✓ Bloc |
| FW-251 | Handles tap | Callback invoked | ✓ Bloc |

#### F12.9 NavigationTile
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-252 | Renders with chevron icon | Chevron visible | ✓ Bloc |
| FW-253 | Handles tap | Callback invoked | ✓ Bloc |

#### F12.10 LoadingOverlay
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-254 | Shows child when not loading | Child visible, no spinner | ✓ Bloc |
| FW-255 | Shows overlay when loading | Spinner visible over child | ✓ Bloc |
| FW-256 | Shows message when provided | Message text visible | ✓ Bloc |

#### F12.11 CardSection
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-257 | Renders title and children | Title and children visible | ✓ Bloc |
| FW-258 | Renders without title | Children visible, no title | ✓ Bloc |

#### F12.12 ContentCard
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FW-259 | Renders child | Child visible in card | ✓ Bloc |

---

### Running Frontend Tests

```bash
# Run all frontend tests
cd frontend/app && flutter test

# Run with coverage
flutter test --coverage

# Run specific test file
flutter test test/blocs/auth_bloc_test.dart

# Watch mode
flutter test --watch
```

---

### Frontend Coverage Goals

| Layer | Target | Current |
|-------|--------|---------|
| Blocs | 90% | - |
| UseCases | 90% | - |
| Repositories | 80% | - |
| Widgets | 70% | - |
| Overall | 80% | - |

---

## 10. AI Chat + GraphQL

> **Four of the six registered modules have no test files at all** — `metrics`, `store_health`,
> `subscriptions`, `earnings` (verified 2026-12-23, F117). The directory holds **seven**;
> `main.go:949-954` registers six — `apps`, `risk`, `subscriptions`, `metrics`, `store_health`,
> `earnings`. So:
>
> | Module | Tests | Registered |
> |---|---|---|
> | `apps` | ✓ 1 file | ✓ |
> | `risk` | ✓ 1 file | ✓ |
> | `sync` | ✓ 2 files | **no** |
> | `metrics`, `store_health`, `subscriptions`, `earnings` | **none** | ✓ |
>
> `sync` is the only module with tests that is not registered, and the only one documented in
> CLAUDE.md §12 that does not run — §12 was corrected on 2026-12-23 to say so (F72). The rows
> below were **not sampled** in the 2026-12-21 audit, so their ✓s carry no verdict either way.


### 10.1 GraphQL Resolvers
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| GQL-001 | Subscriptions query with pagination | Returns page with correct limit/offset | ✓ |
| GQL-002 | Subscription by ID | Returns single subscription or null | ✓ |
| GQL-003 | Metrics snapshot | Returns latest metrics for app | ✓ |
| GQL-004 | Metrics trend with date range | Returns snapshots in range | ✓ |
| GQL-005 | Store health query | Returns risk state for domain | ✓ |
| GQL-006 | Earnings aggregation by type | Groups transactions correctly | ✓ |
| GQL-007 | Risk summary counts | Safe/atRisk/churned calculated correctly | ✓ |

### 10.2 Module Registry
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| REG-001 | Register module | Module accessible by name | ✓ |
| REG-002 | List all tools | Returns tools from all modules with prefixes | ✓ |
| REG-003 | Route tool call | Dispatches to correct module | ✓ |
| REG-004 | Route unknown tool | Returns error result | ✓ |
| REG-005 | Build system prompt | Includes base + module fragments | ✓ |

### 10.3 Risk Module Tools
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RISK-001 | get_risk_summary tool | Executes GraphQL, returns risk counts | ✓ |
| RISK-002 | list_at_risk with filter | Returns filtered at-risk subscriptions | ✓ |
| RISK-003 | get_risk_timeline tool | Returns snapshots over time range | ✓ |
| RISK-004 | Unknown tool name | Returns error | ✓ |

### 10.4 AIClient / OpenAI
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| AI-001 | Convert system message | Maps to openai.ChatMessageRoleSystem | ✓ |
| AI-002 | Convert tool definitions | Maps to openai.Tool with FunctionDefinition | ✓ |
| AI-003 | Convert tool call messages | Maps assistant tool calls correctly | ✓ |
| AI-004 | Convert tool result messages | Maps to tool role with content | ✓ |
| AI-005 | Default model | Uses gpt-4o when no model specified | ✓ |

### 10.5 Chat Handler (SSE)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| CHAT-001 | Simple text response | SSE response event with message | ✓ |
| CHAT-002 | Tool call loop | tool_call → tool_result → response events | ✓ |
| CHAT-003 | Empty messages | 400 Bad Request | ✓ |
| CHAT-004 | No AI provider configured | 503 Service Unavailable | ✓ |
| CHAT-005 | List modules | Returns module names with tool counts | ✓ |
| CHAT-006 | State extraction latest-wins | Last non-error result per module | ✓ |
| CHAT-007 | State extraction skips errors | Error results excluded from state | ✓ |
| CHAT-008 | Generate suggestions | Context-aware suggestions from tool records | ✓ |

### 10.6 Flutter Chat Bloc
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| FBLOC-001 | Send message → response | ChatLoaded with user + assistant messages | ✓ Bloc |
| FBLOC-002 | Tool call streaming | activeToolName set during tool_call event | ✓ Bloc |
| FBLOC-003 | Error event | ChatError with previous messages | ✓ Bloc |
| FBLOC-004 | Clear chat | Resets to ChatInitial | ✓ Bloc |
| FBLOC-005 | Response with data state | Risk/metrics state populated on message | ✓ Bloc |

---

### 11. Queue-Based Sync System

#### 11.1 Enqueue Operations
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-001 | POST /sync/enqueue/{appID}?type=full_sync | 202, job_id returned | ✓ |
| Q-002 | Enqueue with duplicate active job | 409 ErrDuplicateJob | ✓ |
| Q-003 | Enqueue with invalid appID | 404, not found | ✓ |
| Q-004 | Enqueue without auth | 401, unauthorized | ✓ |
| Q-005 | Enqueue with non-owned appID | 403, forbidden | ✓ |
| Q-006 | Redis enqueue failure | DB job marked failed | ✓ |

#### 11.2 Job Progress & Status
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-010 | GET /sync/jobs/{jobID} | 200, status from DB | ✓ |
| Q-011 | GET /sync/jobs/{jobID}/progress | 200, DB + Redis overlay | ✓ |
| Q-012 | Progress for completed job | DB values only (no Redis overlay) | ✓ |
| Q-013 | Progress for full_sync with children | Includes child job progress | ✓ |
| Q-014 | List jobs with filters | Pagination, status/type filters work | ✓ |

#### 11.3 Worker Processing
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-020 | Worker dequeues and processes job | Status: pending → processing → completed | ✓ |
| Q-021 | Worker acquires lock | SETNX succeeds, heartbeat renews | ✓ |
| Q-022 | Worker releases lock on completion | DEL lock key | ✓ |
| Q-023 | Worker handles processing error | Job marked failed with error_message | ✓ |
| Q-024 | Progress tracker dual-writes | Both stores are written; **the 2s/30s cadence is NOT tested** | ✓ mechanism only — *corrected 2026-12-23 (F116)*: every test passes the two intervals **equal** (`0,0` or `1h,1h`), so swapping them would pass. The real values live only at `main.go:945`. The ✓ was awarded for the dual-write and the row was written about the configuration |

#### 11.4 Full Sync Orchestration
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-030 | full_sync dispatches Wave 1 | transaction_sync, event_sync, review_sync enqueued | ✓ |
| Q-031 | full_sync waits for transaction_sync | Polls until complete before Wave 2 | ✓ |
| Q-032 | full_sync dispatches Wave 2 | snapshot_sync, status_sync, store_sync enqueued | ✓ |
| Q-033 | All children complete | Parent marked completed | ✓ |
| Q-034 | Some children fail | Parent marked partial_failure | ✓ **as of 2026-12-23** — `queue/partial_failure_worker_test.go`, `queue/processors/partial_failure_test.go`. Was a bare ✓ with **no test at all** when audited (F99), and the mechanism that finding described is gone: the processor returned the status and the worker's `MarkCompleted` predicate matched zero rows, which is what accidentally preserved it. It now returns `queue.ErrPartialFailure` and the worker records the status (F141) |
| Q-035 | Cancellation propagates to children | All non-terminal children written `cancelled`; terminal ones left alone | ✓ **as of 2026-12-23** — `service.TestCancelJob_WritesCancelledToChildren`. Was a bare ✓ whose only covering test built a single `transaction_sync` job in a fake repo, so the `full_sync` cascade could not be entered even in principle; and the behaviour itself was wrong — children got a Redis flag and no status, leaving `processing` rows the recovery sweeps re-ran (F95) |

#### 11.5 Auto-Sync on App Selection
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-040 | SelectApp triggers sync (queue mode) | full_sync job enqueued with priority=1 | Pending |
| Q-041 | SelectApp triggers sync (direct mode) | SyncApp called in goroutine | Pending |
| Q-042 | SelectApp with sync trigger failure | Warning logged, response still 201 | Pending |
| Q-043 | SelectApp with duplicate job | Silently swallowed, sync_triggered=true | Pending |

#### 11.6 Cancellation
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-050 | Cancel pending job | Status → cancelled | ✓ |
| Q-051 | Cancel processing job | Redis flag set, worker exits cleanly | ✓ |
| Q-052 | Cancel terminal job | Error: already in terminal state | ✓ |
| Q-053 | Cancel full_sync cancels children | All non-terminal children cancelled | ✓ |

#### 11.7 Recovery
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-060 | Startup recovery with stuck jobs | Orphaned processing jobs re-enqueued | ✓ |
| Q-061 | Periodic recovery | 10-min check finds stale heartbeats | ✓ |
| Q-062 | Heartbeat expiry detection | Recovery acts on an **absent** heartbeat key; **expiry itself is not exercised** | ✓ mechanism only — *corrected 2026-12-23 (F116)*: `heartbeatTTL = 20m` is asserted nowhere and **no test in the repo advances miniredis time**, so expiry is inferred from key-absence rather than driven |

#### 11.8 Lock Ownership (Hardening)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-070 | ReleaseLockIfOwner with correct owner | Lock released, returns true | ✓ |
| Q-071 | ReleaseLockIfOwner with wrong owner | Lock NOT released, returns false | ✓ |
| Q-072 | ExtendLockIfOwner with correct owner | TTL extended, returns true | ✓ |
| Q-073 | ExtendLockIfOwner with wrong owner | TTL NOT extended, returns false | ✓ |
| Q-074 | StealLock with correct expected holder | Lock transferred atomically | ✓ |
| Q-075 | StealLock with wrong expected holder | Lock NOT stolen | ✓ |
| Q-076 | GetLockHolder returns current value | Correct workerID or empty | ✓ |

#### 11.9 Status Guards (Hardening)

> **None of these is tested, and none can be without a database harness** (verified
> 2026-12-23, F115). `ErrStatusConflict` appears in **zero** test files. The guard it reports is
> SQL — `WHERE id = $1 AND status IN ('pending','processing')` plus `RowsAffected() == 0` — and
> every `MarkFailed` in a test is a mock: three mutate local state and one literally
> `return nil`. A mock cannot return a conflict its SQL never ran.
>
> The ✓s below are **retained as the intent**, re-marked so no reader takes them as evidence.
> Closing them needs a Postgres-backed test (testcontainers or a CI service container), which is
> a harness this repo does not yet have.

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-080 | MarkStarted on non-pending job | Returns ErrStatusConflict | **NOT TESTED — needs a DB harness** (F115) |
| Q-081 | MarkCompleted on non-processing job | Returns ErrStatusConflict | **NOT TESTED — needs a DB harness** (F115) |
| Q-082 | MarkFailed on terminal job | Returns ErrStatusConflict | **NOT TESTED — needs a DB harness** (F115) |
| Q-083 | MarkPendingIfProcessing on processing job | Status reset to pending | **NOT TESTED — needs a DB harness** (F115) |
| Q-084 | MarkPendingIfProcessing on non-processing job | Returns ErrStatusConflict | **NOT TESTED — needs a DB harness** (F115) |

#### 11.10 Recovery Hardening
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-090 | Grace period skips recently-started jobs | Jobs started < 2 min ago not recovered | ✓ **as of 2026-12-23** — `queue/pending_orphan_recovery_test.go` calls `recoverStuckJobs` directly; it was called by no test when F115 was written |
| Q-091 | Pending jobs re-enqueued without lock release | Locks untouched for pending jobs | ✓ |
| Q-092 | Conditional status update in reEnqueueJob | Already-completed jobs not reset | ✓ |

#### 11.11 Multi-Node Safety
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| Q-100 | Worker on Node A cannot release Node B's lock | Ownership check prevents cross-node release | ✓ |
| Q-101 | Recovery on Node A cleans stale locks from crashed Node B | `ReleaseLockIfJobDead` removes orphaned locks (corrected 2026-12-25: `ForceReleaseLock` has no production caller any more — recovery goes through `ReleaseLockIfJobDead`, which adds the ownership check Q-100 pins) | ✓ |
| Q-102 | Cancelled job not overwritten to failed | `CheckCancelled` check prevents misclassification (corrected 2026-12-25 from `IsCancelled` — processors call the logging wrapper, not the raw method) | ✓ |

---

### 12. Organization Model

#### 12.1 Organization CRUD
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ORG-001 | POST /api/v1/orgs (create org) | 201, org created with OWNER membership | Pending |
| ORG-002 | Create org — duplicate slug | 409, conflict | Pending |
| ORG-003 | GET /api/v1/orgs (list user's orgs) | 200, returns memberships with roles | Pending |
| ORG-004 | GET /api/v1/orgs/{orgId} | 200, org details (requires membership) | Pending |
| ORG-005 | GET /api/v1/orgs/{orgId} — not a member | 403, forbidden | Pending |
| ORG-006 | PUT /api/v1/orgs/{orgId} (update name/slug) | 200, updated (OWNER only) | Pending |

#### 12.2 Member Invitations
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ORG-010 | POST /orgs/{orgId}/invitations | 201, invitation with token + 7-day expiry | Pending |
| ORG-011 | Invite — plan limit exceeded | 403, plan_limit_reached | Pending |
| ORG-012 | Invite — pending invitations count toward limit | 403 when members + pending >= limit | Pending |
| ORG-013 | Invite — duplicate email with PENDING status | 409, already invited | Pending |
| ORG-014 | POST /invitations/{token}/accept | 200, member created with ACTIVE status | Pending |
| ORG-015 | Accept — expired token | 410, invitation_expired | Pending |
| ORG-016 | Accept — already a member | 409, already_member | Pending |
| ORG-017 | Accept — invalid token | 404, not found | Pending |
| ORG-018 | DELETE /orgs/{orgId}/invitations/{id} (revoke) | 200, status → REVOKED | Pending |

#### 12.3 Member Management
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ORG-020 | GET /orgs/{orgId}/members | 200, member list with roles/status | Pending |
| ORG-021 | PUT /members/{id}/role | 200, role changed (ADMIN+ only) | Pending |
| ORG-022 | PUT /members/{id}/suspend | 200, status → SUSPENDED | Pending |
| ORG-023 | Suspend OWNER | 403, cannot_suspend_owner | Pending |
| ORG-024 | PUT /members/{id}/unsuspend | 200, status → ACTIVE | Pending |
| ORG-025 | DELETE /members/{id} (remove) | 200, member removed | Pending |
| ORG-026 | Remove OWNER | 403, cannot_remove_owner | Pending |

#### 12.4 Org Audit Log
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ORG-030 | GET /orgs/{orgId}/audit-log | 200, paginated audit entries | Pending |
| ORG-031 | Invite creates audit entry | action=member.invited logged | Pending |
| ORG-032 | Suspend creates audit entry | action=member.suspended logged | Pending |

#### 12.5 OrgContextMiddleware
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ORG-040 | Request with X-Org-Id — active member | Org set in context, continue | Pending |
| ORG-041 | Request with X-Org-Id — suspended member | 403, account suspended | Pending |
| ORG-042 | Request with X-Org-Id — not a member | 403, not a member | Pending |
| ORG-043 | No X-Org-Id — single org user | Auto-select, continue | Pending |
| ORG-044 | No X-Org-Id — multi-org user | 400, org selection required | Pending |
| ORG-045 | No X-Org-Id — zero orgs | Continue with no org in context | Pending |

---

### 13. Org-Scoped Data Access

#### 13.1 resolvePartnerAccount Helper
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| OSD-001 | Org in context → FindByOrgID succeeds | Returns partner account for org | Pending |
| OSD-002 | Org in context → FindByOrgID fails | 404, no partner account for organization | Pending |
| OSD-003 | No org in context → FindByUserID succeeds | Fallback returns partner account for user | Pending |
| OSD-004 | No org, no user in context | 401, authentication required | Pending |
| OSD-005 | No org, user has no partner account | 404, no partner account found | Pending |

#### 13.2 Handler Org Scoping (integration)
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| OSD-010 | GET /api/v1/apps with org context | Returns apps for org's partner account | Pending |
| OSD-011 | POST /api/v1/sync with org context | Syncs apps for org's partner account | Pending |
| OSD-012 | GET /api/v1/metrics/aggregate with org context | Returns metrics for org's apps | Pending |
| OSD-013 | GET /integrations/shopify/status with org context | Returns status for org's partner account | Pending |
| OSD-014 | Multi-org user without X-Org-Id on data endpoint | 400 from OrgContextMW | Pending |
| OSD-015 | Single-org user on data endpoint (no header) | Auto-selects, returns data | Pending |

#### 13.3 Selected Org Persistence
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| OSD-020 | GET /user/preferences/selected-org — no preference set | 200, org_id: null | Pending |
| OSD-021 | PUT /user/preferences/selected-org with valid org | 200, org persisted | Pending |
| OSD-022 | PUT /user/preferences/selected-org — not a member | 403, not a member | Pending |
| OSD-023 | PUT /user/preferences/selected-org — null to clear | 200, org cleared | Pending |
| OSD-024 | GET /user/preferences/selected-org after set | 200, returns saved org_id | Pending |

---

### 14. Daily Catch-Up Sync

#### 14.1 Scheduler
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| DCS-001 | DailyCatchupScheduler.Start — runs at configured hour | checkAndEnqueue called at 3 AM UTC | Pending |
| DCS-002 | RunOnce — enqueues for all active apps | transaction_sync + event_sync per app with LookbackDays=2 | Pending |
| DCS-003 | RunOnce — skip apps with no partner account | Logged, continues to next app | Pending |
| DCS-004 | RunOnce — queue not enabled | No jobs enqueued, warning logged | Pending |

#### 14.2 Admin/Internal Endpoints
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| DCS-010 | POST /api/v1/admin/sync/daily-catchup | 200, catch-up triggered for all apps | Pending |
| DCS-011 | POST /api/v1/admin/sync/daily-catchup — non-admin | 403, forbidden | Pending |
| DCS-012 | POST /api/v1/internal/sync/daily-catchup | 200, Cloud Scheduler trigger | Pending |

#### 14.3 Lookback Window
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| DCS-020 | TransactionProcessor with LookbackDays=2 | Fetches from now-2d instead of 12-month window | Pending |
| DCS-021 | TransactionProcessor with LookbackDays=0 | Falls back to default 12-month window | Pending |

---

### 15. Revenue API

#### 15.1 API Key Authentication
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RAPI-001 | Valid API key in X-Api-Key header | 200, request proceeds | Pending |
| RAPI-002 | Invalid API key | 401, invalid_api_key | Pending |
| RAPI-003 | Revoked API key | 401, invalid_api_key | Pending |
| RAPI-004 | Missing X-Api-Key header | 401, unauthorized | Pending |

#### 15.2 Rate Limiting
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RAPI-010 | Requests within rate limit | 200, requests succeed | Pending |
| RAPI-011 | Requests exceed rate limit | 429, rate_limit_exceeded | Pending |

#### 15.3 Subscription Status
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RAPI-020 | GET /revenue-api/v1/subscriptions/{gid} | 200, subscription status from read model | Pending |
| RAPI-021 | GET with unknown GID | 404, not found | Pending |
| RAPI-022 | GET with numeric ID (suffix match) | 200, resolves via GID suffix | Pending |
| RAPI-023 | POST /revenue-api/v1/subscriptions/batch | 200, multiple statuses | Pending |

#### 15.4 Usage Status
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RAPI-030 | GET /revenue-api/v1/usage/{gid} | 200, usage status from read model | Pending |
| RAPI-031 | GET /revenue-api/v1/usages?subscription_id={id} | 200, list of usage records | Pending |

#### 15.5 Read Model Builder
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RAPI-040 | RebuildForApp populates api_subscription_status | Read model reflects subscription data | Pending |
| RAPI-041 | RebuildForApp populates api_usage_status | Read model reflects usage transactions | Pending |
| RAPI-042 | POST /admin/rebuild-read-model | 200, read model rebuilt for app | Pending |

### 16. App Events

#### 16.1 storeDomain → Shop GID Resolution
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| EVT-001 | List events, no filters | 200, default page (20), correct totals | ✓ |
| EVT-002 | List events with page/pageSize | 200, correct slice + totalPages | ✓ |
| EVT-003 | Filter `?storeDomain=` matches a subscription | Domain resolved to its `ShopifyShopGID`; `filters.ShopGIDs` set for `IN (...)` query | ✓ |
| EVT-004 | Filter `?storeDomain=` matches no subscription | `filters.ShopGIDs` empty; `StoreDomain` propagated for ILIKE fallback | ✓ |
| EVT-005 | Filter `?storeDomain=` with multiple subs on same domain | All matching GIDs collected into `ShopGIDs` | Pending |

### 17. S1 batch (2026-12-17)

#### 17.1 Money parsing — `parseAmountCents`
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| MON-001 | "19.99", "0.29", "249.00", "0.07" | 1999, 29, 24900, 7 — no cent lost to float | ✓ |
| MON-002 | "1.005" (three decimals) | 101 — half away from zero at the cent | ✓ |
| MON-003 | "-19.99", "-0.29" | -1999, -29 | ✓ |
| MON-004 | "", "not-a-number" | (0, ok=false) — and the caller logs a warning rather than absorbing it | ✓ |
| MON-005 | `parseAmounts` on a real transaction node | gross 1999, net 1699, currency USD | ✓ |

#### 17.2 Upsert tenancy scoping
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| UPS-001 | No `ON CONFLICT (shopify_gid)` in `internal/infrastructure/persistence` | Guard passes; verified it fails when either transaction site is reverted | ✓ |
| UPS-002 | Two apps upsert the same transaction GID (needs a DB) | Two rows, neither reassigned | Pending |

#### 17.3 Platform-admin gate
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| ADM-001 | No user in context | 401 | ✓ |
| ADM-002 | Authenticated OWNER not on the allowlist | 403 | ✓ |
| ADM-003 | Listed operator | 200 | ✓ |
| ADM-004 | Allowlist entry differing in case/whitespace | 200 | ✓ |
| ADM-005 | Empty allowlist | 403 for everyone | ✓ |
| ADM-006 | User with no email | 403 | ✓ |
| ADM-008 | Listed operator whose Firebase email is unverified | 403 "verified email required" | ✓ |
| ADM-009 | Manual Partner-token routes with the platform gate open and the org gate closed | 403 — they must sit behind the org gate, not the operator allowlist | ✓ |
| ADM-007 | `ResetAppData` leaves other apps\' shops rows intact (needs a DB) | Only this app\'s unreferenced domains deleted | Pending |

### 18. Backups (2026-12-17)

Run: `bash scripts/backup/test-pg-backup.sh` and `bash scripts/backup/test-restore-check.sh`.
Both stub `docker`/`rclone`/`curl`, so they need no database, no network and no host.

#### 18.1 `pg-backup.sh`
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| BAK-001 | Healthy dump | Archive kept, copied off-box, heartbeat pinged once, no `.part` left | ✓ |
| BAK-002 | `pg_dump` exits non-zero mid-stream | Rejected despite valid gzip; no archive; `/fail` pinged; success ping NOT sent | ✓ |
| BAK-003 | Archive under `BACKUP_MIN_BYTES` | Rejected; no archive; success ping NOT sent | ✓ |
| BAK-004 | Archive with no `CREATE TABLE` | Rejected — restores clean and empty | ✓ |
| BAK-005 | Off-box copy fails | Fails; success ping NOT sent; `/fail` pinged | ✓ |
| BAK-006 | `--check` with no heartbeat and no remote configured | Warns on both, exits 0, contacts no database | ✓ |
| BAK-007 | Real dump against a real container | — | Pending (no host) |

#### 18.2 `restore-check.sh`
| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| RST-001 | Healthy archive, tables present, rows present | PASSED; newest archive chosen | ✓ |
| RST-002 | Restore errors | Fails, "THIS BACKUP IS NOT USABLE" | ✓ |
| RST-003 | Restores cleanly into an empty database | **Fails** — the trap that makes people trust a bad backup | ✓ |
| RST-004 | No archives present | Fails and says so | ✓ |
| RST-005 | Explicit archive path that does not exist | Fails and says so | ✓ |

### 19. Tenant isolation (2026-12-17)

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| TEN-001 | `GET /apps/{other org's uuid}/reviews` | 404 — not 403, and not the reviews | ✓ |
| TEN-002 | `GET /apps/{own uuid}/reviews` | 200 | ✓ |
| TEN-003 | `RemoveMember` with another org's member ID | `ErrMemberNotInOrg`; member still present; no audit row | ✓ |
| TEN-004 | `SuspendMember` / `UnsuspendMember` / `ChangeRole`, same | Rejected; state unchanged; no audit row | ✓ |
| TEN-005 | `UpdateNotificationPrefs` with another org's member ID | Rejected even though the caller is an admin — of a different org | ✓ |
| TEN-006 | `RevokeInvitation` with another org's invitation | `ErrInvitationNotInOrg`; left pending; no audit row | ✓ |
| TEN-007 | Same-org member suspend + remove | Succeeds — the check does not break the ordinary path | ✓ |
| TEN-008 | Nine chat GraphQL resolvers with another tenant's app/subscription id | Not-found error from each | ✓ |
| TEN-009 | A resolver with no user in context | Error, not data | ✓ |

### 20. Atomicity and webhook scoping (2026-12-17)

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| WHK-001 | Subscription-update webhook for app A naming app B's subscription GID | Ignored — status and risk state untouched, no write | ✓ |
| WHK-002 | Subscription-update webhook whose app GID owns the subscription | Applied; exactly one write | ✓ |
| ORG-010 | `CreateOrganization` when the write fails | Error surfaces; no org, no member, no audit row | ✓ |
| ORG-011 | `CreateOrganization` on the ordinary path | Org and OWNER member both present | ✓ |
| LED-010 | Rebuild when the replace fails | Previous subscription set intact; no separate delete or upsert calls | ✓ |
| LED-011 | Rebuild on the ordinary path | Exactly one `ReplaceForApp`; whole set stored | ✓ |
| LED-012 | Replace exercised against a real database | — | Pending (no host) |

### 21. Subscription identity (2026-12-20)

The five Review Focus cases from the plan. The first four are shape guards, not database
tests — this package has no DB harness, which is why the guards exist.

| ID | Scenario | Expected Result | Status |
|----|----------|-----------------|--------|
| SID-001 | Upsert conflict target | `(app_id, myshopify_domain)`, and `shopify_gid` present in the SET list | ✓ |
| SID-002 | `id` / `created_at` in the SET list | Absent — a surviving row keeps its primary key and its ingestion date | ✓ |
| SID-003 | `ReplaceForApp` body | No unconditional `DELETE … WHERE app_id = $1`; prune is `myshopify_domain <> ALL($2::text[])` | ✓ |
| SID-004 | Guard scoping | The prune guard reads only `ReplaceForApp`'s body, so `DeleteByAppID` is not flagged | ✓ |
| SID-005 | Same transaction set, permuted order, tied dates | Identical `shopify_gid` and `base_price_cents` across 25 runs | ✓ |
| SID-006 | Store whose GID changes but domain does not | Row and `id` survive; `shopify_gid` updated | Pending (needs a DB) |
| SID-007 | Store that disappears from the transaction set | Row removed | Pending (needs a DB) |
| SID-008 | Empty incoming set | Every row for the app deleted, as before | Pending (needs a DB) |
| SID-009 | One surviving store + one new store in the same rebuild | Prune does not take the new one | Pending (needs a DB) |


## §21 Demo mode as a seeded app (Stage A, 2026-12-21)

Every row below is a Go unit test that exists and passes. Rows marked **mutation-verified**
were additionally confirmed by breaking the production code and watching that specific test
fail for its stated reason. No row here ran against a database.

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| D-001 | Every `SELECT` in `app_repository.go` reads `is_demo` and the `INSERT` writes it — a scan path that forgets the column returns `IsDemo == false` with no error, indistinguishable from a real app | `persistence.TestAppRepositoryReadsIsDemoOnEveryPath` | ✓ mutation-verified (red on all 4 selects + the insert) |
| D-002 | `GET /apps` emits `is_demo`, and lists the demo app (the switcher must show it) | `handler.TestAppHandler_ListApps_ExposesIsDemo` | ✓ |
| D-003 | The fixture, run through the production rebuild, yields all four risk states | `service.TestDemoFixture_RebuildYieldsEveryRiskState` | ✓ (5 SAFE / 1 / 1 / 1 over 8 stores) |
| D-004 | Both `ClassifyRisk` implementations agree on every seeded store, so the demo stays honest whichever one the rebuild calls | `service.TestDemoFixture_BothRiskImplementationsAgree` | ✓ — see F118 |
| D-005 | Transaction dates are offsets from `seededAt`, not literals: two builds a year apart shift by exactly that delta, and nothing is dated after seeding | `service.TestDemoFixture_TransactionDatesAreRelativeAndNotInTheFuture` | ✓ |
| D-006 | RECURRING, USAGE and REFUND are all present, each non-recurring row on a domain that also has a recurring charge, and every recurring row sets `BillingInterval` | `service.TestDemoFixture_CoversUsageAndRefundsOnRecurringStores` | ✓ |
| D-007 | Two builds at the same instant are byte-identical (no `rand`, no `uuid.New`) | `service.TestDemoFixture_IsDeterministic` | ✓ |
| D-008 | Every fixture row carries the given `app_id` and a non-empty `shopify_gid` | `service.TestDemoFixture_AllRowsBelongToTheGivenApp` | ✓ |
| D-009 | An app with no snapshots reports zeros, not `100000 * (1 + month*0.05 + …)` | `handler.TestGetMetricsByPeriod_NoSnapshotsReturnsZeros` | ✓ mutation-verified (printed MRR 215000, renewal 0.94, 86 safe while red) |
| D-010 | An account whose only app has no subscriptions reports zero, not `hash(app.Name)`-seeded figures | `handler.TestGetAggregateMetrics_ZeroSubscriptionsReportsZero` | ✓ mutation-verified (printed MRR 112261, 31 subs while red) |
| D-011 | `/metrics/latest` reports zeros, not nine hardcoded constants | `handler.TestGetLatestMetrics_NoSnapshotsReturnsZeros` | ✓ mutation-verified (printed 125000 / 45 / 0.92 while red) |
| D-012 | A nil aggregator is 503, not zeros — "we cannot tell you", not "you have no revenue" | `handler.TestGetMetricsByPeriod_NoAggregatorIsAnError` | ✓ |
| D-013 | Enabling twice leaves exactly one demo app, with the first seeding's rows gone | `service.TestDemoService_EnableIsIdempotent` | ✓ |
| D-014 | Re-enabling a year later moves every store's charge dates | `service.TestDemoService_EnableReseedsRatherThanReusing` | ✓ |
| D-015 | Enable writes a snapshot **series**, not one row — `RebuildFromTransactions` writes one, the series comes from `BackfillHistoricalSnapshots` | `service.TestDemoService_EnableWritesASnapshotSeries` | ✓ |
| D-016 | Disable removes the app, its children (via the apps cascade, emulated in the mock) and its `api_subscription_status` rows | `service.TestDemoService_DisableRemovesEverythingIncludingTheReadModel` | ✓ |
| D-017 | A real app in the same account survives enable and disable untouched | `service.TestDemoService_NeverTouchesARealApp` | ✓ |
| D-018 | A failure mid-seed leaves no demo app — Enable spans four commits and cannot be one transaction | `service.TestDemoService_FailedEnableLeavesNothingBehind` | ✓ |
| D-019 | Two accounts' demo apps have different partner GIDs, so `FindAllByPartnerAppID` cannot return both | `service.TestDemoService_DemoAppGIDIsPerAccount` | ✓ |
| D-020 | The seeded app is `is_demo`, name-prefixed `[DEMO] `, and not tracking-enabled | `service.TestDemoService_SeededAppIsMarkedAndNotTracked` | ✓ |
| D-021 | The catch-up scheduler enqueues **nothing** for a demo app (2 jobs for 1 real app, not 4) | `scheduler.TestDailyCatchupScheduler_SkipsDemoApps` | ✓ mutation-verified (4 jobs when the guard is removed) |
| D-022 | No daily-summary email is sent for a demo app | `scheduler.TestNotificationScheduler_SkipsDemoApps` | ✓ mutation-verified (sent for `[DEMO] Sample App` when the guard is removed) |
| D-023 | Aggregate metrics exclude the demo app's MRR **and** drop it from `app_count` | `handler.TestGetAggregateMetrics_ExcludesDemoApps` | ✓ mutation-verified (100999 / app_count 2 while red) |
| D-024 | A STARTER developer whose only app is the demo app can still add their first real app | `handler.TestSelectApp_DemoAppDoesNotConsumeTheAppLimit` | ✓ mutation-verified (403 "app limit reached" while red) |
| D-025 | Onboarding reports `has_apps: false` and `next_step: select_app` when the only app is the demo app | `handler.TestOnboardingStatus_DemoAppDoesNotCountAsHavingApps` | ✓ mutation-verified (`next_step: complete` while red) |
| D-026 | `POST onboarding-complete` is rejected when only a demo app is present | `handler.TestOnboardingComplete_DemoAppDoesNotSatisfyThePrecondition` | ✓ mutation-verified (200 while red) |
| D-027 | Both demo-toggle endpoints require authentication; a missing partner account is not a 500 | `handler.TestDemoHandler_RequiresAuthentication`, `TestDemoHandler_NoPartnerAccountIsNotAServerError` | ✓ |

### Added after the four-aspect PR review (2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| D-028 | A sync **enqueued** for a demo app is refused, asserted through the HTTP handler the real caller uses — the direct-route guard does not reach the queue pipeline at all | `handler.TestQueueSyncHandler_EnqueueSync_RefusesADemoApp` | ✓ mutation-verified (202 and a job created while red) |
| D-029 | Aggregate metrics mark an app whose metrics could not be fetched, rather than folding it in as zero, and `app_count` agrees with the totals | `handler.TestGetAggregateMetrics_AFetchFailureIsNotReportedAsZero` | ✓ mutation-verified |
| D-030 | Aggregate metrics 503 with no aggregator, like their two siblings | `handler.TestGetAggregateMetrics_NoAggregatorIsAnError` | ✓ |
| D-031 | The fixture's fees and earnings dates match the production calculators | `service.TestDemoFixture_FeesAndEarningsMatchTheProductionCalculators` | ✓ mutation-verified (processing fee 0 vs 142, available_date 45d vs 7d while red) |
| D-032 | The `Apps` **resolver** labels the demo app — not merely that the generated struct has the field | `graphql.TestApps_LabelsTheDemoApp` | ✓ mutation-verified (dropping `IsDemo: a.IsDemo` fails it; the previous test did not) |
| D-033 | The chat modules' hardcoded GraphQL queries select `isDemo` | `graphql.TestChatModuleQueriesSelectIsDemo` | ✓ — the field existed for a day while no query asked for it |
| D-034 | `app_repository.go`'s column lists and `Scan` argument order agree position by position | `persistence.TestAppRepositoryScanOrderMatchesTheColumnList` | ✓ mutation-verified (swapping two `bool` columns compiles, passes every other test, and is caught only here) |
| D-035 | Disabling one account's demo mode leaves another account's demo app standing | `service.TestDemoService_DemoAppGIDIsPerAccount` | ✓ |
| D-036 | A real app's snapshots survive the demo toggle — previously asserted by a dead flag | `service.TestDemoService_NeverTouchesARealApp` | ✓ mutation-verified (an unscoped snapshot write now fails it; it did not before) |

**Not covered, and known.** Migration 000050 is unexecuted. Nothing exercises the real
`ON DELETE CASCADE` — D-016 emulates it in the mock, so a missing cascade in the schema
would not be caught here. The eleven-site enumeration is reconciled by hand in the commit, not
by a test: a twelfth caller added later gets no guard. And Stage B is entirely untested
because it is unwritten — F17 and F18 still reach paying customers.

## §22 Tracking guards and migration retry-safety (ADR-056, 2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| R-004 | `SyncApp` refuses an app with tracking switched off | `service.TestSyncService_SyncAppHonoursTrackingEnabled` | ✓ mutation-verified |
| R-005 | The queue route refuses one, with **409** — not the 500 the first version of this test accepted | `handler.TestQueueSyncHandler_EnqueueSync_HonoursTrackingEnabled` | ✓ mutation-verified |
| R-006 | The nightly catch-up skips one | `scheduler.TestDailyCatchupScheduler_HonoursTrackingEnabled` | ✓ mutation-verified (enqueued it while red) |
| R-007 | Every `ADD CONSTRAINT` in the migration set is preceded by a `DROP CONSTRAINT IF EXISTS` of the **same** name | `persistence.TestMigrationsThatAddConstraintsAreRetrySafe` | ✓ mutation-verified (deleting one DROP fails it) |

**Withdrawn.** Three rows (R-001, R-002, R-003) covered a status-aware rebuild classifier that
has been reverted. Two of them injected `Transaction.SubscriptionStatus`, which the Partner API
cannot populate — `AppSubscriptionSale` has no status field — so they asserted a state
production cannot reach. They are deleted rather than skipped, because a green test for an
impossible input is worse than no test. See F130/F133 for where that coverage belongs: a test
at `enrichSubscriptionStatus`/`status_processor` with a FROZEN event and a recent charge,
which would currently be **red**.

**Not covered, and known.** Nothing ran against a database, so R-007 checks SQL text rather
than an interrupted migration — and it matches `ADD CONSTRAINT` only, so the ~50 unguarded
`CREATE INDEX` statements across the set and every `.down.sql` file are outside it (F129).
`PrepareProcessorContext` guards `IsDemo` but not `TrackingEnabled`, so a job already queued
when tracking was switched off still runs. And nothing can set `TrackingEnabled` in either
direction — there is no endpoint — so `false` is currently an unrecoverable state.


## §23 Billing interval comes from Shopify (ADR-057, 2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| B-001 | `parseTransaction` carries `ANNUAL` and `EVERY_30_DAYS` through, and leaves an absent interval absent | `external.TestParseTransaction_TakesBillingIntervalFromShopify` | ✓ mutation-verified |
| B-002 | The transactions query actually **selects** `billingInterval` — a struct tag alone is decorative, since GraphQL returns only requested fields | `external.TestTransactionQueryRequestsBillingInterval` | ✓ mutation-verified (removing the field from the query text fails it) |
| B-003 | A store with ONE annual charge is stored ANNUAL, and its MRR is the annual price over twelve | `service.TestRebuild_SingleAnnualChargeIsNotTreatedAsMonthly` | ✓ mutation-verified — printed `MRR = 49000, want 4083` while red |
| B-004 | `EVERY_30_DAYS` maps to MONTHLY | `service.TestRebuild_Every30DaysMapsToMonthly` | ✓ |

**Not covered.** B-002 checks query *text*, so it cannot tell whether Shopify actually returns
the field for a given API version — only a live call can. No test covers what happens to an
*existing* store's stored interval on the first rebuild after this change: a store previously
mis-stored as MONTHLY corrects itself, which silently moves its MRR, and nothing records the
correction.


## §24 One risk classifier (ADR-058, 2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| K-001 | `ApplyEventStatus` resolves all five reachable statuses, with timing alone calling every one of them SAFE | `entity.TestApplyEventStatus_ResolvesEveryReachableStatus` | ✓ mutation-verified — FROZEN was the one failure, stored SAFE |
| K-002 | The cancel trap still overrides a terminal event that active billing has outlived | `entity.TestApplyEventStatus_CancelTrapStillOverridesATerminalEvent` | ✓ |
| K-003 | A store frozen 170 days past due is CHURNED, not softened back to ONE_CYCLE_MISSED | `entity.TestApplyEventStatus_FrozenAndLongPastDueIsStillChurned` | ✓ |
| K-004 | Engine and entity agree for every reachable status × four timing positions — a reintroduced second copy fails here | `service.TestRiskEngine_DelegatesToTheEntityForEveryReachableStatus` | ✓ mutation-verified (restoring the engine's own frozen branch fails it) |
| K-005 | FROZEN takes the worse of status and timing at −5/45/75/200 days | `service.TestRiskEngine_FrozenDoesNotMaskWorseTiming` | ✓ mutation-verified |

| K-006 | PENDING does not mask a stale charge date — a store reinstalled after a year idle is CHURNED, not SAFE | `entity.TestApplyEventStatus_PendingDoesNotMaskAStaleChargeDate` | ✓ mutation-verified (restoring the branch fails it) |
| K-007 | A FROZEN **event** driven through the real producer reaches the persisted risk state | `processors.TestStatusProcessor_FrozenEventMakesASubscriptionAtRisk` | ✓ mutation-verified — the producer-level join, previously proved for UNINSTALLED only |

**Not covered.** No test exercises the *transition* — what happens to an existing store's
stored state the first time this classification runs — and nothing records the correction per
store, so a developer whose Revenue at Risk moves overnight has no per-store trail. An
unknown status still parses to ACTIVE and is reported healthy (the open half of F131).

Also uncovered, and now filed: the public read model is published before `status_sync` and
not republished after (F136); the nightly catch-up still reverts the correction at 03:00 UTC (F134 — an attempted fix was reverted as racy, see the ADR); `ApplyEventStatus` is skipped entirely for a shop with no
`ShopifyShopGID`, on a failed event fetch, or when no status-relevant event exists; and
`webhook_service.go`'s three independent risk policies are untouched by any of these tests
(F135). K-004 is an invariant test with no oracle — it catches a copy reintroduced *in the
engine* and nothing else; breaking the shared implementation leaves it green, because both
sides move together.


## §25 Catch-up ordering (ADR-059, 2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| C-001 | The nightly catch-up enqueues exactly one `full_sync`, carrying the lookback window | `scheduler.TestDailyCatchupScheduler_EnqueuesOneOrchestratedFullSync` | ✓ mutation-verified (reverting to a flat job fails it) |
| C-002 | **All six** `full_sync` child payloads inherit `LookbackDays`, so a catch-up does not become a full-history re-fetch | `processors.TestFullSyncProcessor_PropagatesLookbackToChildren` | ✓ mutation-verified per wave — the first version of this test timed out inside Wave 1 and silently asserted 2 of 6 |
| C-003 | `full_sync` creates a `status_sync` child, creates `transaction_sync` first, and creates exactly the six expected types | `processors.TestFullSyncProcessor_CreatesTheChildTypesTheNightlyDependsOn` | ✓ mutation-verified — deleting `status_sync` from `wave2Types` reinstates F134 and previously left the whole suite green |
| C-004 | `snapshot_sync` fetches from `SyncHistoryStart` regardless of `payload.LookbackDays` | `processors.TestSnapshotProcessor_IgnoresTheLookbackWindow` | ✓ mutation-verified (wiring the lookback in reports `from 2026-12-19, want 2010-01-01`) |
| C-005 | A later snapshot replay, carrying MORE transactions, reproduces every earlier day **exactly** — the property ADR-062 and the DR plan rest on | `service.TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` | ✓ mutation-verified (feeding each day the whole tx set instead of the cumulative prefix reports two differing days). **Does not cover wall-clock leakage** — both replays run milliseconds apart, so `snapshotDate`→`time.Now()` passes; needs a clock seam (future.md) |
| C-006 | A dunning sequence — several billing-failure deliveries for one declined card — does **not** churn a paying store; repeated deliveries converge | `service.TestBillingFailure_RepeatedDeliveriesDoNotChurnAPayingStore`, `..._IsIdempotentAfterTheFirstDelivery` | ✓ mutation-verified (restoring the ladder trips five assertions) |
| C-007 | The billing-failure handler records the failure as FROZEN rather than only reclassifying — without it the classifier answers SAFE on timing and the handler downgrades the risk it was called to raise | `service.TestBillingFailure_RecordsThePaymentFailureAsFrozen` | ✓ mutation-verified (dropping the status write reports `want FROZEN` / `want ONE_CYCLE_MISSED`) |
| C-008 | A store genuinely 200 days past due is still CHURNED by a billing-failure webhook — the fix is not toothless | `service.TestBillingFailure_StillChurnsAStoreThatIsGenuinelyGone` | ✓ |
| C-009 | No document claims webhook HMAC verification while `ValidateHMAC` has zero call sites; wiring the check stands the guard down | `service.TestHMACClaimsMatchTheCode` | ✓ mutation-verified four ways, including wiring a call site while the false claim is present |
| C-010 | A webhook token is stored only as a hash, is unguessable, and re-minting revokes the previous one | `entity.TestMintWebhookToken_*` | ✓ mutation-verified (a zeroed buffer reports `token collision after 2 mints`; storing the plaintext reports `hash == plaintext`) |
| C-011 | `HashWebhookToken("")` returns `""`, not the SHA-256 of the empty string — a request with no token must not resolve to an app | `entity.TestHashWebhookToken_MatchesWhatMintStored` | ✓ mutation-verified |
| C-012 | `WEBHOOK_VERIFY_MODE` defaults to **off** and any unrecognised value fails closed; case and whitespace are tolerated | `config.TestWebhookVerifyMode_*` | ✓ mutation-verified (defaulting to on, and accepting any value, both trip it) |
| C-013 | An unresolvable webhook token is refused **and the handler does not run** — not merely a 401 | `middleware.TestWebhookIdentity_UnknownTokenNeverReachesTheHandler` | ✓ mutation-verified (returning 401 *and* calling the handler trips it) |
| C-014 | The middleware looks up the **hash**, never the plaintext | `middleware.TestWebhookIdentity_LooksUpByHashNotPlaintext` | ✓ mutation-verified |
| C-015 | The webhook token never reaches the logs, and redaction leaves the route identifiable | `middleware.TestWebhookTokenIsNotLogged`, `..._RedactionKeepsThePathUseful`, `..._LeavesOrdinaryPathsAlone` | ✓ mutation-verified (removing redaction prints the token) |
| C-016 | Minting a webhook token for an app the caller does not own is refused with **404** (not 403) and nothing is written | `handler.TestMintWebhookToken_RefusesAnAppTheCallerDoesNotOwn` | ✓ mutation-verified (breaking the ownership comparison in `resolveAppFromRequest` trips it) |
| C-017 | Revoking another tenant's token is refused and the token survives | `handler.TestRevokeWebhookToken_RefusesAnAppTheCallerDoesNotOwn` | ✓ mutation-verified (same mutation) |
| C-018 | Mint returns the plaintext once, stores only the hash, and the response never carries the hash | `handler.TestMintWebhookToken_ReturnsThePlaintextOnceAndStoresTheHash`, `..._DoesNotLeakTheHash` | ✓ mutation-verified (persisting the plaintext trips it) |
| C-019 | Revoking clears the hash, so a leaked URL stops working | `handler.TestRevokeWebhookToken_ClearsTheHash` | ✓ |
| C-020 | `feeGuardOk` is **null** when the server reported no verdict — the profit table renders `—`, not a green OK for an audit that never ran | `no_invented_numbers_test.dart`, `models/expense_fee_guard_test.dart` | ✓ mutation-verified (restoring `?? true` trips it) |
| C-021 | A chart point with no date is **dropped**, not dated today — an undated datum would land at the right-hand edge where a reader looks for "now" | `no_invented_numbers_test.dart` | ✓ mutation-verified |
| C-022 | The fee calculator does not invent a payment-processing rate | `no_invented_numbers_test.dart` | ✓ mutation-verified (reinstating 2.9% trips it) |
| C-023 | The MRR movement breakdown is empty rather than derived from a net delta — a deletion, so the test pins the absence | `no_invented_numbers_test.dart` | ✓ (no mutation: no behaviour remains to break) |
| C-024 | The uninstall handler acts on the **verified** app and soft-deletes only that app's subscription for the shop — not every app sharing a `partner_app_id` across accounts | `service.TestAppUninstalled_ActsOnTheVerifiedApp`, `..._TouchesOnlyTheNamedApp` | ✓ mutation-verified (falling back to all the account's apps reports `another app's subscription for the same shop`) |
| C-025 | An unverified delivery resolves to no app, writes nothing, and **says so** | `service.TestAppsForVerifiedEvent_RefusesAndSaysSoWithoutAVerifiedApp`, `..._WritesNothingWithoutAppIdentity` | ✓ mutation-verified |
| C-026 | `WebhookEvent` carries no bare `AppID` — only `VerifiedAppID`, read by reflection over the real struct | `service.TestWebhookEvent_HasNoBareAppIDField` | ✓ (the previous version marshalled a hand-built literal and could only find what it listed) |
| C-027 | An undated row sorts **last** in both directions — "oldest first" does not mean "unknown is oldest" | `nullable_dates_test.dart` | ✓ mutation-verified (sinking-first, and letting placement follow the sort direction, both trip it) |
| C-028 | An undated record is **excluded** from a date range, so "last 7 days" counts are not inflated by unknowns | `nullable_dates_test.dart` | ✓ mutation-verified |
| C-029 | An invitation with no readable expiry counts as **expired** — it is a credential, so it fails closed | `nullable_dates_test.dart` | ✓ mutation-verified |
| C-030 | No new `?? DateTime.now()` parse fallback enters `lib/`; the one legitimate use is allowed by name | `no_now_fallback_test.dart` | ✓ mutation-verified both ways (a new fallback is caught; so is narrowing the walk until it scans nothing) |
| C-031 | `ResetAppData` passes the authenticated actor to the repository, and refuses when it cannot identify one | `handler.TestResetAppData_PassesTheActorToTheRepository`, `..._RefusesWithoutAnIdentifiedActor` | ✓ mutation-verified. **Not covered:** the row's contents and its atomicity with the deletes — no DB harness exists; stated in the code rather than listed here |
| C-032 | The platform audit read is mounted **only** inside the group applying both `AuthMW` and `AdminMW` | `handler.TestAuditRouteIsInsideTheAdminGate` | ✓ mutation-verified **three ways** — removing the route, removing `r.Use(cfg.AdminMW)`, removing `r.Use(cfg.AuthMW)`. *The first version of this row claimed mutation-verified on the route mutation alone; the gate mutations — the ones that matter — passed straight through it, because the assertion matched middleware names that already appear in the group's `if` condition.* |
| C-033 | A failed audit read answers 503, never an empty list; the limit is capped; the offset is honoured | `handler.TestAuditHandler_*` | ✓ mutation-verified |
| C-034 | No audit write in `org_service.go` discards its error, and a failed write is reported with the action named | `service.TestOrgServiceDoesNotDiscardAuditErrors`, `TestRecordAudit_ReportsAFailedWrite` | ✓ mutation-verified. The guard **discovers** the sites rather than listing line numbers (F73's lesson) |
| C-035 | A credential embedded in an error message is redacted before it reaches `audit_log`, and the diagnostic survives. **`LogSyncFailed` has no production caller** — like every `AuditService` helper — so this hardens a path nothing currently executes | `service.TestRedactErrorForAudit_*`, `TestLogSyncFailed_RedactsBeforeStoring` | ✓ mutation-verified. The **call-site** test exists because the unit tests stayed green when `LogSyncFailed` was reverted to raw |
| C-036 | The Webhooks page's list endpoint (`GET /apps/{appID}/webhook-deliveries`) returns only the requesting org's own app's deliveries and 404s another org's app | `handler.TestListDeliveries_ReturnsOnlyOwnAppDeliveries`, `..._CrossOrgAppReturns404` | ✓ mutation-verified (removing `resolveAppFromRequest`'s ownership comparison trips both) |
| C-037 | A delivery recorded with no verified app (`AppID` nil) is never returned through the app-scoped list endpoint, even alongside a real app's rows in the same store | `handler.TestListDeliveries_NilAppDeliveryNeverReturned` | ✓ |
| C-038 | The list endpoint's `totalInRange`/`failedInRange`/`successRate` are computed over the full filtered set, not the returned page | `handler.TestListDeliveries_SuccessRateComputedOverFilteredRangeNotPage` | ✓ (a 4-row set paged to 1 row still reports 75%, not 100%/0%) |
| C-039 | `?status=` and `?source=` narrow the result; an unrecognized value 400s rather than silently matching everything or nothing | `handler.TestListDeliveries_StatusFilter`, `..._SourceFilter`, `..._InvalidStatusReturns400` | ✓ |
| C-040 | Razorpay deliveries are recorded with `provider = "razorpay"` end to end through `BillingHandler.HandleWebhook`, proving the value is not the hardcoded `"shopify"` part 1 shipped in the shared recording path | `handler.TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery` | ✓ mutation-verified (re-hardcoding `recordWebhookDelivery`'s provider to `"shopify"` trips it and no other test) |
| C-041 | A request whose body cannot even be read is recorded with the explicit `unknownWebhookTopic` marker (never a handler's own topic constant or an invented event name), on both the Shopify and Razorpay paths | `handler.TestHandleWebhook_BodyReadFailure_RecordsUnknownTopic`, `..._HandleAppInstalled_BodyReadFailure_RecordsUnknownTopic`, `..._BillingHandler_HandleWebhook_BodyReadFailure_RecordsUnknownTopic` | ✓ |
| C-005 | A recovered job keeps its lookback window | `queue.TestRecoveryService_PreservesTheLookbackWindow` | ✓ mutation-verified |

**Not covered.** No test runs a real worker pool, so ordering *under concurrency* is still
unasserted — C-003 pins that `transaction_sync` is created first and `full_sync_processor`'s
waves do the rest, but nothing proves a `status_sync` correction survives a concurrent
`transaction_sync`. Also untested: the duplicate-skip path (`EnqueueCatchupSync` returns
`(nil, nil)` and both scheduler stubs always return a non-nil job, so the `job != nil` branch
is dead in every test), a `pending` job suppressing an app indefinitely, and the throughput
change — `FullSyncWorkers` defaults to 1 and the nightly is now strictly serialised across
apps. F139–F141.

**Correction.** C-002's row previously claimed "every child" while its own evidence line said
"red on `transaction_sync` and `review_sync`" — two of six. The test timed out inside Wave 1
on every run (`childPollInterval` 5s against a 2s context), so Wave 2 and Wave 3 propagation
were unasserted and could be deleted with the suite green. The poll interval is now injectable
and the test asserts all six.


## §26 Full-sync wait deadline (ADR-060, 2026-12-21)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| W-001 | A child that never reaches a terminal state causes the parent to fail within the deadline, rather than holding its worker until the process restarts — and the error identifies the wait as a timeout | `processors.TestFullSyncProcessor_WaitForChildrenGivesUp` | ✓ mutation-verified (pushing the deadline out fails it with "there is no deadline", after the full 10s context) |

The test uses a **generous** context (10s) against a short injected deadline (150ms), and
fails explicitly if the parent only stopped because the context expired. Without that the test
would pass with no deadline at all — the context would have ended the wait and the assertion
could not tell which mechanism did it.

**Not covered.** The never-terminal child is simulated by simply never completing the
children; nothing exercises the real path that produces one (`MarkStarted` failing without
`MarkFailed` or a re-enqueue), and nothing covers the uncapped `reEnqueueWithBackoff`. There
is also no test that the timeout's error reaches anywhere a human would see it — there is no
alerting on any of this.

## §27 Money carries its currency, and the display preference (ADR-067, 2026-12-25)

| ID | Scenario | Test | ✓ |
|---|---|---|---|
| CUR-001 | A transaction carrying no amount is stored with NO currency, not `"USD"` — `"USD"` was both the unset sentinel and a real value, so the two were indistinguishable | `external.TestParseAmounts_NoAmountsYieldsNoCurrency` | ✓ mutation-verified (restoring the seed fails it) |
| CUR-002 | A gross that genuinely IS USD is not overwritten by a non-USD net | `external.TestParseAmounts_GenuineUSDGrossIsNotOverwritten` | ✓ this failed before the fix: gross USD + net EUR yielded EUR |
| CUR-003 | A report over data with no currency reports `""`, never a defaulted `"USD"` | `handler.TestReportCurrency_UnknownIsEmptyNotUSD` | ✓ |
| CUR-004 | No handler contains a `"USD"` literal; allow-listed files carry a reason | `handler.TestNoHandlerFabricatesACurrency` | ✓ AST-based; mutation-verified with a new fabricating handler, and with an exemption whose reason is blank |
| CUR-005 | The detector separates "three currencies" from "one currency plus 400 unknowns" | `service.TestCurrencyBreakdown` | ✓ mutation-verified (dropping empties silently — its own first bug — fails it) |
| CUR-006 | The snapshot is labelled from the subscriptions it was computed from, transactions second, `""` when neither says | `service.TestComputeAllMetrics_*` | ✓ 5 cases; the precedence case was added after a mutation PASSED, because no test passed both lists |
| CUR-007 | An unknown currency renders with NO symbol, never a defaulted `$` | `money_test.dart` | ✓ mutation-verified (a `$` fallback fails it) |
| CUR-008 | `simpleCurrency`, not `currency`: `€29.00`, not `EUR29.00` | `money_test.dart` | ✓ verified live against intl |
| FX-001 | Each rate row is keyed off the RESPONSE's date, never the requested one | `external.TestFetchRange_ResponseDateWinsOverRequestedDate` | ✓ the fixture's response date differs from BOTH range endpoints, so it cannot pass by coincidence |
| FX-002 | `LatestOnOrBefore` orders by `rate_date DESC, observed_at DESC` with `LIMIT 1` | `persistence.TestLatestOnOrBeforeOrdersByDateThenObservedAtDesc` | ✓ SQL-text guard; this repo has shipped three bugs from half-ordered single-row finders |
| FX-003 | A rate older than 10 days is an ERROR, not a silent fallback | `currency.TestConvert_RefusesWhenTheRateIsTooStale` | ✓ Frankfurter answers an absent date with the nearest earlier one, silently |
| FX-004 | A 4-day TARGET holiday gap still converts | `currency.TestConvert_AcceptsAHolidayGap` | ✓ |
| FX-005 | Same-currency conversion never touches the rate table | `currency.TestConvert_SameCurrencyDoesNotTouchTheRateTable` | ✓ a missing USD/USD row must not fail a request needing no rate |
| FX-006 | Run-rates convert at the period end, flows at each row's own date | `currency.TestConvertAtPeriodEnd_LooksUpThePeriodEndNotTheRowDate` + the handler policy tests | ✓ invisible in the output — only an assertion on WHICH method was called can prove it |
| FX-007 | The sync fetches from watermark **+1 day**, self-heals a multi-day outage, and is silent when current | `scheduler.TestFXRateScheduler_*` | ✓ 9 cases; includes the base/quote-order test carried from a finding the client's own fixtures could not detect |
| FX-008 | The default floor predates Shopify's founding and postdates the euro | `scheduler.TestFXRateScheduler_DefaultFloorPredatesShopify` | ✓ mutation-verified both directions; the pre-existing floor test injects its own value, which is how 2024 went unnoticed |
| CONV-001 | No `display_currency` → the response key set is **byte-identical** to today's | `handler.Test*_NoDisplayCurrencyIsUnchanged` | ✓ compares the sorted key set; an earlier version checked two named fields and passed with an injected key |
| CONV-002 | A mixed or unknown-currency set 503s **before converting any row** | `handler.Test*_MixedCurrency*Is503WhenConverting` | ✓ asserts the converter was never called; probed by inserting a conversion before the guard while leaving the 503 |
| CONV-003 | The native path for the same mixed data still renders 200 | `handler.Test*_MixedCurrencySubscriptionsNativeStill200` | ✓ the refusal must not leak into unconverted requests |
| CONV-004 | Conversion never enters the ledger replay | `service.TestLedgerReplayNeverImportsCurrencyPackage` | ⚠ see below |
| UI-001 | Native preference sends NO `display_currency` parameter at all | `metrics_service_currency_test.dart` and siblings | ✓ |
| UI-002 | A 503 shows the unavailable state and no money figures anywhere in the tree | `currency_conversion_screen_gate_test.dart` | ✓ walks the rendered tree; deleting the gate and the rate-date line previously left all tests passing |
| UI-003 | A converted figure displays its rate date; a native one does not | `currency_conversion_screen_gate_test.dart`, `forecast_is_marked_native_test.dart` | ✓ |

**CONV-004 does not prove what its name suggests.** The re-derivability test cannot detect
conversion inside the replay — both replays read the same `fx_rates` table milliseconds apart,
so they agree with each other while both being wrong. CONV-004 therefore asserts the *absence
of the dependency edge*, which is observable. It was defeated twice before it held (a name
list, then an import check over two named files), and a two-package hop still evades it. The
converter living in its own package makes the check possible; **it is not a compiler
guarantee** — Go's `internal/` rule does not restrain siblings.

**Not covered.**
- **F27 on the native path.** A mixed-currency set still sums across currencies and is labelled
  with one of them when no conversion is requested. The converted path refuses; the native path
  does not. That asymmetry is new and deliberate, and no test pins it as *intended* rather than
  merely current.
- **No database-backed tests anywhere.** `fx_rates`' SQL, the `ON CONFLICT` semantics and the
  append-only invariant are verified by SQL-text guards and by reading, never by execution.
- **No test ties the rate floor to real transaction history**, so a partner whose earliest
  charge predates the floor still 503s a whole earnings report and nothing catches it.
- **18 of ~21 report endpoints ignore `display_currency`** and nothing asserts that they do so
  consistently, or that the client never sends it to them beyond the three it targets.

## §28 Mutual-exclusion derivation and stale-doc corrections (2026-12-25)

No new test scenarios — this was a documentation task (six stale claims corrected, two
derivations updated, one new derivation written) plus comment-only changes to
`full_sync_processor.go` and `recovery_lease_test.go`. `go build ./...`, `go vet ./...` and
`go test ./...` (full suite) pass unchanged.

The fresh-reader review of `docs/derivations/mutual-exclusion.md` surfaced three real,
currently **untested** defects in the lock/heartbeat/steal/sweep machinery it documents.
These are findings, not test scenarios yet — recorded here so the gap is visible rather than
only living in `future.md`:

- **No test exercises `POST /api/v1/sync/{appID}` racing itself**, or racing a queued
  `transaction_sync` for the same app. `SyncService` has no lock manager at all
  (`grep -c 'lockManager\|LockManager\|AcquireLock' sync_service.go` → `0`), so two concurrent
  calls would both run `RebuildFromTransactions` to completion. A test that fires two
  goroutines at `SyncHandler.SyncApp` for one app and asserts they do not interleave writes
  would fail today.
- ~~No test exercises the steal path's behavior when `HasHeartbeat` errors.~~ **Fixed and
  tested 2026-12-25 (phase-1 whole-branch fix wave).** The error used to be discarded
  (`hasHB, _ :=`), so a Redis failure read as "dead" and the steal proceeded against a live
  holder. The call (now `worker.go:272`) checks its error, logs, and assumes-alive on failure
  — the same policy `releaseIfDead` (`recovery.go:492-521`) already used. Pinned by
  `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal`
  (`internal/infrastructure/queue/worker_steal_heartbeat_error_test.go`), mutation-checked.
  (Corrected in review round 2, before the fix: an earlier version of this line cited
  `recovery.go:319-322`, `recoverStuckJobsImpl`'s own pre-check rather than `releaseIfDead`
  itself.)
- **No test exercises the steal choosing the wrong job's heartbeat** when two `sync_jobs` rows
  exist for one `(appID, syncType)`. `FindActiveByAppIDAndType` (`worker.go:263`) returns the
  newest active row; nothing confirms it is the row the lock holder is actually running. **Still
  open at 2026-12-25** — the sweep side of this same grain mismatch was fixed by
  `ReleaseLockIfJobDead`'s ownership check, but the steal path (`worker.go:261-264`) was not;
  see `future.md`'s "steal path has the same grain mismatch" entry. No test exists for this
  scenario.

None of these are proposed test IDs yet — they need a plan, not a slot in this table — but
leaving them undocumented here would repeat the exact gap the review found in the derivation
itself: a guard that covers the common path and omits the other writers.

## §29 `sent_notifications` dedupe for daily summaries (multi-instance phase 2, task 5) — 2026-12-26

New scenarios, all green:

- **Duplicate send for the identical key is deduped.**
  `TestNotificationService_SendDailySummary_DedupesSameKey` — two `SendDailySummary` calls for
  one `(user, app, date, hour, kind)` deliver exactly once (asserted on
  `pushProvider.sentNotifications`, the real delivery, never on the fake claimer's own call
  counters).
- **Different hour is a legitimate second send (negative control).**
  `TestNotificationService_SendDailySummary_DifferentHourSendsAgain` — same user/app/date,
  hours 9 and 10, must deliver twice.
- **`force=true` bypasses the claim.**
  `TestNotificationService_SendDailySummary_ForceBypassesClaim` — an ordinary send followed by
  a forced send for the identical key delivers twice.
- **A totally failed send releases its claim; a partially successful one does not.**
  `TestNotificationService_SendDailySummary_ReleasesClaimOnTotalFailure` — a send where no
  Slack is configured and every push fails errors out, then a retry with a working push
  provider for the identical key proves the claim was released (real second delivery, not a
  claimed=false no-op). `TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure` —
  one of two tokens fails (`mockPushNotificationProvider.errForToken`), one succeeds; a retry
  for the identical key must NOT deliver a second time, because releasing on a partial
  failure would duplicate the channel that already succeeded.
- **SQL shape, no DB harness** (mirrors `processed_webhook_repository_test.go`'s pattern):
  `TestClaimSendUsesOnConflictDoNothing`, `TestReleaseSendDeletesByFullKey`,
  `TestDeleteOlderThanDeletesFromSentNotificationsBySentAt`.
- **Admin `?force=true` endpoint.** `TestAdminTriggers_DailySummaryForceParam` (omitted →
  false, explicit false, explicit true — all three checked against both the published
  trigger params AND the audit record's `details`, since the audit row is what must
  distinguish a forced re-send from a routine one); `TestAdminTriggers_RejectsBadForceParam`
  (unparseable value → 400 before publish).
- **Redis round-trip and scheduler plumbing.** `TestAdminTriggerConsumer_PassesForceThrough` /
  `TestAdminTriggerConsumer_ForceDefaultsFalse` (`cmd/server`);
  `TestNotificationScheduler_RunForHour_PassesHourAndForceThrough` /
  `TestNotificationScheduler_CheckAndSend_NeverForces` (the ticker-driven pass must never
  force, only the admin trigger path may).
- **Retention.** `TestEveryTableIsEitherPrunedOrExemptWithAReason` (phase 1 Task 11's
  discover-every-table guard) covers `sent_notifications` via its registered
  `NamedAuditPruner` — no new test needed, the existing guard is what Task 5's brief required
  satisfying.

### Panic containment + lastCheckedHour retry (2026-12-26, two findings on d846b73)

- **A panic mid-send releases its claim and does not stop the batch.**
  `TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim` — a push provider
  that panics for one device token: `SendDailySummary` returns a non-nil error, zero
  deliveries happened, and a retry for the identical key with a working provider delivers
  (proves the claim was released, not stranded).
  `TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim` —
  end-to-end with the real `*service.NotificationService` wired into the scheduler: userA's
  push panics, userB (the next user in the batch) must still be delivered to, and a direct
  retry for userA afterwards must deliver. Asserts on real recorded deliveries
  (`panicPushProvider.sent`), never on the local fake claimer's own call counts.
- **An aborted batch (lost lease, query error, panic) is retried on the next tick, not
  skipped.** `TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick` — a lease lost
  between two users on tick 1 must result in the second user being sent on tick 2 of the same
  hour, proving `lastCheckedHour` was not advanced before the loop finished.
- **Negative controls (must stay green through all of the above):**
  `TestNotificationService_SendDailySummary_DedupesSameKey`,
  `TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure` — the recover must not
  turn a partial success into a release, and must not affect ordinary dedupe behaviour.


### Task 8: Metrics (2026-12-26)

- **Rate-limit wait counter.** `TestTokenBucketWait_RecordsBlockedTimeOnlyWhenBlocked` —
  fast path (token available) records 0; a forced block (burst exhausted, slow refill) records
  a plausible, non-zero value. `TestShopifyPartnerClient_RateLimitWaitLabeledByOrg` — blocking
  org-a's limiter must not move org-b's `partner_org_id` series.
- **Full-sync duration histogram.** `TestFullSyncProcessor_ObservesDurationPerApp` — exactly 0
  samples before `Process` runs, exactly 1 after, under the real `app_id` from the payload
  (discovered, not assumed); `status=failure` must stay at 0 for a clean run.
  `TestFullSyncProcessor_ObservesDurationOnPartialFailure` — a partial-failure run lands on
  `status=failure`, never `status=success`.
- **Queue depth collector.** `TestQueueDepthCollector_ReportsLiveLengthPerQueue` — depth
  tracks redis live across two `Collect()` calls, not a value captured at construction.
  `TestQueueDepthCollector_ReportsZeroForEmptyQueue` — an empty, reachable queue reports 0,
  it is not omitted (omission would look like "no data", a different and worse signal on a
  dashboard). `TestRegistry_RegisterQueueDepthWithNilReaderIsNoop` — a nil reader (no redis)
  must not panic and must leave `Registry.QueueDepth` nil.
- **`/metrics` route protection.** `TestMetricsRouteRequiresInternalKey` (3 subtests:
  unauthenticated → 401, wrong key → 401, correct key → 200 with body) — built on the real
  `router.New` + real `middleware.InternalKeyMiddleware`, exercised through `httptest`, not the
  handler called directly, since the question under test is whether the middleware sits in the
  actual request path. `TestMetricsNotMountedWithoutInternalMW` — no `InternalMW` configured ⇒
  no route at all (fail-safe direction). `TestMetricsNotServedByHealthOnlyRouter` — the
  `worker`/`scheduler` mux (`router.NewHealthOnly`) has no `/metrics` route; this is the
  regression test for "metrics mounted on a non-api role".
- **Mutations run and reverted** (see `IMPLEMENTATION_LOG.md` for verbatim failure messages):
  (a) stop incrementing the limiter counter; (b) drop the auth middleware from `/metrics`;
  (c) register `/metrics` directly on the health-only (non-api-role) router.


### Task 9: Phase-2 documentation (2026-12-26)

Documentation-only task — no Go code changed, so no new test scenarios. Verification was
instead: `plantuml -tsvg` rendering both edited `.puml` files (not just `-checkonly`) to
confirm they still parse after the edits; `scripts/verify-citations.sh` resolving every
`file:line` citation in the new derivation to real code (0 MISSING, 0 SUSPECT on the final
run); and `go build ./... && go vet ./... && go test ./... -count=1` staying green at the
same count as BASE `67e9d08`, confirming the task touched no source the existing suite
exercises.

### Task 8 (fix1): `/metrics` reachable from `worker`/`scheduler` (2026-12-26)

Fixes the defect Task 9 recorded (`future.md`, ADR-078 "Consequence" section):
`FullSyncDuration` and `RateLimitWaitSeconds` are produced inside the `worker` process,
but only the `api` role previously had a `/metrics` route at all.

- **`router.NewHealthOnly` now serves `/metrics`, gated like `router.New`'s.**
  `TestHealthOnlyMetricsRequiresInternalKey` — unauthenticated `GET /metrics` against the
  REAL `NewHealthOnly` + REAL `InternalKeyMiddleware` via `httptest` (not the handler
  called directly) → 401. `TestHealthOnlyMetricsReachableWithCorrectKey` — correct
  `X-Internal-Key` → 200, non-empty body (proves test 1 isn't trivially green because the
  route is simply absent). `TestHealthOnlyHealthStaysUnauthenticated` — `/health` on the
  SAME mux, with `/metrics` wired behind the key, stays unauthenticated — this is the
  compose healthcheck probe (`wget http://localhost:8080/health`, every service
  `restart: unless-stopped`); breaking it restarts every worker/scheduler forever.
- **`TestMetricsNotServedByHealthOnlyRouter` updated, not deleted.** Its old assertion
  ("NewHealthOnly never serves `/metrics`, full stop") is now the wrong claim — the whole
  point of this fix is that it does, when wired. Updated to assert the fail-safe direction
  instead: with `prometheusHandler, internalMW` both `nil` (what a caller passes when,
  e.g., `INTERNAL_KEY` is unset), the route is absent — mirroring
  `TestMetricsNotMountedWithoutInternalMW`'s assertion about `router.New`, on the other
  mux. Not a weakened guard: it is the SAME "both non-nil or absent" property, restated
  for the new parameters instead of the removed ones.
- **`TestMetricsReachableFromTheRoleThatProducesEachInstrument`
  (`cmd/server/metrics_reachability_test.go`) — the regression guard for the actual
  defect.** For each of the three instruments and each role `allRoles()` returns whose
  process produces it (a `produces func(Role) bool` predicate per instrument, cited
  against the real producing call site — e.g. `FullSyncProcessor.Process` only runs under
  a started `WorkerPool`, gated on `Role.RunsWorkers()`), builds the mux that role
  actually gets via `buildRouterForRole` (mirrors `main.go`'s own
  `role.ServesOnlyHealth()` branch) and asserts `GET /metrics` with the correct key
  returns 200 with the instrument's metric name present in the body. 8 `(instrument,
  role)` pairs are discovered and checked; `t.Fatalf`s on an empty set rather than passing
  vacuously. This predicate mapping is NOT purely structural/AST-discoverable the way
  `roles_test.go`'s bool-predicate discovery is — "which role's goroutines call
  `Observe()`" is a dataflow fact through queue-processor construction and
  `WorkerPool.Start()`, not a method shape a parser can recover — so the roles are
  discovered (`allRoles()`) and the router-selection logic is discovered (mirrors
  `main.go`'s real branch), but the instrument→role mapping itself is asserted as a cited
  static fact, not derived.
- **Mutations run and reverted** (verbatim failure messages, `diff`-confirmed reverts, in
  `IMPLEMENTATION_LOG.md`): (1) drop the internal-key middleware from the health-only
  `/metrics` mount → `TestHealthOnlyMetricsRequiresInternalKey` fails; (2) remove the
  `/metrics` route from `NewHealthOnly` entirely (the pre-fix shape) →
  `TestHealthOnlyMetricsReachableWithCorrectKey` fails AND
  `TestMetricsReachableFromTheRoleThatProducesEachInstrument` fails on every
  `worker`/`scheduler` subtest — confirming this static mapping is exactly what BASE
  (`c78c9ac`) would have failed, since BASE's `NewHealthOnly` had no metrics parameters at
  all; (3) apply the internal-key middleware to `/health` too →
  `TestHealthOnlyHealthStaysUnauthenticated` fails (and three unrelated pre-existing
  `nil, nil` tests panic on a nil-middleware call, an even louder failure).
- Negative controls `TestMetricsRouteRequiresInternalKey` and
  `TestMetricsNotMountedWithoutInternalMW` (both about `router.New`, untouched by this
  fix) stayed green throughout every mutation above.
- Full suite: `go build ./... && go vet ./... && go test ./... -count=1` green, 1683
  passing subtests (BASE `c78c9ac`: 1671; +12 new).

### Task 8 (fix2): close the exhaustiveness gap in the metrics-reachability guard (2026-12-26)

`TestMetricsReachableFromTheRoleThatProducesEachInstrument` (fix1, above) works, but its
instrument list was a hand-written 3-entry `cases` table matching `metrics.Registry`'s 3
exported instrument fields only by coincidence — nothing forced the table to track the
struct. A fourth instrument added later with no `cases` entry would compile, run, and
pass silently, the guard quietly covering only the original three forever. This is the
repo's single most repeated defect class (a guard that enumerates its subjects instead of
discovering them).

- **`discoverInstrumentFieldNames(t)`** (`cmd/server/metrics_reachability_test.go`) uses
  `reflect` to enumerate `metrics.Registry`'s exported fields and keep the ones whose type
  implements `prometheus.Collector` — the property that actually distinguishes an
  instrument field (`RateLimitWaitSeconds *prometheus.CounterVec`, `FullSyncDuration
  *prometheus.HistogramVec`, `QueueDepth *QueueDepthCollector`, all three `Collector`s)
  from a non-instrument field (`reg *prometheus.Registry`, excluded automatically by being
  unexported — `PkgPath != ""` — not by a name list). Today all 3 exported fields qualify.
  `t.Fatalf`s if it discovers zero fields, so the guard cannot pass vacuously on an empty
  subject set.
- The main test now cross-checks: every name `discoverInstrumentFieldNames` returns must
  appear as a `cases[i].label`; a discovered field missing from the table is `t.Errorf`'d
  **by name**, saying a new instrument needs a producing-role entry. The hand-written
  `produces` mapping itself is NOT derived — "which role's process calls the thing that
  observes this instrument" is a dataflow fact (queue-processor registration,
  `WorkerPool.Start`), not something reflection or AST can recover — so the mapping stays
  hand-written, cited against the real call sites, exactly as fix1 left it. This change is
  about completeness of the subject list, not about deriving the mapping.
- **Mutation 1 (the one that matters):** added a fourth exported instrument field,
  `TestMutationCounter prometheus.Counter`, to `metrics.Registry` (registered like its
  neighbours via `reg.MustRegister`), with no `cases` entry. Failed:
  `metrics.Registry has an exported instrument field "TestMutationCounter" with no entry
  in this test's \`cases\` (produces) table — a new instrument was added with no
  producing-role mapping, so its reachability from the role that produces it is never
  checked. Add a \`cases\` entry for "TestMutationCounter" naming the role whose process
  produces it.` Added a `cases` entry (`produces: func(r Role) bool { return
  r.RunsWorkers() }`) → passed, with 2 new discovered subtests
  (`TestMutationCounter/worker`, `TestMutationCounter/all`). Both the field and the table
  entry were reverted afterward; `git diff` on `metrics.go` confirmed byte-identical to
  BASE.
- **Mutation 2:** removed the `QueueDepth` entry from the `cases` table. Failed:
  `metrics.Registry has an exported instrument field "QueueDepth" with no entry in this
  test's \`cases\` (produces) table — ...`. Reverted; byte-identical.
- **Negative controls stayed green throughout both mutations:**
  `RateLimitWaitSeconds/worker`, `FullSyncDuration/worker`, `QueueDepth/worker`,
  `QueueDepth/scheduler`, `TestHealthOnlyMetricsRequiresInternalKey`,
  `TestHealthOnlyHealthStaysUnauthenticated`.
- `git status --porcelain` clean before committing — only
  `cmd/server/metrics_reachability_test.go` changed; no production code.
- Full suite: `go build ./... && go vet ./... && go test ./... -count=1` green, 1683
  passing subtests (unchanged from fix1 — the completeness check runs inline inside the
  existing test function and adds no new `t.Run` subtests).

### Task 10: Redis Partner API rate limiter, fleet-wide per org (2026-12-26)

See ADR-079 (`DECISIONS.md`) for the eight decisions and
`internal/infrastructure/external/partner_rate_limiter.go` /
`partner_rate_limiter_test.go`.

- **Shared budget across instances.** `TestRedisRateLimiter_SharesBudgetAcrossInstances`:
  two `RedisRateLimiter` values built from two separate `*redis.Client` connections to one
  `miniredis` server (two "instances" sharing one Redis, same convention this repo's queue
  tests already use). Instance A exhausts a burst of 2 for one org; instance B must then
  find the budget exhausted, proven by a short `context.WithTimeout` actually expiring
  (`context.DeadlineExceeded`) rather than returning a free token immediately.
- **Fail closed on a Redis error.** `TestRedisRateLimiter_FailsClosedOnRedisError`: kills the
  backing `miniredis`, asserts `Wait` returns a non-nil error rather than letting the
  request through unlimited.
- **Fleet-wide 429 penalty.** `TestRedisRateLimiter_PenaltyBlocksFleet`: instance A calls
  `Penalize`; instance B, which never called it, must still be blocked for roughly the
  penalty duration on the SAME org, and must NOT be blocked on a different org.
  `TestRedisRateLimiter_PenalizeZeroIsNoop` covers the zero/negative-duration no-op case.
- **Metric continuity.** `TestRedisRateLimiter_WaitMetricContinuityWithExistingSeries`:
  the Redis-backed limiter must report blocked time to the SAME
  `partner_api_rate_limit_wait_seconds_total` CounterVec (labeled `partner_org_id`, with the
  same `"unknown"` fallback for an empty org) that the in-process `tokenBucket` already used
  (task 8) — proves the series stays continuous rather than resetting under a new name.
- **Empty org id (decision 6) and 429→Penalize wiring (decision 5) at the
  `executeWithRetry` call site**, not just inside `RedisRateLimiter` itself:
  `TestExecuteWithRetry_PassesOrgIDThroughToLimiter` (asserts `Wait` is called with `""`
  for the no-context-org path — `AppHandler`'s — and with the real org ID when
  `WithOrganizationID` is set) and `TestExecuteWithRetry_429PenalizesTheInstalledLimiter`
  (asserts exactly one `Penalize` call, for the right org, after one 429), both using a
  `fakeRateLimiter` that records every call's `orgID`.
- **Mutations run and reverted:**
  1. `RedisRateLimiter.Wait` made to fail open on a Redis error (`return nil` instead of the
     wrapped error) → `TestRedisRateLimiter_FailsClosedOnRedisError` failed:
     `GUARD FAILED TO DISCOVER ITS SUBJECT: Wait returned nil after the backing Redis was
     closed — a Redis failure must fail closed (return an error), not let the request
     through unlimited`.
  2. The Lua bucket keyed by a random per-`RedisRateLimiter`-instance id in addition to org
     (`redisBucketKeyPrefix + instanceID + ":" + orgID`) → `TestRedisRateLimiter_SharesBudgetAcrossInstances`
     failed: `GUARD FAILED TO DISCOVER ITS SUBJECT: instance B's Wait returned nil (a free
     token) after instance A exhausted the shared burst of 2 — the two instances are not
     sharing one budget (elapsed 770.917µs)`.
  3. `executeWithRetry`'s 429 branch's `Penalize` call dropped →
     `TestExecuteWithRetry_429PenalizesTheInstalledLimiter` failed: `GUARD FAILED TO
     DISCOVER ITS SUBJECT: expected exactly 1 Penalize call after one 429, got 0`.
  All three reverted via backup-file `diff`; confirmed byte-identical to pre-mutation.
- `git status --porcelain` clean before committing — only the two new files and
  `cmd/server/main.go` + `shopify_partner_client.go` changed.
- Full suite: `go build ./... && go vet ./... && go test ./... -count=1` green, 1690
  passing subtests (BASE `2a4aa0f`: 1683; +7 new top-level tests in
  `partner_rate_limiter_test.go`, none with `t.Run` subtests).

## Task 11: Re-derive `childWaitTimeout` for the fleet-wide rate limiter (multi-instance phase 2/3)

- `internal/infrastructure/queue/processors/full_sync_timeout_test.go` (new):
  - `TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned` — scales the REAL,
    current `childWaitTimeout` (read directly from the source, same package; not a
    hand-copied number) and a fixed "realistic worst-case contention" duration (3h — above
    the old 2h deadline, below the new 6h one) through the same fixed ratio, then drives
    `FullSyncProcessor.Process` with children that only complete after the scaled delay.
    Exercises the real `waitForChildren` control flow (abandon-on-deadline), not a constant
    comparison — reading `childWaitTimeout` is what lets mutating it back to `2 * time.Hour`
    change this test's verdict without touching the test file.
  - `TestFullSyncProcessor_TimeoutTooShortAbandonsChildren` — in-file negative control: an
    explicit too-short timeout with children that never complete, asserting the error names
    the abandonment (`"timed out"` + `"waiting for children"`), proving the harness itself
    can produce a failure before relying on an external source mutation to prove it.
  - Mutation (a): `childWaitTimeout` reverted to `2 * time.Hour` →
    `TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned` failed:
    `Process returned timed out after 120ms waiting for children [transaction_sync(pending)];
    a wave that legitimately takes 180ms under fleet contention must not be abandoned by a
    childWaitTimeout of 120ms`. Reverted; test green again.
  - Mutation (b): `queue.lockTTL` re-equalised to `6 * time.Hour` (matching the new
    `childWaitTimeout`) → `TestRecoverStuckJobsReleasesALockForAGenuinelyDeadJob` (pre-existing,
    `internal/infrastructure/queue/recovery_release_test.go`) failed: `expected a genuinely
    dead job's lock to be released, still held by "dead-worker"` — the test's fixture sets
    `StartedAt` 3h in the past specifically to clear the OLD 2h `lockTTL`; at 6h it no longer
    does. Reverted; test green again.
- `internal/infrastructure/config/config_test.go`:
  - `TestLoad_RefusesNonPositiveRateLimitRPS` — a YAML file with `rate_limit_rps: 0`, `-1`,
    `-3.5` must make `config.Load` return an error (the Redis rate limiter's Lua divides by
    the refill rate on its unmet-wait branch; 0 is a division by zero). Mutation (c): the new
    validation removed from `Load` → this test failed for all three values, e.g.
    `shopify.rate_limit_rps: 0 in the config file: want Load to refuse it with an error ...,
    got nil error`. Reverted; test green again.
  - `TestLoad_Defaults_RateLimitRPSPositive` — the untouched default path (no file, no env)
    must still load with `RateLimitRPS > 0`, so the new check does not reject the common case
    every other test in the file relies on.

Full suite: `go build ./... && go vet ./... && go test ./... -count=1` green, 1694 passing
subtests (BASE `fb6281e`: 1690; +4 new top-level tests, no new `t.Run` subtests).

## Task 13: Scale, and read the numbers — documentation only (multi-instance phase 2/3)

No Go code changed; no new tests. Verification for this task is the existing suite staying
green plus the derivation's own citation check:

- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green, 1695
  `=== RUN` invocations, 0 failures, matching BASE `201b20f` exactly.
- `./scripts/verify-citations.sh docs/derivations/rate-limit-budget.md` — every citation
  resolves (no MISSING); three flagged SUSPECT (citing a decision comment rather than a bare
  statement) were read by eye against the cited source and confirmed to land correctly.
- `plantuml -checkonly docs/C4_current.puml` — parses with no errors after the Redis
  relationship-text edits.

The actual measurement this task's own steps 1-3 would produce (single-instance baseline,
then worker=2 reading, for `partner_api_rate_limit_wait_seconds_total` and
`full_sync_duration_seconds`) is NOT run here — see
`docs/runbooks/scale-worker-and-api.md`'s baseline table, left intentionally blank for the
operator to fill in on the real fleet.

## API error contract Task 1: handler doc-comment route conformance (2026-12-28)

New test: `backend/internal/interfaces/http/router/doc_comment_routes_test.go`,
`TestHandlerDocCommentRoutesMatchRouter`.

- Discovers every `// <METHOD> /path` doc comment on an exported handler method in
  `internal/interfaces/http/handler/` and `internal/revenue_api/interfaces/http/handler/`
  (skips `_test.go` files; `t.Fatalf`s if it finds none — a guard that passes on zero
  subjects is a vacuous pass).
- Discovers every route `router.New()` actually registers by walking the AST of
  `router.go`'s `New()` function (not `internal/revenue_api/interfaces/http/router`,
  which has no caller anywhere in the repo and is therefore not "the router that
  actually serves" anything — see IMPLEMENTATION_LOG.md 2026-12-28 entry).
  `t.Fatalf`s if it discovers zero routes.
- Matches each doc comment to its handler method by `<TypeName>.<MethodName>`, resolving
  the `Config` struct's field types rather than assuming field name == type name (one
  field, `LedgerReconReportHandler`, does not follow that convention).
- Compares paths segment-by-segment: a `{name}` or `:name` segment matches the other
  style for the SAME name (doc convention, not a bug); any other mismatch — including a
  genuinely renamed parameter — fails.
- Mutation: reverted one fixed comment
  (`subscription_status_handler.go:23`) back to its wrong path — the guard failed,
  naming that file:line and the correct path. Reverted; `git status --porcelain` clean
  before committing.
- Negative control: the test passes unmodified on the full, fixed set of doc comments —
  `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green, 1352
  `--- PASS` lines, 0 failures.

## API error contract Task 2: documented error-code conformance + two-way drift guard (2026-12-28)

New package: `backend/pkg/apierror/` (`apierror.go`, `apierror_test.go`,
`drift_test.go`).

- `TestWrite_ExplicitCodeSurvives` — an explicit code passed to `Write` is never
  overwritten by a status-derived one.
- `TestWriteStatus_DerivesDocumentedCode` — one subtest per documented code (13, not
  the 6 the docs show examples for), asserting the actual response body `WriteStatus`
  produces for that status.
- `TestWriteStatus_UnknownStatusFallsBackToInternalError`,
  `TestCodeForStatus_UnknownReportsNotOK`, `TestStatusCodes_ReturnsIndependentCopy`.
- `TestDriftGuard_EveryEmittedCodeIsDocumented` / `TestDriftGuard_EveryDocumentedCodeHasAnEmitter`
  — the two-way guard. Discovers the documented set by parsing
  `docs/api/errors.mdx`/`openapi.yaml` for `"code": "X"` occurrences (excluding the
  `ERROR_CODE` format-example placeholder). Discovers the emitted set by parsing every
  non-test `.go` file under `backend/` with `go/ast`, walking calls into
  `apierror.Write`/`WriteStatus`/`CodeForStatus` and resolving the status argument
  through: direct `http.StatusXxx` literals, local variable assignments (including
  across `switch`/`if` branches), one hop of function-parameter forwarding (for a
  wrapper like the GraphQL handler's `writeGraphQLError`), and struct-field literals
  (for the `appLookupError{statusCode, message}` pattern ~70 call sites share).
  Separately scans for any surviving `http.StatusText(` call outside `pkg/apierror`
  itself. `t.Fatalf`s if either discovered set is empty, and if any call site's
  status/code can't be resolved at all (a resolution gap is a loud failure, never a
  silent skip — this is what makes the guard notice an emission it no longer
  recognises, not just an emission it disagrees with).
- Mutations (each reverted; `git status --porcelain` clean before committing):
  1. Reverted one call site (`audit.go:120`) to the old hand-built
     `"code": http.StatusText(status)` shape — `TestDriftGuard_EveryEmittedCodeIsDocumented`
     failed, naming the file:line.
  2. Added a real emission of an undocumented code
     (`apierror.Write(w, http.StatusServiceUnavailable, "AUDIT_LOG_UNAVAILABLE", ...)`
     at `audit.go:120`) — same test failed, naming the undocumented code and its
     location.
  3. Removed the only emitter of a documented code (`GONE`, `org_handler.go:297`) —
     `TestDriftGuard_EveryDocumentedCodeHasAnEmitter` failed, naming `GONE`.
  4. Wrapped the `GONE` call site in a differently-named local function
     (`mutationWrapWriteStatus`) so the discovery's `apierror.WriteStatus(`/`apierror.Write(`
     text match no longer recognises it — both drift tests failed with "status/code...
     not resolvable", proving discovery does not silently pass when an emission is
     hidden, only loudly fails.
- Negative control: `go build ./... && go vet ./... && go test ./... -count=1` from
  `backend/` green, 1728 `--- PASS` lines (verbose), 0 failures — up from 1708 at BASE
  (Task 1's count), the +20 being this package's new subtests.

## API error contract Task 3: record the conformance fix (documentation only, 2026-12-28)

No new tests — this task is `DECISIONS.md` + `docs/api/changelog.mdx` + the pre-commit
checklist, closing `docs/superpowers/plans/2026-12-28-api-error-contract.md`. Verified
the existing suite stays green rather than adding to it:
`go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green, no
Go files changed by this task.

## Chat AI-spend cap: rate limit + max-tokens (2026-12-28)

- `backend/internal/interfaces/http/router/chat_rate_limit_test.go` — through the REAL
  router (`router.New(Config{...})`) with a real `AuthMiddleware` (fake Firebase token
  verifier + user repo standing in for Firebase/Postgres, so `UserFromContext` is
  populated by the production code path) and a real `ChatRateLimiter` over `miniredis`:
  - `TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute` — N requests within limit
    succeed, request N+1 gets 429.
  - `TestChatRoute_PerUserRateLimit_IsPerUser` — user A's exhausted budget does not
    block user B.
  - `TestChatRoute_RateLimit_SharesBudgetAcrossInstances` — two `ChatRateLimiter`
    values, two `redis.Client` connections, one `miniredis` (mirrors
    `partner_rate_limiter_test.go`'s instance-sharing pattern) — share one budget.
  - `TestChatRoute_NoRateLimiterMounted_AllowsUnboundedRequests` — permanent negative
    control pinning the pre-fix "no limit" baseline; must stay green regardless.
- `backend/internal/chat/handler_test.go` —
  `TestHandleChat_MaxTokensReachesProvider` (default cap reaches the mock `AIClient`),
  `TestHandleChat_SetMaxTokensOverridesDefault` (override reaches every tool-loop
  iteration, including after the message history has grown).
- `backend/internal/infrastructure/external/openai_client_test.go` —
  `TestBuildCreateRequest_MaxTokensReachesProvider` /
  `TestBuildCreateRequest_ZeroMaxTokensLeavesProviderDefault` — the cap reaches the
  actual `openai.ChatCompletionRequest` the SDK call would send, with no network call
  (logic extracted into `buildCreateRequest` for exactly this).

**Required mutations, each reverted (verbatim in `verification.md`):**
1. Remove `ChatRateLimiterMW` from the `/chat` route → router tests fail.
2. Mount the existing API-key `RateLimiter` (keyed on `APIKeyFromContext`, which is nil
   for Firebase-authed chat users) in place of `ChatRateLimiter` → the route test still
   fails (200 instead of 429) — this is the one that matters: it proves the test would
   have caught the exact "guard present but blind" defect class the task called out,
   not merely that some middleware is mounted.
3. Drop `MaxTokens` from the request the handler builds → the max-tokens test fails.

Negative control: unmodified tree — all of the above pass; `go build ./... && go vet
./... && go test ./... -count=1` from `backend/` green, 1736 `=== RUN` lines (verbose,
including subtests; +8 over the 1728 baseline for the new top-level tests), 0 failures.

## Local multi-instance compose rehearsal (2026-12-28)

`backend/internal/infrastructure/config/deploy_guard_test.go` — six existing
cohost-only compose guards extended to also run against the root
`docker-compose.yml` (table-driven `t.Run("cohost", ...)` / `t.Run("local", ...)`
subtests, reusing the same discovery helpers — `discoverAppServices`,
`discoverRoleServices`, `assertAppServicesWaitForMigrate`):
- `TestAppServicesBuildingFromBackendDeclareAnImageTag` — per-file build context
  (`../../backend` for cohost, `./backend` for local).
- `TestEveryAppServiceWaitsForMigrate` — every app service in both files waits on
  the one-shot `migrate` job.
- `TestNoComposeServiceDeclaresContainerName` — cohost subtest unchanged (app
  services only); local subtest widened to EVERY service, since the local file has
  no backup-script dependency that would justify pinning postgres/redis either.
- `TestEveryRoleServiceDeclaresRole` — no role service in either file silently
  defaults to `RoleAll` via a missing `ROLE` key.
- `TestEveryRoleServiceSetsConnectionBudget` — presence of `DB_MAX_CONNS`/
  `DB_MIN_CONNS` only; the two files' specific numbers are allowed to differ
  (different connection-budget arithmetic, stated in each file's own comment).
- `TestEveryRoleServiceOwnsSync` — `QUEUE_OWNS_SYNC=true` on every role service in
  both files (hard boot requirement, `requireBootableRoleConfig`).

Deliberately NOT extended to the local file (reasoning recorded next to each test):
`TestInfraSingletonsDeclareContainerName` (cohost-only backup-script dependency),
`TestRedisPersistsWithAOF`, `TestNginxConfHasResolverForDynamicProxyPass`,
`TestNginxConfHasPairedLedgerguardMarkers` (no AOF/nginx concern for local),
`TestEveryComposeServiceDeclaresAStopGracePeriod` (production shutdown-grace
concern, not scoped to this task).

New scenarios covered: a local role service declaring `container_name` (blocks
`--scale`), a local role service skipping `depends_on: migrate`, a local role
service omitting `ROLE` (silently defaults to the most-privileged role). All three
are regression-tested by the mutation+revert cycle recorded in `verification.md`.

## Sync lifecycle: F38, F49, F37, F48, F36, F50 (user-visible-defects Task 1, 2026-12-30)

**Backend** (`backend/internal/interfaces/http/handler/queue_sync_test.go`,
`app_test.go`), stdlib assertions:
- `TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads` (F38) — `EnqueueSync`'s
  response carries an `"id"` key matching the created job (not just `"job_id"`), and
  it is never the literal string `"null"`. Mutation: revert the response to the old
  `job_id`-only map → fails naming the missing `"id"` key.
- `TestAppHandler_ListApps_SyncStatus` (F49) — a completed `full_sync` job yields
  `sync_status: "synced"` and a non-empty `last_sync_at`; a later failed job flips
  `sync_status` to `"failed"` while `last_sync_at` still reports the last
  *successful* sync, not blank. Mutation: remove the `ListApps` writer block → fails
  naming `sync_status` on every assertion.
- `TestAppHandler_ListApps_SyncStatusNeverSynced` (F49) — an app with no `full_sync`
  job ever reports `"never"`, not `"synced"`, with `last_sync_at` absent.
- `mockSyncJobRepoForHandler.ListByAppID` was extended to actually filter by
  status/job_type and sort by `created_at` DESC (previously ignored both filters) —
  needed so the F49 tests exercise the real filtering/ordering logic, not a mock that
  returns everything regardless of query.

**Frontend** (`frontend-flutter/test/`), `flutter test`:
- `services/sync_job_progress_test.dart` (F36) — updated: a job with no item counts
  (and an unknown `progress_pct`/`current_wave` payload) now yields progress `0.0`
  via the real signal only, pinning that the dead fallback field is gone rather than
  silently reachable.
- `providers/sync_status_provider_test.dart` (F37, new) — a failed/cancelled/
  completed job with nothing active surfaces as `AppSyncState.outcome`, not a bare
  idle state; an active job alongside an older finished one still reports
  `isSyncing` with no outcome.
- `widgets/data_loading_mixin_sync_finish_test.dart` (F48, new) — a sync transitioning
  from active to finished triggers an immediate `loadData` call on the watching
  screen, not just a loop iteration. Mutation: restore
  `_lastLoadedAt = null` in `_onSyncStatusChanged` → fails (`Expected: <2> Actual:
  <1>`).
- `widgets/dashboard_app_filter_survives_staleness_test.dart` (F50, new) — after the
  user picks a different app via the Dashboard's own chip, a sync-finish reload
  (the same transition DataLoadingMixin reacts to) refreshes metrics for that chosen
  app rather than reverting the selection to the globally selected app. Mutation:
  revert `DashboardScreen.loadData` to unconditional `setSelectedApp(appId)` → fails
  with the exact revert (`Expected: app2, Actual: app1`).

Full verification run: `verification.md` → "Fix: sync lifecycle (F38, F49, F37, F48,
F36, F50 — user-visible-defects Task 1, 2026-12-30)".

## Figures that are not measurements: F67, F68, F64, F58, F62, F63 (user-visible-defects Task 2, 2026-12-30)

**Backend** (`backend/internal/interfaces/http/handler/`), stdlib assertions:
- `TestFeeSummary_NoTaxOnFeesField_f67` (`fee_handler_test.go`, new) — `GetFeeSummary`'s
  `summary` object has no `total_tax_on_fees_cents` key at all. Mutation: add the field
  back to the response map → fails with `summary contains total_tax_on_fees_cents = 0`.
- `TestMonthlyFees_DetectsActualTierAndFlagsMismatch` (`fee_handler_test.go`, rewritten) —
  a 0%-configured app charged a steady 15% now gets `expected_cut_cents=0` (the
  configured tier) and `fee_guard_ok=false`, not the old self-consistent "pass". This
  test previously pinned the F64 bug as correct behavior.
- `TestMonthlyFees_SteadyOvercharge_f64` (new) — a 15%-entitled app charged a steady
  20% (a real, legal-looking Shopify tier) is flagged, `fee_guard_independent=true`.
  Mutation: drop the `if tierIsIndependent` branch in `buildFeeAudit` → fails
  (`expected_cut_cents = 2000, want 1500`, `fee_guard_ok = true, want false`).
- `TestMonthlyFees_NoIndependentTier_FallsBackToSelfReferential_f64` (new) — with no
  tier configured, the guard falls back to the old self-referential snap AND says so
  via `fee_guard_independent=false`, pinning the documented limitation rather than a
  silent claim of independence.
- `TestRecon_FailedMonthQuery_f58` (`ledger_reconciliation_report_handler_test.go`,
  new) — a `mockTxRepo.findErr` makes `months` still contain exactly one row, flagged
  `query_failed: true`, `reconciled: false` (both the row and the report). Mutation:
  revert to the old bare `continue` → fails with `months = []`.

**Frontend** (`frontend-flutter/test/`), `flutter test`:
- `test/csv_export_cancel_token_test.dart` (F63, new) — a discovering guard over
  `lib/providers/*.dart`: every `_service.fetchCsvBytes(` call-site must pass
  `cancelToken`. Mutation: strip `cancelToken: _cancelToken` from one provider's call →
  fails naming that file and the exact call-site text.
- `test/providers/activation_provider_no_date_params_test.dart` (F62, new) —
  `ActivationProvider.loadReport` sends no `from`/`to` query parameters (this report is
  all-time by design), and the provider exposes no `dateRange`/`setDateRange` surface
  for a screen to bind a picker to.
- `test/services/fee_audit_parse_test.dart` — added cases for `fee_guard_independent`
  parsing (true from JSON; defaults to `false`, not silently claiming independence,
  when absent).
- `test/services/ledger_recon_parse_test.dart` — added cases for `query_failed`/
  `months_failed` parsing, distinct from a clean empty month, and their false/0
  defaults when absent.

Full verification run: `verification.md` → "Fix: figures that are not measurements
(F67, F68, F64, F58, F62, F63 — user-visible-defects Task 2, 2026-12-30)".

**Backend** (`backend/internal/...`), `go test ./... -count=1` — plans, tiers and what a
customer was charged (F29, F47, F66, F28-partial — Task 3, 2026-12-30):
- `billing_org_entitlement_test.go` (F29, new) — `TestPaidUpgradeGrantsOrgEntitlement`
  (a webhook-driven upgrade also flips `organization.PlanTier` for the org the user
  owns), `TestPaidUpgradeDoesNotTouchOrgsUserDoesNotOwn` (an org the user is merely
  ADMIN on stays untouched — the "grants entitlement nobody paid for" negative control),
  `TestOrgEntitlementSyncUnwiredIsNoOp` (an unwired `BillingService` still completes the
  webhook), `TestOrgEntitlementSyncFailurePropagates` (a failed org-tier write surfaces
  as an error so the delivery retries). Mutation: replace `syncOwnedOrgsPlanTier`'s call
  with `return nil` → `TestPaidUpgradeGrantsOrgEntitlement` fails.
- `users_plan_tier_check_test.go` (F47, new) — `TestUsersPlanTierCheckAllowsStarter`
  discovers migration `000063` on disk and asserts its CHECK adds `'STARTER'` without
  dropping `'FREE'`/`'PRO'`. Mutation: drop `'STARTER'` from the migration file → fails.
- `frontend-flutter/test/models/earning_model_mapping_test.dart` (F66) — new
  `RevenueShareTier.fromJson` group: parses the exact live `/api/v1/tiers` response
  shape (`code`/`display_name`/`revenue_share_pct`/…) to a non-empty name and the real
  rate; still accepts the older `name`/`rate_pct` keys. Mutation: revert the factory to
  read only `name`/`rate_pct` → the live-shape test fails (`Expected: 'Small
  Developer', Actual: ''`).
- `mrr_report_handler_test.go` / `retention_handler_test.go` (F28, updated) —
  `TestMRR_EmptyPlanNameBucket`/`TestRetention_EmptyPlanNameBucket` now assert a
  price-tier pseudo-label bucket (e.g. `$40.00/mo`), not a bucket literally named `""`,
  proving both reports group via the shared `planLabeler` rather than the raw,
  live-data-empty `Subscription.PlanName`.

Full verification run: `verification.md` → "Fix: plans, tiers and what a customer was
charged (F29, F47, F66, F28-partial — user-visible-defects Task 3, 2026-12-30)".

**Backend** (`backend/internal/...`), `go test ./... -count=1` — numbers that are wrong,
not missing (F16, F22, F27-partial, F30, F35-partial, F57-partial — Task 4, 2026-12-30,
LAST TASK):
- `ledger_service_test.go` (F16/F30, new) —
  `TestRebuild_ModalRecurringPrice` (four charges at 2900, one prorated outlier at 1450
  as the LAST charge → `BasePriceCents` = 2900, not 1450),
  `TestRebuild_ModalRecurringPrice_TieBreaksToHigherAmount` (renamed from
  `_TieBreaksToMoreRecent` 2026-12-30 — see correction below; a tied 2-and-2 split
  resolves to the higher amount, so a genuine upgrade — which is also the higher price
  here — still wins),
  `TestRebuild_ModalRecurringPrice_AllNegativeFallsBackToLast` (an all-refund history
  falls back to the last charge's own amount rather than inventing one).
- **Corrected 2026-12-30, same day (Critical review of this task).** The first version
  of the F16/F30 fix broke a frequency tie toward the MORE RECENT amount, which
  reintroduces F16 for a 1-vs-1 tie (exactly two recurring charges) whenever the second,
  more recent one is a mid-cycle proration — the single most common real shape, not an
  edge case. Fixed by breaking ties toward the HIGHER amount instead (a prorated charge
  is bounded below the full price it is a fraction of; the Partner API has no field that
  distinguishes the two). New direct unit tests on `modalRecurringPriceCents` (no full
  rebuild needed) in `ledger_service_test.go`:
  `TestModalRecurringPriceCents_OneVsOne_Prorated` (the decisive case — older full
  charge 2900, newer prorated charge 980, 1-vs-1 tie → must pick 2900; fails under the
  reverted recency rule, picking 980),
  `TestModalRecurringPriceCents_OneVsOne_GenuineUpgrade` (older 1900, newer+higher 2900
  → 2900; both rules agree here, included for completeness),
  `TestModalRecurringPriceCents_OneVsOne_Downgrade_StaleForOneCycle` (pins the CHOSEN
  rule's own accepted failure mode: older-higher 2900, newer-lower 1900 genuine downgrade
  → stays 2900 for one more cycle — documented, not a bug),
  `TestModalRecurringPriceCents_SingleCharge`, `TestModalRecurringPriceCents_
  ZeroPositiveRecurring` (no tie possible / no positive candidate at all). Mutation:
  restore the recency tie-break → `TestModalRecurringPriceCents_OneVsOne_Prorated` fails
  (`got 980, want 2900`).
- `ledger_service_test.go` (F22, new) —
  `TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk` — three stores (SAFE, ONE_CYCLE_
  MISSED, CHURNED-by-timing-with-`Status=ACTIVE`) assert `TotalMRRCents ==
  ActiveMRRCents + RevenueAtRiskCents` and that the churned store's MRR is excluded.
  Mutation: `!sub.RiskState.IsChurned()` → `sub.IsActive()` → fails (`TotalMRRCents =
  7000, want 3000`). **Corrected 2026-12-30 (Critical review): this fix is real and kept,
  but is NOT a user-visible defect** — `TotalMRRCents` is discarded by `SyncHandler.
  SyncApp` before any HTTP response, reaches no migration column, and has zero
  `frontend-flutter` references. See `docs/DERIVATION_FINDINGS.md`'s F22 row (moved to
  S3) for the full trace. No new mutation needed for the "is it user-visible" claim since
  none was ever made as a test — the original mutation above still demonstrates the
  (internal) fix is real.
- `metrics_aggregation_service_test.go` (F35, new) —
  `TestGetPeriodMetrics_AsOfIsLatestSnapshotDate` (a range whose END is five days past
  the latest snapshot → `AsOf` is the snapshot's date, not the range end),
  `TestGetPeriodMetrics_EmptySnapshotsHaveNoAsOf` (negative control: no snapshots →
  no `Current` to have an `AsOf` on). Mutation: remove `AsOf: latestDate` → fails.
- `metrics_test.go` (F35, new) — `TestGetLatestMetrics_AsOfIsSnapshotDate`,
  `TestGetLatestMetrics_NoSnapshotHasEmptyAsOf`, `TestGetMetricsByPeriod_AsOfIsSnapshotDate`
  — pin `as_of`/`current.as_of` on the two metrics endpoints' wire format.
- `metrics_display_currency_test.go` (F35, updated) —
  `TestGetLatestMetrics_NoDisplayCurrencyIsUnchanged`'s exact-key-set guard now includes
  `as_of`, with a comment explaining the deliberate addition (distinguishing it from the
  conversion-basis keys the guard originally existed to catch).
- `mrr_report_display_currency_test.go` (F27, updated) —
  `TestMRR_MixedCurrencySubscriptionsNativeStill200` renamed/rewritten to
  `TestMRR_MixedCurrencySubscriptionsNativeIs503` (the decision this task made: refuse,
  not silently sum), plus new `TestMRR_UnknownOnlyCurrencyNativeStill200` (one known
  currency plus unknowns must still render 200 — proving the guard is keyed on
  `len(known) > 1`, not `unknown > 0`). Mutation: remove the native guard from
  `GetMRRReport` → `TestMRR_MixedCurrencySubscriptionsNativeIs503` fails (200 instead
  of 503).
- `earnings_report_display_currency_test.go` (F27, new) —
  `TestEarnings_MixedCurrencyNativeIs503`, `TestEarnings_UnknownOnlyCurrencyNativeStill200`
  — same pair, mirrored for the Earnings report's native path.

**Frontend** (`frontend-flutter/`), `flutter test` — F57, Task 4:
- `test/widgets/lg_service_unavailable_test.dart` (new) — the default (no `autoRetrying`
  passed) renders "Tap Retry to try again.", never "Retrying automatically…";
  `autoRetrying: true` renders the automatic-retry text; `autoRetrying: false` is
  explicitly the same as the default. No mutation test needed beyond these three: the
  widget has no branch left unexercised by them.

Full verification run: `verification.md` → "Fix: numbers that are wrong, not missing
(F16, F22, F27-partial, F30, F35-partial, F57-partial — user-visible-defects Task 4,
2026-12-30, LAST TASK)".
