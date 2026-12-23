# 07. Risk Engine

> **The normative rule lives in `CLAUDE.md` §13.** This document describes the code around
> it. Where the two disagree, §13 is right and this file is stale — say so rather than
> reconciling them here. Three documents used to state the rule independently and all three
> drifted (F137).

## What It Does
Classifies each subscription into one of four risk states from its subscription status and
payment timeliness, and computes the aggregates built on that: a risk distribution summary and
total revenue at risk.

- **SAFE** — current, or within the 30-day grace period, or PENDING
- **ONE_CYCLE_MISSED** — 31–60 days past due, *or at least this* when FROZEN
- **TWO_CYCLES_MISSED** — 61–90 days past due
- **CHURNED** — over 90 days past due, or terminal (CANCELLED / EXPIRED / UNINSTALLED)

## Architecture
Domain layer. Pure Go, zero external dependencies — no database, no HTTP, no config — so it is
trivially testable and safe to call anywhere.

**One implementation**: `entity.Subscription.RiskFromStatusAndTiming(now)`.
`service.RiskEngine.ClassifyRisk(sub, now)` is a one-line delegation to it, kept for callers
that already hold a `RiskEngine`. As of 2026-12-23 the webhook subscription-update handler
calls it too; it previously carried its own switch and disagreed about FROZEN (F135).

## Key Files
| File | Lines | Purpose |
|------|-------|---------|
| `backend/internal/domain/entity/subscription.go` | ~304 | **The classifier**: `RiskFromStatusAndTiming`, `riskFromTiming`, `ApplyEventStatus` |
| `backend/internal/domain/service/risk_engine.go` | ~131 | Delegation + aggregates: `DaysPastDue`, summary, revenue at risk |
| `backend/internal/domain/valueobject/risk_state.go` | ~49 | `RiskState`, plus `Severity()` and `AtLeast()` |
| `backend/internal/domain/valueobject/subscription_status.go` | ~110 | Status enum, `IsKnown()`, `NormalizeShopifyStatus()` |

## Data Flow
```
RiskFromStatusAndTiming(now)
│
├── timing := riskFromTiming(now)        ← days-past-due only, computed FIRST
│     ├── ExpectedNextChargeDate == nil → SAFE   (nothing to be late against)
│     ├── ≤ 30 days past due            → SAFE   (includes "not yet due")
│     ├── 31–60                         → ONE_CYCLE_MISSED
│     ├── 61–90                         → TWO_CYCLES_MISSED
│     └── > 90                          → CHURNED
│
└── status decides, except FROZEN which takes the WORSE of the two:
      ├── terminal (CANCELLED/EXPIRED/UNINSTALLED) → CHURNED
      ├── FROZEN                                   → max(ONE_CYCLE_MISSED, timing)
      ├── PENDING                                  → SAFE
      └── anything else (incl. ACTIVE, UNKNOWN)    → timing
```

### Aggregates
```
CalculateRiskSummary(subs)                 CalculateRevenueAtRisk(subs)
├── counts by RiskState                    └── sums MRRCents() where RiskState.IsAtRisk()
└── RiskSummary{Safe,OneCycle,TwoCycles,Churned}
```

## Configuration
None. The thresholds are constants in `riskFromTiming`: 30 / 60 / 90 days.

| Status | Result | Rationale |
|--------|--------|-----------|
| CANCELLED, EXPIRED, UNINSTALLED | CHURNED | terminal |
| FROZEN | **at least** ONE_CYCLE_MISSED | payment failure — and a long-frozen store is churned, not merely at risk |
| PENDING | SAFE | installed, no charge yet — a trial |
| ACTIVE | days past due | |
| UNKNOWN | days past due | best available evidence; see Gotchas |

## API Surface
Not exposed directly. Risk is computed during sync, **persisted** on the subscription, and read
from there — handlers never re-run the engine (RISK-1b), so every surface agrees.

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/v1/apps/{appID}/subscriptions` | rows carry `risk_state` |
| GET | `/api/v1/apps/{appID}/subscriptions/summary` | server-side risk counts over all subscriptions |
| GET | `/api/v1/apps/{appID}/metrics` | risk distribution and revenue at risk |
| POST | `/graphql` | internal GraphQL |

Chat tools (`risk` module): `risk__get_risk_summary`, `risk__list_at_risk`,
`risk__get_risk_timeline`.

## Gotchas
- **FROZEN is not a flat ONE_CYCLE_MISSED.** It is `max(ONE_CYCLE_MISSED, timing)`. A store
  frozen for 200 days is CHURNED. *This file previously taught the flat version as intended
  behaviour; it was a bug, fixed by ADR-058 (F137).*
- **Two writers, and the status-aware one does not always run.** The ledger rebuild calls
  `ClassifyRiskFromTiming` — timing only, correctly, because `AppSubscriptionSale` carries no
  status field (F133). `ApplyEventStatus` runs after it and writes the full classification, and
  is the last writer **where it runs at all**: it is skipped for a shop with no
  `ShopifyShopGID`, on a failed event fetch, and when events carry no status-relevant type. In
  those three cases the timing-only verdict is what persists.
- **An unmodelled status is UNKNOWN, not ACTIVE.** It takes the timing path — the best evidence
  available — but answers *no* to every predicate, so it cannot be mistaken for healthy by
  anything asking `IsActive()`. It used to parse to ACTIVE, which meant a `DECLINED` webhook
  (a payment failure) read as SAFE (F131).
- **`RiskEngine.RiskStateFromDaysPastDue` is deprecated and has no production caller.** It is a
  third copy of the mapping with pre-F130 semantics. Do not reach for it.
- **The grace period is generous.** 30 days past due is still SAFE, matching Shopify's retry
  window.
- **Nil `ExpectedNextChargeDate` → SAFE.** Nothing to be late against. A safe default that can
  mask genuinely missing data.
- **`DaysPastDue` truncates.** `int(hours/24)`, so 30.9 days is 30 — SAFE, not ONE_CYCLE_MISSED.
- **Revenue at risk excludes CHURNED.** That revenue is lost, not at risk.
- **`MRRCents()` divides annual by 12.** A $1200/year subscription contributes $100.
