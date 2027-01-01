import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/utils/nullable_money.dart';

/// "MRR lost" (F16b) can be genuinely unknowable, not merely missing: a
/// churned store whose entire recurring transaction history is
/// refunds/adjustments gives the backend no believable number to report. That
/// forces the same three decisions `nullable_dates.dart` forces for an undated
/// record — where it sorts, what it renders as — taken once here so every
/// list answers the same way.
void main() {
  group('sort placement', () {
    test('unknown rows sink to the bottom, largest-first', () {
      final rows = <int?>[1000, null, 5000]
        ..sort((a, b) => compareCentsUnknownLast(a, b));
      expect(rows, [5000, 1000, null],
          reason: 'an unknown figure used to arrive from the server as a '
              'plain int (0), which sorted as the smallest real loss — an '
              'unknown loss is not small, it is not known at all');
    });

    test('unknown rows sink to the bottom ascending too', () {
      final rows = <int?>[5000, null, 1000]
        ..sort((a, b) => compareCentsUnknownLast(a, b, descending: false));
      expect(rows, [1000, 5000, null],
          reason: 'an absent figure is not an extreme value in either '
              'direction — it sorts as leftovers, not as the bottom of a '
              'real ranking');
    });

    test('two unknown rows are equal, so the sort stays stable', () {
      expect(compareCentsUnknownLast(null, null), 0);
    });
  });

  group('display', () {
    test('an unknown figure renders as a dash, not as a measured zero', () {
      expect(formatCentsOrDash(null, 'USD'), '—');
    });

    test('a real figure renders as currency', () {
      expect(formatCentsOrDash(298000, 'USD'), contains('2,980.00'));
    });
  });
}
