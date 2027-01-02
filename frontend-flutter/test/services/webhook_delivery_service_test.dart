import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/webhook_model.dart';

/// Decode tests for `GET /api/v1/apps/{appID}/webhook-deliveries`'s
/// contract (`webhookDeliveryRow` / `webhookDeliveriesReport` in
/// webhook_delivery_list_handler.go), matched field-for-field against the
/// actual handler source, not the part-1/2 status reports' description of
/// intent.
void main() {
  group('WebhookDeliveriesReport.fromJson', () {
    test('decodes every field the handler actually sends', () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 12,
        'failedInRange': 3,
        'successRate': 0.75,
        'deliveriesTotal': 12,
        'deliveries': [
          {
            'id': 'd1',
            'receivedAt': '2026-12-24T10:00:00Z',
            'source': 'shopify',
            'topic': 'app_subscriptions/update',
            'storeDomain': 'acme.myshopify.com',
            'appId': 'app-1',
            'status': 'success',
            'payloadSummary': 'topic=app_subscriptions/update bytes=512',
            'httpStatus': 200,
            'errorMessage': null,
          },
        ],
        'receivingEnabled': true,
      });

      expect(report.totalInRange, 12);
      expect(report.failedInRange, 3);
      expect(report.successRate, 0.75);
      expect(report.deliveriesTotal, 12);
      expect(report.deliveries, hasLength(1));
      expect(report.receivingEnabled, isTrue);

      final row = report.deliveries.single;
      expect(row.id, 'd1');
      expect(row.receivedAt, DateTime.parse('2026-12-24T10:00:00Z'));
      expect(row.source, WebhookSource.shopify);
      expect(row.topic, 'app_subscriptions/update');
      expect(row.storeDomain, 'acme.myshopify.com');
      expect(row.appId, 'app-1');
      expect(row.status, WebhookStatus.success);
      expect(row.payloadSummary, 'topic=app_subscriptions/update bytes=512');
      expect(row.httpStatus, 200);
      expect(row.errorMessage, isNull);
    });

    test('a failed row\'s errorMessage reaches the model', () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 1,
        'failedInRange': 1,
        'successRate': 0.0,
        'deliveriesTotal': 1,
        'deliveries': [
          {
            'id': 'd5',
            'receivedAt': '2026-12-24T10:00:00Z',
            'source': 'shopify',
            'topic': 'orders/create',
            'appId': 'app-1',
            'status': 'failed',
            'payloadSummary': 'topic=orders/create bytes=12',
            'httpStatus': 500,
            'errorMessage': 'processing failed: invalid subscription status',
          },
        ],
      });

      expect(report.deliveries.single.errorMessage,
          'processing failed: invalid subscription status');
    });

    test('receivingEnabled decodes true/false as the server sends it', () {
      final on = WebhookDeliveriesReport.fromJson(
          {'deliveries': [], 'receivingEnabled': true});
      final off = WebhookDeliveriesReport.fromJson(
          {'deliveries': [], 'receivingEnabled': false});
      expect(on.receivingEnabled, isTrue);
      expect(off.receivingEnabled, isFalse);
    });

    test(
        'receivingEnabled decodes as null (unknown), never false, when the '
        'server payload omits the key entirely — an older server build, not '
        'a "receiving is off" answer', () {
      final report = WebhookDeliveriesReport.fromJson({'deliveries': []});
      expect(report.receivingEnabled, isNull);
    });

    test('an empty appId (unattributed delivery) decodes as null, not ""', () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 1,
        'failedInRange': 0,
        'successRate': 1.0,
        'deliveriesTotal': 1,
        'deliveries': [
          {
            'id': 'd2',
            'receivedAt': '2026-12-24T10:00:00Z',
            'source': 'shopify',
            'topic': 'app/installed',
            // appId omitted: AppID nil -> server writes "" per
            // webhook_delivery_list_handler.go's buildWebhookDeliveriesReport.
            'appId': '',
            'status': 'success',
            'payloadSummary': 'topic=app/installed bytes=40',
            'httpStatus': 200,
          },
        ],
      });

      expect(report.deliveries.single.appId, isNull,
          reason: '"" is not a real app id — comparing it against a real '
              'selected app id elsewhere would never match, by construction, '
              'the same structural guarantee the backend relies on for '
              'tenancy (see entity.WebhookDelivery doc)');
    });

    test(
        'a failed row whose payload omits errorMessage decodes with '
        'errorMessage null, not a fabricated empty string', () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 1,
        'failedInRange': 1,
        'successRate': 0.0,
        'deliveriesTotal': 1,
        'deliveries': [
          {
            'id': 'd3',
            'receivedAt': '2026-12-24T10:00:00Z',
            'source': 'shopify',
            'topic': 'orders/create',
            'appId': 'app-1',
            'status': 'failed',
            'payloadSummary': 'topic=orders/create bytes=12',
            'httpStatus': 500,
            // no errorMessage key at all, on a FAILED row.
          },
        ],
      });

      final row = report.deliveries.single;
      expect(row.status, WebhookStatus.failed);
      expect(row.httpStatus, 500);
      expect(row.errorMessage, isNull);
    });

    test('a malformed row (unparseable date) is dropped rather than shown', () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 1,
        'failedInRange': 0,
        'successRate': 1.0,
        'deliveriesTotal': 1,
        'deliveries': [
          {
            'id': 'd4',
            'receivedAt': 'not-a-date',
            'source': 'shopify',
            'topic': 'orders/create',
            'status': 'success',
            'payloadSummary': '',
            'httpStatus': 200,
          },
        ],
      });

      expect(report.deliveries, isEmpty);
    });

    test('missing headline figures are absent-safe, not silently wrong', () {
      final report = WebhookDeliveriesReport.fromJson({'deliveries': []});
      expect(report.totalInRange, 0);
      expect(report.failedInRange, 0);
      // successRate has no `?? 0` fallback (I1, review 2027-01-02): absent
      // is UNKNOWN, and 0 would render as a measured 0% just as wrongly as
      // the old server-side default of 1 rendered as a measured 100%.
      expect(report.successRate, isNull);
      expect(report.deliveriesTotal, 0);
      expect(report.deliveries, isEmpty);
    });

    test('successRate null (the server\'s answer for zero deliveries) decodes as null, never 0',
        () {
      final report = WebhookDeliveriesReport.fromJson({
        'totalInRange': 0,
        'failedInRange': 0,
        'successRate': null,
        'deliveriesTotal': 0,
        'deliveries': [],
      });
      expect(report.successRate, isNull,
          reason: 'a rate over zero events is unknown, not a measured 0% '
              'or 100%');
    });
  });

  // WebhookDeliveryService.fetchDeliveries' query-parameter building is not
  // exercised here via a real Dio round trip: ApiClient's _AuthInterceptor
  // calls FirebaseAuth.instance unconditionally on every request, which
  // throws `[core/no-app]` without Firebase.initializeApp() — there is no
  // existing harness in this repo for a real ApiClient round trip (no
  // sibling service has one either), and building one is out of this
  // fix's scope. The source/status enum-to-string mapping this service does
  // is instead covered indirectly: WebhookProvider's tests assert the
  // correct WebhookStatus/WebhookSource VALUES reach fetchDeliveries (see
  // test/providers/webhook_provider_test.dart), and the string literals
  // themselves ('shopify'/'razorpay'/'success'/'failed') are the same ones
  // parseWebhookDeliveryFilter on the server checks for — read together,
  // not proven by an executable test of the wire format.
}
