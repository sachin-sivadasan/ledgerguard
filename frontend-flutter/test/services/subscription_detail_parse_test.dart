import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/payment_history_model.dart';
import 'package:ledgerguard_flutter/models/risk_timeline_model.dart';
import 'package:ledgerguard_flutter/models/transaction_model.dart';
import 'package:ledgerguard_flutter/widgets/lg_risk_badge.dart';

void main() {
  // Field names here are copied from backend service.PaymentHistoryEntry /
  // RiskTimelineEntry json tags. If those tags change, these tests are the
  // thing that notices.
  group('PaymentHistoryEntry.fromJson', () {
    test('parses the backend payload', () {
      final e = PaymentHistoryEntry.fromJson({
        'id': '7b1f0c2e-0000-4000-8000-000000000001',
        'transaction_date': '2026-11-03T00:00:00Z',
        'charge_type': 'RECURRING',
        'gross_amount_cents': 4900,
        'net_amount_cents': 3920,
        'currency': 'USD',
        'earnings_status': 'PAID_OUT',
      });
      expect(e.id, '7b1f0c2e-0000-4000-8000-000000000001');
      expect(e.transactionDate, DateTime.utc(2026, 11, 3));
      expect(e.chargeType, ChargeType.recurring);
      expect(e.grossAmountCents, 4900);
      expect(e.netAmountCents, 3920);
      expect(e.earningsStatus, EarningsStatus.paidOut);
      expect(e.grossFormatted, r'$49.00');
    });

    test('ONE_TIME and REFUND map to their own charge types', () {
      expect(
        PaymentHistoryEntry.fromJson({'charge_type': 'ONE_TIME'}).chargeType,
        ChargeType.oneTime,
      );
      expect(
        PaymentHistoryEntry.fromJson({'charge_type': 'REFUND'}).chargeType,
        ChargeType.refund,
      );
    });

    // A non-USD amount rendered with a dollar sign is a wrong number, not a
    // cosmetic issue — the currency the server sent decides the symbol.
    test('a non-USD amount is not labelled with a dollar sign', () {
      final e = PaymentHistoryEntry.fromJson({
        'gross_amount_cents': 4900,
        'currency': 'EUR',
      });
      expect(e.grossFormatted, '49.00 EUR');
      expect(e.grossFormatted, isNot(contains(r'$')));
    });

    test('missing fields degrade instead of throwing', () {
      final e = PaymentHistoryEntry.fromJson({});
      expect(e.grossAmountCents, 0);
      expect(e.earningsStatus, EarningsStatus.pending);
      expect(e.transactionDate.millisecondsSinceEpoch, 0);
    });
  });

  group('RiskTimelineEntry.fromJson', () {
    test('parses an escalation', () {
      final e = RiskTimelineEntry.fromJson({
        'id': 'evt-1',
        'from_risk_state': 'SAFE',
        'to_risk_state': 'ONE_CYCLE_MISSED',
        'from_status': 'ACTIVE',
        'to_status': 'FROZEN',
        'event_type': 'billing_failure',
        'reason': 'card declined',
        'occurred_at': '2026-12-01T09:30:00Z',
      });
      expect(e.fromRiskState, RiskState.safe);
      expect(e.toRiskState, RiskState.oneCycleMissed);
      expect(e.eventTypeLabel, 'Billing Failure');
      expect(e.isEscalation, isTrue);
      expect(e.isRecovery, isFalse);
      expect(e.occurredAt, DateTime.utc(2026, 12, 1, 9, 30));
    });

    test('parses a recovery', () {
      final e = RiskTimelineEntry.fromJson({
        'from_risk_state': 'TWO_CYCLES_MISSED',
        'to_risk_state': 'SAFE',
      });
      expect(e.isRecovery, isTrue);
      expect(e.isEscalation, isFalse);
    });

    // `reason` is omitempty on the backend struct, so it is genuinely absent
    // for most events rather than empty.
    test('an absent reason parses as empty, not null', () {
      final e = RiskTimelineEntry.fromJson({'event_type': 'sync'});
      expect(e.reason, '');
      expect(e.eventTypeLabel, 'Sync');
    });
  });
}
