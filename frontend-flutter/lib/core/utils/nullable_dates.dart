import 'package:intl/intl.dart';

/// Helpers for dates the server may not have sent.
///
/// These fields used to default to `DateTime.now()` when absent, so a record
/// with no date read as having happened today — and, in a newest-first list,
/// sorted to the top as the most recent thing. They are nullable now, which
/// forces three decisions that the default had silently made wrong. Each is
/// taken once, here, so every list answers the same way.

/// Orders two possibly-null dates, **undated last regardless of direction**.
///
/// Undated-last is not symmetric with the sort direction, and that is
/// deliberate. "Oldest first" does not mean "unknown is oldest" — an absent
/// date is not an extreme value, it is the absence of one, and putting it at
/// either end of a range asserts something about it. Last is where a reader
/// expects the leftovers, in both directions.
///
/// [descending] orders the dated rows newest-first when true.
int compareDatesUndatedLast(DateTime? a, DateTime? b, {bool descending = true}) {
  if (a == null && b == null) return 0;
  if (a == null) return 1; // a sinks
  if (b == null) return -1; // b sinks
  return descending ? b.compareTo(a) : a.compareTo(b);
}

/// Whether a possibly-null date falls after [cutoff].
///
/// An undated record is **excluded** from a date range. Counting it would
/// claim it happened in the window, which is exactly what is unknown — and
/// these ranges feed "events in the last 7 days" style counts, where silently
/// including unknowns inflates a number someone reads as a measurement.
bool isAfterOrFalse(DateTime? date, DateTime cutoff) =>
    date != null && date.isAfter(cutoff);

/// Formats a possibly-null date, or returns [placeholder].
///
/// An em dash rather than "Unknown" or today's date: it reads as "nothing
/// here" at a glance in a table, and cannot be mistaken for a value.
String formatOrDash(DateTime? date, DateFormat format,
        {String placeholder = '—'}) =>
    date == null ? placeholder : format.format(date);
