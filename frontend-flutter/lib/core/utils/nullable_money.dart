import 'package:intl/intl.dart';

/// Helpers for money figures the server may not be able to report.
///
/// A figure like the Churn report's "MRR lost" (F16b) can be genuinely
/// unknowable, not merely missing: a churned store whose entire recurring
/// transaction history is refunds/adjustments gives the backend no
/// believable number to report, so it flags the row `unknown` instead of
/// guessing one. `?? 0` on parse turns that "we cannot tell" into a
/// measurement of zero, which then renders as "-$0.00" and sorts as the
/// smallest real loss — the same class of fabrication the "now" parse
/// fallback commits for dates (see `nullable_dates.dart`), just on a
/// different type.
/// These fields are nullable for exactly that reason, and these two helpers
/// are where every list answers "what do we show / where does it sort"
/// the same way, once.

/// Orders two possibly-unknown cent amounts, **unknown last regardless of
/// direction** — the same "absence is not an extreme value" reasoning as
/// [compareDatesUndatedLast] in `nullable_dates.dart`. An unknown loss is not
/// the smallest real loss (that would claim to know it is small); it is the
/// absence of a figure, so it sorts as leftovers at the bottom of either a
/// descending or ascending ranking.
///
/// [descending] orders the known rows largest-first when true (the Churn
/// report's "ranked by MRR lost" ordering).
int compareCentsUnknownLast(int? a, int? b, {bool descending = true}) {
  if (a == null && b == null) return 0;
  if (a == null) return 1; // a sinks
  if (b == null) return -1; // b sinks
  return descending ? b.compareTo(a) : a.compareTo(b);
}

/// Formats a possibly-unknown cent amount as currency, or [placeholder] when
/// unknown.
///
/// An em dash, not "$0.00": "$0.00" reads as a measured zero loss, which
/// unknown is not — it is the absence of a measurement.
String formatCentsOrDash(int? cents, String currency,
        {String placeholder = '—'}) =>
    cents == null
        ? placeholder
        : NumberFormat.simpleCurrency(name: currency).format(cents / 100);
