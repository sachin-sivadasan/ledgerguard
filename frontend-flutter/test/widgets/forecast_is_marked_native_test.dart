import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';

import 'package:ledgerguard_flutter/core/navigation/navigation_refresh_notifier.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/analytics_model.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/dashboard_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/screens/dashboard/dashboard_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';
import 'package:ledgerguard_flutter/services/mixpanel_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';

/// Finding C3. The forecast card formatted its figures with the DASHBOARD's
/// currency, but the forecast endpoint is deliberately excluded from
/// conversion (ADR-067 section 7 — fed converted figures it extrapolates FX
/// drift as revenue growth). So with INR selected, a native-USD forecast
/// rendered as ₹. The MRR trend chart below it has the same shape:
/// unconverted data sitting under converted headline cards.
///
/// The fix MARKS them native rather than hiding them, because a display
/// preference must not change which data you can see — the same rule that
/// rejected routing the dashboard to /metrics/latest when converting. These
/// tests pump the REAL screen.

class _FakeAppService extends AppService {
  _FakeAppService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => [
    ShopifyApp.fromJson({
      'uuid': 'app-1',
      'id': 'app-1',
      'name': 'Real App',
      'is_demo': false,
    }),
  ];
}

class _FakeSyncStatusService extends SyncStatusService {
  _FakeSyncStatusService() : super(ApiClient(baseUrl: 'http://localhost'));
}

Future<AppsProvider> _loadedApps() async {
  final provider = AppsProvider(_FakeAppService());
  await provider.loadApps();
  return provider;
}

class _FakeMetricsService extends MetricsService {
  _FakeMetricsService({required this.metrics, required this.forecast})
    : super(ApiClient(baseUrl: 'http://localhost:1'));

  final DashboardMetrics metrics;
  final ForecastResult forecast;

  @override
  Future<DashboardMetrics> fetchMetrics(
    String appId, {
    DateTime? from,
    DateTime? to,
    String displayCurrency = '',
    CancelToken? cancelToken,
  }) async => metrics;

  @override
  Future<List<MrrSnapshot>> fetchMrrTrend(
    String appId, {
    int months = 12,
    String granularity = 'weekly',
    CancelToken? cancelToken,
  }) async => const [];

  @override
  Future<(ForecastResult?, String?)> fetchForecast(
    String appId, {
    int months = 12,
    String model = 'linear',
    CancelToken? cancelToken,
  }) async => (forecast, null);
}

/// A dashboard whose KPI figures were converted to [displayCurrency], beside
/// a forecast that was NOT converted and is still in [nativeCurrency].
DashboardMetrics _metrics({
  required String displayCurrency,
  required String rateDate,
}) => DashboardMetrics(
  currency: displayCurrency,
  // Deliberately far from the forecast's 5,000 / 4,500 / 5,500 so a
  // text match for a forecast figure cannot accidentally pick up a KPI.
  mrrCents: 98700000,
  renewalRate: 0,
  revenueAtRiskCents: 0,
  usageRevenueCents: 0,
  riskDistribution: const RiskDistribution(
    safe: 0,
    oneCycle: 0,
    twoCycle: 0,
    churned: 0,
  ),
  revenueMix: const RevenueMix(
    recurringCents: 0,
    usageCents: 0,
    oneTimeCents: 0,
  ),
  mrrTrend: const [],
  rateDate: rateDate,
  source: rateDate.isEmpty ? '' : 'ecb',
);

ForecastResult _forecast(String nativeCurrency) => ForecastResult(
  model: 'linear',
  dataPointsUsed: 120,
  currency: nativeCurrency,
  points: [
    ForecastPoint(
      date: DateTime.utc(2027, 1, 1),
      expected: 500000,
      optimistic: 550000,
      pessimistic: 450000,
    ),
  ],
);

Future<void> _pump(WidgetTester tester, MetricsService service) async {
  final apps = await _loadedApps();
  await tester.pumpWidget(
    MultiProvider(
      providers: [
        ChangeNotifierProvider<OrganizationProvider>(
          create: (_) => OrganizationProvider(
              OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
        ),
        ChangeNotifierProvider<AppsProvider>.value(value: apps),
        ChangeNotifierProvider<NavigationRefreshNotifier>(
          create: (_) => NavigationRefreshNotifier(),
        ),
        ChangeNotifierProvider<SyncStatusProvider>(
          create: (_) => SyncStatusProvider(_FakeSyncStatusService()),
        ),
        ChangeNotifierProvider<DashboardProvider>(
          create: (_) => DashboardProvider(service),
        ),
        Provider<MixpanelService>.value(value: MixpanelService()),
      ],
      child: const MaterialApp(home: Scaffold(body: DashboardScreen())),
    ),
  );
  await tester.pumpAndSettle();
}

/// Walks the whole rendered Element tree, not a hand-picked finder.
List<String> _allText(WidgetTester tester) => tester
    .widgetList<Text>(find.byType(Text))
    .map((t) => t.data ?? '')
    .toList();

bool _anyTextContains(WidgetTester tester, String needle) =>
    _allText(tester).any((s) => s.contains(needle));

void main() {
  group('DashboardScreen — unconverted surfaces are marked native', () {
    testWidgets(
      'with INR selected, the forecast renders in its OWN currency and never as ₹',
      (tester) async {
        await _pump(
          tester,
          _FakeMetricsService(
            metrics: _metrics(displayCurrency: 'INR', rateDate: '2026-12-24'),
            forecast: _forecast('USD'),
          ),
        );

        // The KPI figures really were converted -- otherwise this test proves
        // nothing about the forecast being different from them.
        expect(
          _anyTextContains(tester, 'Converted at the rate of'),
          isTrue,
          reason: 'fixture broken: the dashboard is not in a converted state',
        );

        // The forecast's own figures carry a dollar sign, never a rupee one.
        final forecastTexts = _allText(
          tester,
        ).where((s) => s == r'$5,000' || s.startsWith('Range:')).toList();
        expect(
          forecastTexts,
          isNotEmpty,
          reason: 'the forecast card rendered no figures at all',
        );
        for (final s in forecastTexts) {
          expect(
            s.contains('₹'),
            isFalse,
            reason: 'a native-USD forecast figure was rendered as rupees: "$s"',
          );
        }
      },
    );

    testWidgets('and both unconverted cards say so', (tester) async {
      await _pump(
        tester,
        _FakeMetricsService(
          metrics: _metrics(displayCurrency: 'INR', rateDate: '2026-12-24'),
          forecast: _forecast('USD'),
        ),
      );

      expect(
        _anyTextContains(tester, kNotConvertedNote),
        isTrue,
        reason: 'the forecast card must say it is not converted',
      );
      expect(
        _anyTextContains(tester, 'Forecast (Next Month) — native'),
        isTrue,
        reason: 'the forecast card title must mark itself native',
      );
      expect(
        _anyTextContains(tester, 'MRR Trend (12 months) — native'),
        isTrue,
        reason:
            'the MRR trend plots unconverted data and must mark itself native',
      );
    });

    testWidgets(
      'natively, nothing is marked — there is nothing to distinguish',
      (tester) async {
        await _pump(
          tester,
          _FakeMetricsService(
            metrics: _metrics(displayCurrency: 'USD', rateDate: ''),
            forecast: _forecast('USD'),
          ),
        );

        expect(
          _anyTextContains(tester, kNotConvertedNote),
          isFalse,
          reason: 'nothing was converted, so nothing needs a native marker',
        );
        expect(
          _anyTextContains(tester, '— native'),
          isFalse,
          reason: 'nothing was converted, so no title should be qualified',
        );
        expect(
          _anyTextContains(tester, 'Forecast (Next Month)'),
          isTrue,
          reason: 'the forecast card is still there',
        );
      },
    );
  });
}
