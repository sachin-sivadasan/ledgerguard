BEGIN;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_plan_tier_check;
ALTER TABLE users ADD CONSTRAINT users_plan_tier_check
    CHECK (plan_tier IN ('FREE', 'PRO'));

COMMIT;
