import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/analytics_model.dart';
import 'package:ledgerguard_flutter/models/earning_model.dart';
import 'package:ledgerguard_flutter/providers/earnings_provider.dart';
import 'package:ledgerguard_flutter/services/earnings_service.dart';
import 'package:ledgerguard_flutter/services/active_customers_service.dart';
import 'package:ledgerguard_flutter/services/churn_service.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';
import 'package:ledgerguard_flutter/services/mrr_report_service.dart';
import 'package:ledgerguard_flutter/services/retention_service.dart';
import 'package:ledgerguard_flutter/services/revenue_at_risk_service.dart';
import 'package:ledgerguard_flutter/services/usage_service.dart';
import 'package:ledgerguard_flutter/services/usage_trends_service.dart';
import 'package:ledgerguard_flutter/models/webhook_model.dart';

/// Numbers the client invented when the server gave it none.
///
/// The same class as F143, whose lesson was that the fabrication lived in the
/// *selection* (`orElse`) rather than in the data. These live in **defaults** —
/// which is the same thing in different syntax. A `?? true` or a
/// `?? DateTime.now()` reads as a sensible fallback and renders as a fact.
///
/// The fix in each case is to make absence representable, and let the UI say
/// so instead of guessing.
void main() {
  group('Fee Guard verdict', () {
    test('is null — not OK — when the server did not report one', () {
      final e = ExpenseBreakdown.fromJson({
        'month': '2026-11',
        'gross_cents': 100000,
        // no fee_guard_ok: this payload never ran the Guard
      });

      expect(e.feeGuardOk, isNull,
          reason: 'feeGuardOk defaulted to TRUE, so a payload that never ran '
              'Fee Guard rendered a green "OK" — an audit verdict for an audit '
              'that did not happen. A bool cannot express "not run", which is '
              'why the field has to be nullable.');
    });

    test('a real verdict survives, either way', () {
      expect(ExpenseBreakdown.fromJson({'fee_guard_ok': true}).feeGuardOk, isTrue);
      expect(ExpenseBreakdown.fromJson({'fee_guard_ok': false}).feeGuardOk, isFalse,
          reason: 'making the field nullable must not collapse a real FAILING '
              'verdict into "unknown" — that would hide the alarm the Guard exists to raise');
    });
  });

  group('chart series points', () {
    test('a point with no date is dropped, not dated today', () {
      expect(MrrSnapshot.fromJson({'mrr_cents': 5000}), isNull,
          reason: 'a missing date defaulted to DateTime.now(), which puts a '
              'fabricated point at the right-hand edge of the chart — exactly '
              'where a reader looks for "now". Dropping it leaves a gap, which '
              'is true.');
      expect(ForecastPoint.fromJson({'expected_cents': 100}), isNull,
          reason: 'same, on the forecast');
    });

    test('a point with a date is kept', () {
      final s = MrrSnapshot.fromJson({'date': '2026-11-01', 'mrr_cents': 5000});
      expect(s, isNotNull);
      expect(s!.mrrCents, 5000);
    });
  });

  group('MRR movement breakdown', () {
    // Not a mutation-provable fix — it is a deletion, so there is no behaviour
    // left to break. This pins the absence instead, because the tempting thing
    // is to re-derive it: the net delta is right there, and spreading it over
    // four buckets looks like a breakdown.
    test('is empty rather than derived from a net delta', () async {
      final svc = MetricsService(ApiClient(baseUrl: 'http://localhost'));

      // No network: the method must not even try, because there is nothing on
      // the server to ask for.
      expect(await svc.fetchMrrMovements('any-app'), isEmpty,
          reason: 'this used to take each month\'s net MRR change and assign '
              'it wholly to NEW (if positive) or CONTRACTION (if negative), '
              'then render four bars labelled new / expansion / contraction / '
              'churn. A month where one store upgraded \$500 and another '
              'churned \$500 drew four empty bars and reported a quiet month. '
              'Attribution is the entire reason anyone opens that chart, and '
              'it was the part being invented.');
    });
  });

  // The seven report trend series are the same shape as MrrSnapshot: a row with
  // no usable date became a point dated today, at the right-hand edge of the
  // chart. All seven are checked, not one representative, because they were
  // fixed in a single mechanical pass and that is exactly where one gets missed.
  group('report trend series drop undated rows', () {
    test('every trend point parser refuses a dateless row', () {
      expect(ChurnTrendPoint.fromJson({'churnRate': 0.1}), isNull);
      expect(UsageTrendPoint.fromJson({'usageCents': 100}), isNull);
      expect(UsageWeekPoint.fromJson({'usageCents': 100}), isNull);
      expect(RetentionTrendPoint.fromJson({'retentionRate': 0.9}), isNull);
      expect(RevenueAtRiskTrendPoint.fromJson({'atRiskCents': 100}), isNull);
      expect(ActiveTrendPoint.fromJson({'activeCount': 5}), isNull);
      expect(MrrTrendPoint.fromJson({'mrrCents': 100}), isNull);
    });

    test('a dated row is still parsed', () {
      final p = MrrTrendPoint.fromJson({'date': '2026-11-01', 'mrrCents': 100});
      expect(p, isNotNull);
      expect(p!.date.year, 2026);
    });
  });

  group('Churn report MRR-lost figure', () {
    // The same class as the "fee estimate" and "Fee Guard verdict" groups
    // below, found in review of F16b: `mrrLostCents: (json['mrrLostCents']
    // as num?)?.toInt() ?? 0` turned the backend's explicit "we cannot tell"
    // (a refund-only churned store's MRR lost is not a believable number)
    // into a measured zero loss — F67's class, hardcoded zeros presented as
    // measurements, on a field this file had no case for at all.
    test('is null — not zero — when the backend flags it unknown', () {
      final s = ChurnStore.fromJson({
        'domain': 'refund-only.myshopify.com',
        'shopName': 'Refund Only',
        'mrrLostUnknown': true,
        // no mrrLostCents: the backend sends the field blank/absent for an
        // unknown row, not a literal 0.
        'churnedDate': '2026-11-01',
        'tenureDays': 40,
        'planName': 'Pro',
      });

      expect(s.mrrLostUnknown, isTrue);
      expect(s.mrrLostCents, isNull,
          reason: '`?? 0` rendered this as "-\$0.00", presented as a '
              'measurement rather than the absence of one');
    });

    test('a known figure survives, and is not flagged unknown', () {
      final s = ChurnStore.fromJson({
        'domain': 'known.myshopify.com',
        'mrrLostCents': 980,
        'mrrLostUnknown': false,
      });
      expect(s.mrrLostUnknown, isFalse);
      expect(s.mrrLostCents, 980);
    });

    test('an older payload with no mrrLostUnknown field is treated as known',
        () {
      final s = ChurnStore.fromJson({
        'domain': 'x.myshopify.com',
        'mrrLostCents': 500,
      });
      expect(s.mrrLostUnknown, isFalse,
          reason: 'backward compatibility: a payload predating F16b has no '
              'such field at all, and absence of the flag must not be read '
              'as unknown');
      expect(s.mrrLostCents, 500);
    });
  });

  group('webhook delivery row status/source', () {
    // F57c's defect was not a decode-time default at all — WebhookProvider
    // had NO fetch, so there was no JSON payload for this guard's class of
    // mutation to act on; the hardcoded `<WebhookEvent>[]` is caught by the
    // widget test instead (see test/widgets/webhooks_no_invented_numbers_
    // test.dart). This group pins the same CLASS of defect (a missing field
    // rendering as a specific, healthy-looking value) in the new decode
    // path this fix adds, so the next person touching it doesn't introduce
    // what F57c's own fix just closed.
    test('a row with no status is dropped, not read as a successful delivery', () {
      final e = WebhookEvent.fromJson({
        'id': 'd1',
        'receivedAt': '2026-12-01T00:00:00Z',
        'source': 'shopify',
        'topic': 'app/uninstalled',
        'payloadSummary': 'topic=app/uninstalled bytes=12',
        'httpStatus': 200,
        // no 'status': must not default to 'success', which would render a
        // failed-to-classify delivery as a green SUCCESS badge.
      });
      expect(e, isNull,
          reason: 'defaulting an absent status to success is the same '
              'class of defect as feeGuardOk defaulting to true: an audit '
              'that never ran rendering as a passing one');
    });

    test('a row with no source is dropped, not read as Shopify', () {
      final e = WebhookEvent.fromJson({
        'id': 'd2',
        'receivedAt': '2026-12-01T00:00:00Z',
        'topic': 'orders/create',
        'status': 'failed',
        'payloadSummary': 'topic=orders/create bytes=12',
        'httpStatus': 500,
        // no 'source': must not default to shopify.
      });
      expect(e, isNull);
    });

    test(
        'a row with source "razorpay" is dropped — this app-scoped endpoint '
        'can never actually send one (I2, review 2027-01-02: every Razorpay '
        'delivery is recorded with a nil appId and so can never match an '
        'app-scoped query), so the enum value was removed rather than kept '
        'as a dead case', () {
      final e = WebhookEvent.fromJson({
        'id': 'd2b',
        'receivedAt': '2026-12-01T00:00:00Z',
        'source': 'razorpay',
        'topic': 'payment.captured',
        'status': 'success',
        'payloadSummary': 'topic=payment.captured bytes=40',
        'httpStatus': 200,
      });
      expect(e, isNull);
    });

    test('a complete row survives', () {
      final e = WebhookEvent.fromJson({
        'id': 'd3',
        'receivedAt': '2026-12-01T00:00:00Z',
        'source': 'shopify',
        'topic': 'orders/create',
        'status': 'success',
        'payloadSummary': 'topic=orders/create bytes=40',
        'httpStatus': 200,
      });
      expect(e, isNotNull);
      expect(e!.source, WebhookSource.shopify);
      expect(e.status, WebhookStatus.success);
    });
  });

  group('fee estimate', () {
    test('is withheld when the tier is unknown', () {
      final p = EarningsProvider(
          EarningsService(ApiClient(baseUrl: 'http://localhost')));
      expect(p.calculateFees(100000), isNull);
    });

    test('does not invent a payment-processing rate', () {
      final p = EarningsProvider(
          EarningsService(ApiClient(baseUrl: 'http://localhost')))
        ..debugSetTiers([
          const RevenueShareTier(
              name: 'T', description: '', ratePct: 15, isCurrentTier: true),
        ]);

      final b = p.calculateFees(100000);
      expect(b, isNotNull);
      expect(b!.processingFeeCents, 0,
          reason: 'a flat 2.9% was hardcoded and shown as "Processing Fee" '
              'directly ABOVE the server\'s authoritative breakdown. We do not '
              'know the developer\'s payment processor or their rate — Shopify '
              'does not tell us. Zero with the row hidden is honest; 2.9% is a '
              'guess wearing arithmetic.');
      expect(b.netCents, 100000 - 15000,
          reason: 'net must not be reduced by a fee we invented');
    });
  });
}
