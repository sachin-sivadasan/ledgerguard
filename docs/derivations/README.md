# Derivations

A derivation is the **dependency argument** for a subsystem: why each part exists, in the
order the parts became necessary. One file per subsystem or integration — deliberately
crossing service boundaries, which is what per-service docs cannot do.

A derivation is not a design doc (no alternatives weighed), not a spec (no acceptance
criteria), and not a tutorial (no steps to follow). It answers one question: **why is this
piece here** — and backwards: **what breaks if you remove it.**

Each one is written in `WANT → need → ADD` steps, where every ADD names the real artefact
and cites it `file:line`, and unbuilt steps are marked as unbuilt *in the step*. Written
from the code, never from memory, and reviewed before publishing.

| Derivation | Explains | Verified against |
|---|---|---|
| [money-and-currency.md](money-and-currency.md) | Where a money figure loses its unit — five places, only one of which looks like a bug — and what had to be added to give it one back. Includes the guard whose "the compiler enforces this" claim was false, and the detector built with an instrument that could only return one answer | `50fd96d`, 2026-12-25 |
| [logging-and-log-search.md](logging-and-log-search.md) | Why the logger is zap+ECS, why `request_id` exists in four forms to survive the hops it makes, and the nine places correlation stops (five by construction, four by accident — two of those on every request) | `bbce19b`, 2026-12-16 |
| [sync-pipeline.md](sync-pipeline.md) | One click to a finished sync: enqueue, worker pool, locks and heartbeats, the three-wave order, crash recovery — and the lost bug numbers (the queue's "Bug N fix" comments resolve nowhere; their reasons live under a different numbering) | `411b7b1`, 2026-12-16 · **re-verified `de15eef`, 12-24** |
| [ledger-rebuild.md](ledger-rebuild.md) | How raw transactions become subscriptions and snapshots: the inference rules applied to Shopify data, what "price" means, and why the daily snapshot is a derived cache rather than the audit trail four documents called it | `9ae472e`, 2026-12-16 · **re-verified `de15eef`, 12-24** |
| [risk-and-cancel-trap.md](risk-and-cancel-trap.md) | Why a Shopify cancel is not churn, and which rule actually writes `risk_state` — one classifier since ADR-058, and a fourth webhook writer that bypasses it on an unauthenticated route (F146) | `67c0a95`, 2026-12-16 · **re-verified `de15eef`, 12-24** |
| [demo-mode.md](demo-mode.md) | The mock/live boundary: what demo mode is for (recorded three times, incompatibly), and why fabricated data reaching a paying user is worse than an empty screen — the argument the seeded-app rewrite carried out | `cd1b7a4`, 2026-12-16 · **re-verified `de15eef`, 12-24** |
| [auth-and-tenancy.md](auth-and-tenancy.md) | Firebase sign-in → org membership → partner account → one app's financials: the fifteen points that resolve who may see what, four denial codes for one question, and the admin gate that cannot say no | `0fefb4b`, 2026-12-17 |
| [plan-and-price.md](plan-and-price.md) | What a "plan" and a "price" mean when the Partner API supplies no plan name: five referents for one word, a price that is one charge, and why the interval stopped being a guess (F132) | `039e96b`, 2026-12-17 · **re-verified `de15eef`, 12-24** |
| [freshness-and-refresh.md](freshness-and-refresh.md) | How old a number on screen is, what would update it, and how a user would know: four refresh triggers behind one 2-minute clock, a date that survives in the trend and dies in the headline, and a sync-completion reload that cannot fire | `9d17aca`, 2026-12-17 |
| [degradation-policy.md](degradation-policy.md) | What happens when a dependency is missing, and who finds out: ten optional subsystems, a missing env var that silently deletes API surface, and a health check that cannot report the one condition it was written for | `7ba3f53`, 2026-12-17 |
| [reports-layer.md](reports-layer.md) | How a report request becomes rows on a screen: seven different answers to "how many reports are there", the conventions all 21 handlers share that nothing documents, and the reconciliation report that silently drops a month it could not read | `45182e1`, 2026-12-17 |
| [earnings-and-fees.md](earnings-and-fees.md) | What "Shopify underpaid you" rests on: the Fee Guard derives its expected figure from the fee it is auditing, so it flags an off-tier month and cannot see a consistent overcharge at a legal rate | `7c719e3`, 2026-12-17 |
| [log-store-postgres-proposed.md](log-store-postgres-proposed.md) | Where logs would be kept and searched if ADR-052 is adopted, and why a log sink gated off by default is data loss rather than a feature flag | `bbce19b`, 2026-12-16 |
| [identity-and-keys.md](identity-and-keys.md) | What identifies a shop, a subscription and a transaction at each level — the keys, the grains, and what happens on the merchant events that move a key: plan change, rename, reinstall, cancel-then-resubscribe, and the one that is not a merchant action at all | `7e4d225`, 2026-12-20 · **re-verified `de15eef`, 12-24** |
| [durability-and-recovery.md](durability-and-recovery.md) | Which data is re-derivable from Shopify and which is not, what preserves the rest, and how anyone would find out it had stopped — including why "not re-derivable" was the wrong verdict on the one table the runbook wrote off (settled by ADR-062) | `055892d`, 2026-12-20 |
| [sync-truthfulness.md](sync-truthfulness.md) | What "completed" means, what a partial failure looks like from outside, and who finds out — the ways a sync ends, the causes of a row stuck in `processing`, and the one the recovery sweeps cannot reach | `54b5c85`, 2026-12-21 · **re-verified `de15eef`, 12-24** |
| [free-to-paid.md](free-to-paid.md) | What a plan tier is, what it gates, and what happens when payment stops — paying moves exactly one gate, and that one answers 501 | `1a50d01`, 2026-12-21 · **re-verified `de15eef`, 12-24** |
| [shopify-webhook-ingress.md](shopify-webhook-ingress.md) | What a Shopify webhook is allowed to change, given that it names the *shop* and never the *app* — what one crafted delivery achieves end to end, what self-heals and what does not, and why the missing app identity and the missing HMAC are one decision | `5a066fb`, 2026-12-24 |
| [audit-trail.md](audit-trail.md) | What is recorded about who did what, why three separate tables do it, and which actions leave no record — including the most destructive one, which left none at all until a reader and a writer were both added on the same day | `feat/audit-evidence`, 2026-12-24 |
| [authentication.md](authentication.md) | How a request proves who it is — and why a stolen password is currently enough to prove anything the product can be asked, including wiping any customer's data | `383a92c`, 2026-12-24 |
| [mutual-exclusion.md](mutual-exclusion.md) | Why a sync job for one app, of one type, can never run on two queue workers at once — the lock, heartbeat, steal and sweep chain, eight steps — and where that guarantee stops: an entire HTTP route and a demo-seed path that reach the rebuild with no lock manager at all, and a liveness check (not the steal's own ownership transfer, which is atomic) that fails open on the same error class the sweep fails closed on | `a795092`, 2026-12-25 · **corrected after fresh-reader review round 1, `220fb87`** · **corrected again after review round 2 (fixed a wrong-function citation and three true claims the round-1 fix deleted along with false ones), 2026-12-25** |
| [process-topology.md](process-topology.md) | Why phase 2 split one binary into `api`/`worker`/`scheduler` roles plus a one-shot migration job, and why only the scheduler role needed a distributed lease: a queue consumer is made safe at N by a delivery guarantee that already existed (`BRPOP`); a scheduler's tick is produced locally, with nothing downstream to arbitrate it, which is why it needed one upstream of the tick instead | `67e9d08`, 2026-12-26 |
| [rate-limit-budget.md](rate-limit-budget.md) | Why the Shopify Partner API rate limiter moved from a bucket per process to one bucket per partner org shared over Redis, and why that move forced `childWaitTimeout` to be re-derived rather than left alone — including why the 40-minute baseline every number downstream multiplies has never actually been measured | `201b20f`, 2026-12-26 |

> **The anchor column was wrong for four consecutive rows until 2026-12-24.** Each carried the
> *next* file's commit — `identity-and-keys` showed `durability`'s, and so on down to
> `free-to-paid`, which showed `53197c3`, an anchor belonging to no file in the table. A
> copy-paste-down error, and invisible because every value in the column looked like a
> plausible commit. Corrected against each file's own header, which is the source of truth.
>
> **A note on these blurbs.** Several used to lead with a count — "seven rules", "seven
> gates", "the seven places", "fifteen surfaces". Those are the statements the skill warns
> decay first, and four of them had: the rules are now one, the gates answer 501, the
> fabrications are deleted. The counts that survive are ones where the number *is* the point.
> Prefer saying what a thing is for.

### The observability decision trail

These four documents are meant to be read in order. Each answers a different question, and
they are kept side by side on purpose — including the options not taken, because the
trade-offs are the useful part.

| Read | Document | Question it answers | Status |
|---|---|---|---|
| 1 | `logging-and-log-search.md` | How does logging work today, and where does correlation break? | Built (①-⑮), reviewed |
| 2 | `DECISIONS.md` ADR-050 | Why zap + ECS field naming? | Settled, shipped |
| 3 | `DECISIONS.md` ADR-051 | Where do logs go? — the Elasticsearch answer | Decided, never deployed |
| 4 | `DECISIONS.md` ADR-052 + [log-store-postgres-proposed.md](log-store-postgres-proposed.md) | Where do logs go? — the Postgres answer | **Proposed, optional** |

ADR-051 and ADR-052 are **two independent layers of one plan, not competing options.** Vector
feeds Elasticsearch by tailing stdout; the Postgres sink is a second zap core teed off the same
logger — neither reads the other's output, so both can run. `LOG_SINK` selects sinks, not
designs. ADR-052 also carries a comparison of the four store options (ES / Postgres / Loki /
managed off-box) for reference. Nothing is deployed yet.

## Reading one

Read the slab first — the whole chain is one code block, top to bottom. The `## Detail`
toggles are there for the steps you stop at, not to be read in order. If a derivation has
a centrepiece section between the slab and the detail, that is the question the document
exists to settle; read it before the toggles.

## Keeping them true

A derivation is falsified by the system growing. Prefer statements of **what a piece is
for** over statements of **where things appear** or **how many there are** — the first
survives a refactor, the second does not.

When you touch a subsystem that has a derivation, re-read the chain and ask whether each
step's ADD is still the real one. **Add a dated line rather than silently rewriting** —
the history of why a part changed is often the most useful thing in the file. If a
correction changes what the document concludes, say so in the header.

## Where to start

Read these four in order if you are new to the system. They are the path one unit of work takes.
Steps 2 and 3 hand off explicitly, in the documents' own words; 1 and 4 are framing rather than a
declared dependency — `sync-pipeline.md` does not name auth as a prerequisite, and
`freshness-and-refresh.md` declares its one dependency as `demo-mode.md`, not `ledger-rebuild.md`.

1. **[auth-and-tenancy.md](auth-and-tenancy.md)** — who is asking, and which app's money they may
   see. Everything else assumes this resolved.
2. **[sync-pipeline.md](sync-pipeline.md)** — one click to a finished sync: the machinery.
   **[sync-truthfulness.md](sync-truthfulness.md)** is its companion: whether the "completed" it
   reports afterwards is earned.
3. **[ledger-rebuild.md](ledger-rebuild.md)** — raw charges become subscriptions and snapshots.
   Read its supersession note first; **[identity-and-keys.md](identity-and-keys.md)** carries the
   part that changed.
4. **[freshness-and-refresh.md](freshness-and-refresh.md)** — how old the number on screen is.

The rest answer specific questions and can be read on their own.

## The second batch (2026-12-20/21)

`identity-and-keys`, `durability-and-recovery`, `sync-truthfulness` and `free-to-paid` came from
reframing [`../MUST_FIX_FINDINGS.md`](../MUST_FIX_FINDINGS.md) — the first, rejected must-have list
— from "what is broken" into "what question does this answer". Each was written by one agent and
verified line-by-line by a different one; the corrections are recorded as dated notes in the steps,
and `progress.md` holds the ledger, including two controller errors and three corrections a writer
declined with evidence. They added 33 findings, taking `../DERIVATION_FINDINGS.md` from 77 to 110.

