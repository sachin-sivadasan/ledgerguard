import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/webhook_model.dart';
import 'package:ledgerguard_flutter/providers/events_provider.dart' show TimeRange;
import 'package:ledgerguard_flutter/providers/webhook_provider.dart';
import 'package:ledgerguard_flutter/services/webhook_delivery_service.dart';

class _FakeWebhookDeliveryService extends WebhookDeliveryService {
  _FakeWebhookDeliveryService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));

  WebhookDeliveriesReport? result;
  Object? failure;
  final List<Map<String, dynamic>> requests = [];

  @override
  Future<WebhookDeliveriesReport> fetchDeliveries(
    String appId, {
    String? from,
    String? to,
    WebhookStatus? status,
    WebhookSource? source,
    int? limit,
    int? offset,
    CancelToken? cancelToken,
  }) async {
    requests.add({
      'appId': appId,
      'from': from,
      'to': to,
      'status': status,
      'source': source,
    });
    if (failure != null) throw failure!;
    return result ?? WebhookDeliveriesReport.empty();
  }
}

void main() {
  group('WebhookProvider — before any load', () {
    test('report is null, and the headline getters fall back without throwing', () {
      final provider = WebhookProvider(_FakeWebhookDeliveryService());
      expect(provider.report, isNull);
      expect(provider.isLoading, isFalse);
      expect(provider.error, isNull);
      expect(provider.isServiceUnavailable, isFalse);
      // These must be distinguishable from "loaded, zero deliveries" by a
      // caller checking report == null / isLoading first — receivingEnabled
      // is null here for the same reason: there is no report to read it
      // from yet, not a "confirmed off" answer.
      expect(provider.receivingEnabled, isNull);
      expect(provider.successRate, '—');
    });
  });

  group('WebhookProvider — loading state', () {
    test('isLoading is true while the request is in flight, distinct from empty', () async {
      final service = _FakeWebhookDeliveryService(
        result: WebhookDeliveriesReport.empty(),
      );
      final provider = WebhookProvider(service);

      final future = provider.loadDeliveries('app-1');
      expect(provider.isLoading, isTrue);
      expect(provider.report, isNull);

      await future;
      expect(provider.isLoading, isFalse);
    });
  });

  group('WebhookProvider — error state', () {
    test('a non-503 failure sets error, not isServiceUnavailable, and leaves report null',
        () async {
      final service = _FakeWebhookDeliveryService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/x'),
          message: 'boom',
        ),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.error, 'boom');
      expect(provider.isServiceUnavailable, isFalse);
      expect(provider.report, isNull);
      expect(provider.isLoading, isFalse);
    });

    test('a 503 sets isServiceUnavailable distinctly from a plain error', () async {
      final service = _FakeWebhookDeliveryService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/x'),
          response: Response(requestOptions: RequestOptions(path: '/x'), statusCode: 503),
          type: DioExceptionType.badResponse,
        ),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.isServiceUnavailable, isTrue);
      expect(provider.error, isNotNull);
    });
  });

  group('WebhookProvider — receivingEnabled is the server\'s fact, never row-count-derived', () {
    test('receivingEnabled is true straight off a report with zero deliveries', () async {
      final service = _FakeWebhookDeliveryService(
        result: const WebhookDeliveriesReport(
          totalInRange: 0,
          failedInRange: 0,
          successRate: 1,
          deliveriesTotal: 0,
          deliveries: [],
          receivingEnabled: true,
        ),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.receivingEnabled, isTrue,
          reason: 'an unfiltered zero with receiving ON must read as ON — '
              'not as "off" the way a row-count inference would get this '
              'wrong for a new/quiet app');
      expect(provider.totalInRange, 0);
      expect(provider.failedInRange, 0);
    });

    test('receivingEnabled is false straight off the server flag', () async {
      final service = _FakeWebhookDeliveryService(
        result: const WebhookDeliveriesReport(
          totalInRange: 0,
          failedInRange: 0,
          successRate: 1,
          deliveriesTotal: 0,
          deliveries: [],
          receivingEnabled: false,
        ),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.receivingEnabled, isFalse);
    });

    test('receivingEnabled is null (unknown) when the loaded payload omitted the key, '
        'never coerced to false', () async {
      final service = _FakeWebhookDeliveryService(
        // WebhookDeliveriesReport.empty() has receivingEnabled: null by
        // construction — the same shape as a real decode of a payload
        // missing the key.
        result: WebhookDeliveriesReport.empty(),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.receivingEnabled, isNull);
    });

    test('a status/source filter does not change receivingEnabled', () async {
      final service = _FakeWebhookDeliveryService(
        result: const WebhookDeliveriesReport(
          totalInRange: 0,
          failedInRange: 0,
          successRate: 1,
          deliveriesTotal: 0,
          deliveries: [],
          receivingEnabled: true,
        ),
      );
      final provider = WebhookProvider(service)..setStatusFilter(WebhookStatus.failed);

      await provider.loadDeliveries('app-1');

      expect(provider.receivingEnabled, isTrue,
          reason: 'receivingEnabled is a host-level fact, independent of '
              'whatever filter narrowed this particular result to zero');
    });
  });

  group('WebhookProvider — headline figures never recomputed client-side', () {
    test('successRate renders the server value, not deliveries.length-derived math', () async {
      // A report with 10 total, 1 page returned (limit-style scenario): if
      // successRate were recomputed from the page instead of taken from the
      // server, this would read differently than the server's own figure.
      final service = _FakeWebhookDeliveryService(
        result: const WebhookDeliveriesReport(
          totalInRange: 10,
          failedInRange: 1,
          successRate: 0.9,
          deliveriesTotal: 10,
          deliveries: [],
        ),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.successRate, '90.0%');
      expect(provider.totalInRange, 10);
      expect(provider.failedInRange, 1);
    });
  });

  group('WebhookProvider — filters reach the server, not a client-side list', () {
    test('setStatusFilter/setSourceFilter/setTimeRange all trigger a re-fetch with the filter',
        () async {
      final service = _FakeWebhookDeliveryService(
        result: WebhookDeliveriesReport.empty(),
      );
      final provider = WebhookProvider(service);
      await provider.loadDeliveries('app-1');
      service.requests.clear();

      provider.setStatusFilter(WebhookStatus.failed);
      await Future<void>.delayed(Duration.zero);
      expect(service.requests.last['status'], WebhookStatus.failed);

      provider.setSourceFilter(WebhookSource.shopify);
      await Future<void>.delayed(Duration.zero);
      expect(service.requests.last['source'], WebhookSource.shopify);

      provider.clearFilters();
      await Future<void>.delayed(Duration.zero);
      expect(service.requests.last['status'], isNull);
      expect(service.requests.last['source'], isNull);
    });
  });

  group('startAndEndOfRange — UTC, not local time (Minor, review 2027-01-02)', () {
    // Dart's DateTime has no constructable arbitrary-offset local time
    // without the `timezone` package (`.toUtc()` on a non-UTC instance
    // depends on the TEST PROCESS'S OWN system timezone, which is not
    // controllable here) — so this cannot literally construct "2am IST"
    // and watch it misbehave under the pre-fix local-time code. What IS
    // deterministic and worth pinning: the UTC INSTANT's calendar date is
    // what drives the bound, not whatever local wall-clock date a caller
    // might have computed from the same instant under a positive offset.
    // A UTC instant of 2027-01-01T20:30Z is "2027-01-01" in UTC terms; a
    // caller in IST (+5:30) reading its own LOCAL clock at this exact
    // instant would see 2027-01-02T02:00, one calendar day ahead. The old
    // code used that local date; this pins that the new code uses the UTC
    // one instead.
    test('"Today" resolves from the UTC calendar date of the instant, not a '
        'later local calendar date the same instant could report under a '
        'positive UTC offset', () {
      final utcInstant = DateTime.utc(2027, 1, 1, 20, 30); // still "today" = Jan 1 in UTC
      final (from, to) = startAndEndOfRange(TimeRange.today, utcInstant);

      expect(from, '2027-01-01');
      expect(to, '2027-01-01');
      // The local date an IST viewer's wall clock would show at this same
      // instant (Jan 2) must NOT be what "Today" resolved to.
      expect(from, isNot('2027-01-02'));
    });

    test('thisWeek/thisMonth also compute from the UTC calendar date', () {
      final utcInstant = DateTime.utc(2027, 1, 1, 20, 30);

      final week = startAndEndOfRange(TimeRange.thisWeek, utcInstant);
      expect(week.$1, '2026-12-25'); // 7 days back from the UTC instant
      expect(week.$2, '2027-01-01');

      final month = startAndEndOfRange(TimeRange.thisMonth, utcInstant);
      expect(month.$1, '2027-01-01'); // 1st of the UTC month
      expect(month.$2, '2027-01-01');
    });

    test('a DateTime already flagged UTC round-trips through toUtc() unchanged', () {
      final utcNow = DateTime.utc(2027, 1, 2, 10);
      final (from, to) = startAndEndOfRange(TimeRange.today, utcNow);
      expect(from, '2027-01-02');
      expect(to, '2027-01-02');
    });
  });
}
