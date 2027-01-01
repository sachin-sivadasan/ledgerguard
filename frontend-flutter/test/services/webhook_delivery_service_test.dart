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
          },
        ],
      });

      expect(report.totalInRange, 12);
      expect(report.failedInRange, 3);
      expect(report.successRate, 0.75);
      expect(report.deliveriesTotal, 12);
      expect(report.deliveries, hasLength(1));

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
            'source': 'razorpay',
            'topic': 'payment.captured',
            // appId omitted: AppID nil -> server writes "" per
            // webhook_delivery_list_handler.go's buildWebhookDeliveriesReport.
            'appId': '',
            'status': 'success',
            'payloadSummary': 'topic=payment.captured bytes=40',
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
        'a row with no errorMessage in the payload decodes cleanly — the '
        'server does not send this field at all today (see WebhookEvent '
        "doc comment: webhookDeliveryRow never serializes it, though the "
        'entity carries one)', () {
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
      // The model has no errorMessage field to assert on — deliberately;
      // see this test group's doc comment and the model's own.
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
      expect(report.successRate, 0);
      expect(report.deliveriesTotal, 0);
      expect(report.deliveries, isEmpty);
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
