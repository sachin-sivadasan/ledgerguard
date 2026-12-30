-- F47: a STARTER purchase can never be recorded for a user, because
-- users.plan_tier's CHECK constraint (migration 000001) only ever allowed
-- FREE/PRO. valueobject.PlanTierStarter has existed since billing_subscription.go's
-- MapToPlanTier was written, so every STARTER webhook delivery hit this
-- constraint and retried forever (see billing_service.go HandleWebhookEvent).
--
-- organizations.plan_tier (migration 000036) already allows STARTER — this
-- migration brings users.plan_tier into agreement with it.
BEGIN;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_plan_tier_check;
ALTER TABLE users ADD CONSTRAINT users_plan_tier_check
    CHECK (plan_tier IN ('FREE', 'STARTER', 'PRO'));

COMMIT;
