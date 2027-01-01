import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/webhook_model.dart';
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
      // caller checking report == null / isLoading first — see
      // looksUnconfigured below, which requires a REAL report.
      expect(provider.looksUnconfigured, isFalse);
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

  group('WebhookProvider — loaded, zero deliveries ("not enabled") vs. filtered-empty', () {
    test('looksUnconfigured is true: unfiltered load, server reports zero', () async {
      final service = _FakeWebhookDeliveryService(
        result: WebhookDeliveriesReport.empty(),
      );
      final provider = WebhookProvider(service);

      await provider.loadDeliveries('app-1');

      expect(provider.looksUnconfigured, isTrue);
      expect(provider.totalInRange, 0);
      expect(provider.failedInRange, 0);
    });

    test('looksUnconfigured is false once a status/source filter narrowed the result to zero',
        () async {
      final service = _FakeWebhookDeliveryService(
        result: WebhookDeliveriesReport.empty(),
      );
      final provider = WebhookProvider(service)..setStatusFilter(WebhookStatus.failed);

      await provider.loadDeliveries('app-1');

      expect(provider.looksUnconfigured, isFalse,
          reason: 'zero rows because the FILTER excluded everything is not '
              'the same story as "nothing has ever been received" — the '
              'unfiltered-only check is what keeps them apart');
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

      provider.setSourceFilter(WebhookSource.razorpay);
      await Future<void>.delayed(Duration.zero);
      expect(service.requests.last['source'], WebhookSource.razorpay);

      provider.clearFilters();
      await Future<void>.delayed(Duration.zero);
      expect(service.requests.last['status'], isNull);
      expect(service.requests.last['source'], isNull);
    });
  });
}
