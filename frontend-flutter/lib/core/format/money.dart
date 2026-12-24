import 'package:intl/intl.dart';

/// Formats a cent amount in the currency the API reported.
///
/// Five screens formatted every money value with a hardcoded `'\$'` —
/// `dashboard_provider.dart`, `dashboard_screen.dart`, and the ledger
/// reconciliation, fee audit and customer insights reports. A partner paid in
/// EUR read their earnings with a dollar sign in front, which in a revenue
/// product misstates the money rather than merely looking wrong.
///
/// Twenty report screens already did this correctly via
/// `NumberFormat.simpleCurrency(name: currency)`; this is the shared version of
/// what they each wrote privately.
///
/// **`simpleCurrency`, not `currency`.** `NumberFormat.currency(name: 'EUR')`
/// with no explicit symbol renders `EUR29.00`; `simpleCurrency` resolves the
/// glyph and renders `€29.00`. The twenty existing screens already chose
/// correctly and it would be a regression to "unify" them the other way.
///
/// ## An unknown currency renders no symbol
///
/// [currency] is empty when the API does not know — which it now says honestly,
/// rather than defaulting to USD as it did until 2026-12-25. In that case the
/// amount is formatted with grouping and no symbol at all.
///
/// That is deliberate and it is the whole point of the change. A number with no
/// unit is visibly incomplete; a number with the wrong unit reads as a fact.
/// Falling back to `'\$'` here would reintroduce the defect one layer up from
/// where it was just removed.
String formatMoneyCents(
  int cents,
  String currency, {
  int decimalDigits = 2,
}) {
  final amount = cents / 100;
  if (currency.isEmpty) {
    return NumberFormat.decimalPatternDigits(decimalDigits: decimalDigits)
        .format(amount);
  }
  return NumberFormat.simpleCurrency(
    name: currency,
    decimalDigits: decimalDigits,
  ).format(amount);
}

/// [formatMoneyCents] with no decimals, for headline figures.
String formatMoneyCentsWhole(int cents, String currency) =>
    formatMoneyCents(cents, currency, decimalDigits: 0);

/// A short "this figure was converted" line for a screen that shows
/// currency-converted money, e.g. "Converted at the rate of 24 Dec 2026".
///
/// [rateDate] is the `rate_date` / `rateDate` basis field the three
/// currency-converting endpoints return alongside a converted response.
/// Empty when no conversion happened (native figures), in which case this
/// returns "" — callers render nothing rather than a label with no date,
/// which would claim a conversion that didn't occur.
String formatRateDateLabel(String rateDate) {
  if (rateDate.isEmpty) return '';
  final parsed = DateTime.tryParse(rateDate);
  if (parsed == null) return 'Converted at the rate of $rateDate';
  return 'Converted at the rate of ${DateFormat('d MMM yyyy').format(parsed)}';
}
