import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';

import '../helpers/fake_api_client.dart';

void main() {
  group('DashboardMetrics.fromJson — currency basis', () {
    test('parses rate_date/source from the top level (GetLatestMetrics shape)', () {
      final m = DashboardMetrics.fromJson({
        'currency': 'INR',
        'active_mrr_cents': 500000,
        'rate_date': '2026-12-24',
        'source': 'ecb',
      });
      expect(m.rateDate, '2026-12-24');
      expect(m.source, 'ecb');
    });

    test('rate_date/source are "" on a native response', () {
      final m = DashboardMetrics.fromJson({
        'currency': 'USD',
        'active_mrr_cents': 500000,
      });
      expect(m.rateDate, isEmpty);
      expect(m.source, isEmpty);
    });
  });

  group('MetricsService.fetchMetrics — display_currency scoping', () {
    test('native (displayCurrency="") sends NO display_currency parameter, and hits /metrics',
        () async {
      final api = FakeApiClient(
        jsonBody: {'currency': 'USD', 'active_mrr_cents': 100000},
      );
      final service = MetricsService(api);

      await service.fetchMetrics('app1',
          from: DateTime(2026, 12, 1), to: DateTime(2026, 12, 25));

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/metrics',
          reason: 'native figures keep using the date-range-aware route');
      expect(query, isNotNull);
      expect(query!.containsKey('display_currency'), isFalse,
          reason: 'native must omit the parameter entirely, not send it empty');
      expect(query['start'], '2026-12-01');
      expect(query['end'], '2026-12-25');
    });

    test('a requested displayCurrency sends the parameter and hits the converting route',
        () async {
      final api = FakeApiClient(jsonBody: {
        'currency': 'INR',
        'active_mrr_cents': 4150000,
        'rate_date': '2026-12-24',
        'source': 'ecb',
      });
      final service = MetricsService(api);

      final result = await service.fetchMetrics('app1', displayCurrency: 'INR');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/metrics/latest',
          reason:
              'ONLY GetLatestMetrics (bound to /metrics/latest) honours display_currency — '
              '/metrics (GetMetricsByPeriod) silently ignores it, which this test pins so '
              'that trap can never recur unnoticed');
      expect(query!['display_currency'], 'INR');
      expect(result.rateDate, '2026-12-24');
      expect(result.source, 'ecb');
    });

    test('a 503 (rate unavailable) propagates as a DioException, not a zeroed result',
        () async {
      final api = FakeApiClient(
        statusCode: 503,
        jsonBody: {'error': 'exchange rate unavailable'},
      );
      final service = MetricsService(api);

      await expectLater(
        service.fetchMetrics('app1', displayCurrency: 'INR'),
        throwsA(isA<DioException>()
            .having((e) => e.response?.statusCode, 'statusCode', 503)),
      );
    });

    test('a non-503 failure still degrades to a zeroed dashboard (existing resilience)',
        () async {
      final api = FakeApiClient(statusCode: 500, jsonBody: {'error': 'boom'});
      final service = MetricsService(api);

      final result = await service.fetchMetrics('app1');
      expect(result.mrrCents, 0);
    });
  });
}
