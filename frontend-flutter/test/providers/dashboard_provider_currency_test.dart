import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/analytics_model.dart';
import 'package:ledgerguard_flutter/providers/dashboard_provider.dart';
import 'package:ledgerguard_flutter/providers/settings_provider.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';

/// Records the displayCurrency each fetchMetrics call received and answers
/// with a canned result, or throws [failure] when set. Overrides exactly the
/// methods DashboardProvider.loadMetrics calls — trend/forecast are no-ops so
/// a full load doesn't need them stubbed.
class _FakeMetricsService extends MetricsService {
  _FakeMetricsService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));

  DashboardMetrics? result;
  Object? failure;
  final List<String> displayCurrenciesRequested = [];

  @override
  Future<DashboardMetrics> fetchMetrics(String appId,
      {DateTime? from,
      DateTime? to,
      String displayCurrency = '',
      CancelToken? cancelToken}) async {
    displayCurrenciesRequested.add(displayCurrency);
    if (failure != null) throw failure!;
    return result ??
        DashboardMetrics(
          mrrCents: 100000,
          renewalRate: 0,
          revenueAtRiskCents: 0,
          usageRevenueCents: 0,
          riskDistribution:
              const RiskDistribution(safe: 0, oneCycle: 0, twoCycle: 0, churned: 0),
          revenueMix:
              const RevenueMix(recurringCents: 0, usageCents: 0, oneTimeCents: 0),
          mrrTrend: const [],
        );
  }

  @override
  Future<List<MrrSnapshot>> fetchMrrTrend(String appId,
          {int months = 12,
          String granularity = 'weekly',
          CancelToken? cancelToken}) async =>
      const [];

  @override
  Future<(ForecastResult?, String?)> fetchForecast(String appId,
          {int months = 12, String model = 'linear', CancelToken? cancelToken}) async =>
      (null, null);
}

void main() {
  group('DashboardProvider — currency preference scoping', () {
    test('native preference: fetchMetrics is called with displayCurrency=""', () async {
      final service = _FakeMetricsService();
      final settings = SettingsProvider(); // default currency is '' (native)
      final provider = DashboardProvider(service, null, settings);

      await provider.loadMetrics('app1');

      expect(service.displayCurrenciesRequested.single, isEmpty);
    });

    test('INR preference: fetchMetrics gets displayCurrency="INR" regardless of the range chip',
        () async {
      final service = _FakeMetricsService(
        result: DashboardMetrics(
          mrrCents: 4150000,
          renewalRate: 0,
          revenueAtRiskCents: 0,
          usageRevenueCents: 0,
          riskDistribution:
              const RiskDistribution(safe: 0, oneCycle: 0, twoCycle: 0, churned: 0),
          revenueMix:
              const RevenueMix(recurringCents: 0, usageCents: 0, oneTimeCents: 0),
          mrrTrend: const [],
          rateDate: '2026-12-24',
          source: 'ecb',
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = DashboardProvider(service, null, settings);
      // GetLatestMetrics (the only metrics route honouring display_currency)
      // ignores any date range and always answers "this month" — the
      // selected chip must not block the preference being sent.
      provider.setTimeRange(DashboardTimeRange.lastMonth);

      await provider.loadMetrics('app1', refreshTrendForecast: false);

      expect(service.displayCurrenciesRequested.last, 'INR');
      expect(provider.rateDate, '2026-12-24');
      expect(provider.isCurrencyConversionPeriodFixed, isTrue,
          reason: 'drives the "this month, independent of the chip" note');
    });

    test('native preference: isCurrencyConversionPeriodFixed is false', () async {
      final service = _FakeMetricsService();
      final settings = SettingsProvider();
      final provider = DashboardProvider(service, null, settings);

      await provider.loadMetrics('app1');

      expect(provider.isCurrencyConversionPeriodFixed, isFalse);
      expect(provider.rateDate, isEmpty);
    });

    test('changing the Settings currency reloads the dashboard automatically', () async {
      final service = _FakeMetricsService();
      final settings = SettingsProvider();
      final provider = DashboardProvider(service, null, settings);
      provider.setSelectedApp('app1');
      await Future<void>.delayed(Duration.zero); // let the initial load settle

      final callsBefore = service.displayCurrenciesRequested.length;
      settings.setCurrency('USD');
      await Future<void>.delayed(Duration.zero);

      expect(service.displayCurrenciesRequested.length, greaterThan(callsBefore),
          reason: 'a changed preference must refresh the screen without a restart');
      expect(service.displayCurrenciesRequested.last, 'USD');
    });

    test('a 503 surfaces as isServiceUnavailable, with the stale/previous metrics cleared out of reach',
        () async {
      final service = _FakeMetricsService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/x'),
          response: Response(
              requestOptions: RequestOptions(path: '/x'), statusCode: 503),
          type: DioExceptionType.badResponse,
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = DashboardProvider(service, null, settings);

      await provider.loadMetrics('app1');

      expect(provider.isServiceUnavailable, isTrue);
      // No converted (or native) figure should be trusted: mrrCents falls
      // back to 0 because _metrics was never assigned on failure.
      expect(provider.mrrCents, 0);
      expect(provider.rateDate, isEmpty);
    });
  });
}
