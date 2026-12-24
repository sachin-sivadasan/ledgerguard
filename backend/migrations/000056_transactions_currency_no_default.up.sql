-- "USD" was the default for transactions.currency, and USD is also a real
-- currency. A row that was never told its currency became indistinguishable
-- from one genuinely denominated in dollars.
--
-- That made the question unanswerable, not just untidy: DistinctCurrencies
-- measures whether this product has multi-currency data at all, and that answer
-- gates per-currency aggregation (F27). While unknown defaulted to USD, the
-- measurement could only ever report one currency.
--
-- Paired with the application fix in parseAmounts, which now yields "" rather
-- than "USD" when no amount carried a currency.
ALTER TABLE transactions ALTER COLUMN currency DROP DEFAULT;

-- Existing rows are deliberately NOT rewritten.
--
-- A historical 'USD' may be true or may be the old sentinel, and there is no
-- way to tell them apart now. Backfilling either way would fabricate exactly
-- what this migration removes. They stay as they are; new rows are honest, and
-- the detector reports unknown counts separately so the mixture is visible.
