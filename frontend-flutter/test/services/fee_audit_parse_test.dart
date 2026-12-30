import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/fee_audit_service.dart';

void main() {
  group('FeeAuditReport.fromJson', () {
    test('parses verdict, tier signal, and rows', () {
      final r = FeeAuditReport.fromJson({
        'currency': 'USD',
        'configured_tier': 'SMALL_DEV_0',
        'configured_fee_pct': 0,
        'detected_fee_pct': 15,
        'tier_matches': false,
        'total_gross_cents': 1000000,
        'total_cut_cents': 150000,
        'effective_fee_pct': 15,
        'flagged_months': 1,
        'months_audited': 3,
        'savings_vs_default_cents': 50000,
        'months': [
          {'month': 'Jun', 'gross_cents': 100, 'shopify_cut_cents': 10, 'effective_fee_pct': 10, 'expected_cut_cents': 15, 'fee_variance_cents': -5, 'fee_guard_ok': false},
        ],
      });
      expect(r.detectedFeePct, 15);
      expect(r.tierMatches, isFalse);
      expect(r.flaggedMonths, 1);
      expect(r.allClear, isFalse);
      expect(r.savingsVsDefaultCents, 50000);
      expect(r.months.single.feeGuardOk, isFalse);
    });

    test('allClear true when no flagged months', () {
      final r = FeeAuditReport.fromJson({
        'months_audited': 4,
        'flagged_months': 0,
        'months': [],
      });
      expect(r.allClear, isTrue);
      expect(r.tierMatches, isTrue); // defaults safe
    });

    // F64 (audit 2026-12-30): feeGuardIndependent says whether expected_cut_cents
    // came from a tier configured independently of the deductions being audited,
    // or fell back to a self-referential snap of the observed rate.
    test('parses fee_guard_independent', () {
      final r = FeeAuditReport.fromJson({
        'months': [
          {
            'month': 'Jun',
            'gross_cents': 10000,
            'shopify_cut_cents': 2000,
            'effective_fee_pct': 20,
            'expected_cut_cents': 1500,
            'fee_variance_cents': 500,
            'fee_guard_ok': false,
            'fee_guard_independent': true,
          },
        ],
      });
      expect(r.months.single.feeGuardIndependent, isTrue);
    });

    test('defaults fee_guard_independent to false when absent', () {
      final r = FeeAuditReport.fromJson({
        'months': [
          {'month': 'Jun', 'fee_guard_ok': true},
        ],
      });
      expect(r.months.single.feeGuardIndependent, isFalse);
    });
  });
}
