import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/payout_history_service.dart';

void main() {
  // F150 follow-up: `period` is now a Shopify payout WINDOW label
  // ("YYYY-MM-DD to YYYY-MM-DD" — PayoutWindow.Label() on the backend), not a bare
  // "YYYY-MM" calendar month. periodLabel must render it readably, not as the raw
  // ISO range string and not as a month that doesn't match the window.
  group('PayoutHistoryRow.periodLabel', () {
    test('renders a same-month window as a readable day range', () {
      final row = PayoutHistoryRow(
        period: '2026-06-01 to 2026-06-10',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      expect(row.periodLabel, 'Jun 1–10, 2026');
      // Must not fall back to the raw ISO string.
      expect(row.periodLabel, isNot(contains(' to ')));
    });

    test('renders the 11th-to-5th-last-day window', () {
      final row = PayoutHistoryRow(
        period: '2026-06-11 to 2026-06-25',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      expect(row.periodLabel, 'Jun 11–25, 2026');
    });

    test('renders a window that spans months differently (defensive)', () {
      final row = PayoutHistoryRow(
        period: '2026-05-28 to 2026-06-02',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      expect(row.periodLabel, 'May 28–Jun 2, 2026');
    });

    test('falls back to a formatted month for a legacy "YYYY-MM" period', () {
      final row = PayoutHistoryRow(
        period: '2026-06',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      expect(row.periodLabel, 'Jun 2026');
    });

    test('falls back to the raw string when nothing parses', () {
      final row = PayoutHistoryRow(
        period: 'garbage',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      expect(row.periodLabel, 'garbage');
    });

    test('periodRange parses start and end of the window', () {
      final row = PayoutHistoryRow(
        period: '2026-06-01 to 2026-06-10',
        amountCents: 1000,
        chargeCount: 1,
        availableDate: '',
      );
      final range = row.periodRange;
      expect(range, isNotNull);
      expect(range!.start, DateTime.parse('2026-06-01'));
      expect(range.end, DateTime.parse('2026-06-10'));
    });
  });
}
