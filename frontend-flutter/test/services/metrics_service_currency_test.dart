import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';

import '../helpers/fake_api_client.dart';

void main() {
  group('DashboardMetrics.fromJson — currency basis', () {
    test('parses rate_date/source from the top level (GetMetricsByPeriod shape)', () {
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
      expect(path, '/api/v1/apps/app1/metrics');
      expect(query, isNotNull);
      expect(query!.containsKey('display_currency'), isFalse,
          reason: 'native must omit the parameter entirely, not send it empty');
      expect(query['start'], '2026-12-01');
      expect(query['end'], '2026-12-25');
    });

    test('a requested displayCurrency sends the parameter to the SAME /metrics route, '
        'alongside the actual date range', () async {
      final api = FakeApiClient(jsonBody: {
        'currency': 'INR',
        'active_mrr_cents': 4150000,
        'rate_date': '2026-12-24',
        'source': 'ecb',
      });
      final service = MetricsService(api);

      final result = await service.fetchMetrics('app1',
          from: DateTime(2026, 11, 1),
          to: DateTime(2026, 11, 30),
          displayCurrency: 'INR');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/metrics',
          reason: 'GetMetricsByPeriod itself now honours display_currency (fix round 1) — '
              'a non-native request must not route anywhere else, and must still carry '
              'the requested date range rather than losing it');
      expect(query!['display_currency'], 'INR');
      expect(query['start'], '2026-11-01');
      expect(query['end'], '2026-11-30');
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
