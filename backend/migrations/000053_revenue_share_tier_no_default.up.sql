-- F91: the revenue-share tier was guessed at app-creation time.
--
-- Migration 000017 gave the column DEFAULT 'DEFAULT_20'. That default has
-- never fired -- the INSERT in app_repository.go always binds the column --
-- so it was a third opinion, written down and unreachable, contradicting
-- both entity.NewApp (which wrote SMALL_DEV_0) and the SELECTs (which
-- coalesced NULL to DEFAULT_20).
--
-- The tier is now an OVERRIDE: absent means "not stated", and the fee
-- resolver infers the real rate from what Shopify actually deducted. A
-- column default is the one thing that cannot express "not stated", so it
-- goes. NULL is the default now, and it means what it says.
ALTER TABLE apps ALTER COLUMN revenue_share_tier DROP DEFAULT;

COMMENT ON COLUMN apps.revenue_share_tier IS
    'OPTIONAL override of the Shopify revenue-share tier (DEFAULT_20, SMALL_DEV_0, SMALL_DEV_15, LARGE_DEV_15). NULL = not stated: the tier is inferred per app from the observed shopify_fee_cents/gross ratio. Set this only for negotiated terms the observed rate would not reveal.';
