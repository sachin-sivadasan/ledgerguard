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
import 'package:ledgerguard_flutter/providers/earnings_report_provider.dart';
import 'package:ledgerguard_flutter/providers/mrr_report_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/screens/dashboard/dashboard_screen.dart';
import 'package:ledgerguard_flutter/screens/reports/earnings_charges_screen.dart';
import 'package:ledgerguard_flutter/screens/reports/earnings_report_screen.dart';
import 'package:ledgerguard_flutter/screens/reports/mrr_report_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/earnings_report_service.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';
import 'package:ledgerguard_flutter/services/mixpanel_service.dart';
import 'package:ledgerguard_flutter/services/mrr_report_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';
import 'package:ledgerguard_flutter/widgets/lg_service_unavailable.dart';

/// Finding I3: deleting the `isServiceUnavailable` gate AND the whole
/// "Converted at the rate of" block left all existing tests green — the
/// screen-level requirements that are supposed to stop a rate failure (or a
/// silently-native conversion) from reaching the user had zero coverage.
/// These tests pump the REAL screens (not a hand-built imitation of them),
/// with a provider stub and no router, following the established pattern in
/// test/widgets/lg_page_demo_banner_test.dart.

DioException _serviceUnavailable() => DioException(
      requestOptions: RequestOptions(path: '/x'),
      response: Response(requestOptions: RequestOptions(path: '/x'), statusCode: 503),
      type: DioExceptionType.badResponse,
    );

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
  _FakeMetricsService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));
  DashboardMetrics? result;
  Object? failure;

  @override
  Future<DashboardMetrics> fetchMetrics(String appId,
      {DateTime? from, DateTime? to, String displayCurrency = '', CancelToken? cancelToken}) async {
    if (failure != null) throw failure!;
    return result!;
  }

  @override
  Future<List<MrrSnapshot>> fetchMrrTrend(String appId,
          {int months = 12, String granularity = 'weekly', CancelToken? cancelToken}) async =>
      const [];

  @override
  Future<(ForecastResult?, String?)> fetchForecast(String appId,
          {int months = 12, String model = 'linear', CancelToken? cancelToken}) async =>
      (null, null);
}

class _FakeMrrReportService extends MrrReportService {
  _FakeMrrReportService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));
  MrrReport? result;
  Object? failure;

  @override
  Future<MrrReport> fetchReport(String appId,
      {String? from, String? to, String displayCurrency = '', CancelToken? cancelToken}) async {
    if (failure != null) throw failure!;
    return result!;
  }
}

class _FakeEarningsReportService extends EarningsReportService {
  _FakeEarningsReportService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));
  EarningsReport? result;
  Object? failure;

  @override
  Future<EarningsReport> fetchReport(String appId,
      {String? from,
      String? to,
      int? limit,
      int? offset,
      String displayCurrency = '',
      CancelToken? cancelToken}) async {
    if (failure != null) throw failure!;
    return result!;
  }
}

/// No '$', '₹', or any other common currency glyph anywhere in the rendered
/// tree -- the failure mode I3 guards is a rate failure rendering SOME money
/// figure (native or converted) instead of the unavailable state.
void _expectNoCurrencySymbolAnywhere(WidgetTester tester) {
  final texts = tester.widgetList<Text>(find.byType(Text));
  for (final t in texts) {
    final s = t.data ?? '';
    for (final symbol in [r'$', '₹', '€', '£']) {
      expect(s.contains(symbol), isFalse,
          reason: 'found currency symbol "$symbol" in rendered text: "$s"');
    }
  }
}

bool _anyTextContains(WidgetTester tester, String needle) {
  final texts = tester.widgetList<Text>(find.byType(Text));
  return texts.any((t) => (t.data ?? '').contains(needle));
}

void main() {
  group('DashboardScreen — currency conversion screen gate', () {
    testWidgets('a 503 shows LgServiceUnavailable and no money figures at all',
        (tester) async {
      final apps = await _loadedApps();
      final metricsService = _FakeMetricsService(failure: _serviceUnavailable());

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<DashboardProvider>(
              create: (_) => DashboardProvider(metricsService)),
          Provider<MixpanelService>.value(value: MixpanelService()),
        ],
        child: const MaterialApp(home: Scaffold(body: DashboardScreen())),
      ));
      await tester.pumpAndSettle();

      expect(find.byType(LgServiceUnavailable), findsOneWidget);
      _expectNoCurrencySymbolAnywhere(tester);
    });

    testWidgets('a converted response shows the "Converted at the rate of" line',
        (tester) async {
      final apps = await _loadedApps();
      final metricsService = _FakeMetricsService(
        result: DashboardMetrics(
          currency: 'INR',
          mrrCents: 415000,
          renewalRate: 0,
          revenueAtRiskCents: 0,
          usageRevenueCents: 0,
          riskDistribution:
              const RiskDistribution(safe: 0, oneCycle: 0, twoCycle: 0, churned: 0),
          revenueMix: const RevenueMix(recurringCents: 0, usageCents: 0, oneTimeCents: 0),
          mrrTrend: const [],
          rateDate: '2026-12-24',
          source: 'ecb',
        ),
      );

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<DashboardProvider>(
              create: (_) => DashboardProvider(metricsService)),
          Provider<MixpanelService>.value(value: MixpanelService()),
        ],
        child: const MaterialApp(home: Scaffold(body: DashboardScreen())),
      ));
      await tester.pumpAndSettle();

      expect(_anyTextContains(tester, 'Converted at the rate of 24 Dec 2026'), isTrue,
          reason: 'the dashboard must say a conversion happened, not just show a different number');
    });
  });

  group('MrrReportScreen — currency conversion screen gate', () {
    testWidgets('a 503 shows LgServiceUnavailable and no money figures at all',
        (tester) async {
      final apps = await _loadedApps();
      final service = _FakeMrrReportService(failure: _serviceUnavailable());

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<MrrReportProvider>(
              create: (_) => MrrReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: MrrReportScreen())),
      ));
      await tester.pumpAndSettle();

      expect(find.byType(LgServiceUnavailable), findsOneWidget);
      _expectNoCurrencySymbolAnywhere(tester);
    });

    testWidgets('a converted response shows the "Converted at the rate of" line',
        (tester) async {
      final apps = await _loadedApps();
      final service = _FakeMrrReportService(
        result: MrrReport(
          currency: 'INR',
          mrrCents: 415000,
          momChangePct: 0,
          newMrrCents: 0,
          churnedMrrCents: 0,
          trend: const [],
          plans: const [],
          rateDate: '2026-12-24',
          source: 'ecb',
        ),
      );

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<MrrReportProvider>(
              create: (_) => MrrReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: MrrReportScreen())),
      ));
      await tester.pumpAndSettle();

      expect(_anyTextContains(tester, 'Converted at the rate of 24 Dec 2026'), isTrue);
    });
  });

  group('EarningsReportScreen — currency conversion screen gate', () {
    testWidgets('a 503 shows LgServiceUnavailable and no money figures at all',
        (tester) async {
      final apps = await _loadedApps();
      final service = _FakeEarningsReportService(failure: _serviceUnavailable());

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<EarningsReportProvider>(
              create: (_) => EarningsReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: EarningsReportScreen())),
      ));
      await tester.pumpAndSettle();

      expect(find.byType(LgServiceUnavailable), findsOneWidget);
      _expectNoCurrencySymbolAnywhere(tester);
    });

    testWidgets('a converted response shows a "Converted" line and the per-charge Rate Date column',
        (tester) async {
      final apps = await _loadedApps();
      final service = _FakeEarningsReportService(
        result: EarningsReport(
          currency: 'INR',
          netEarningsCents: 100,
          pendingCents: 0,
          availableCents: 0,
          paidOutCents: 0,
          charges: [
            EarningsCharge(
              date: DateTime(2026, 12, 24),
              domain: 'x.myshopify.com',
              shopName: 'X',
              grossCents: 10,
              netCents: 8,
              status: 'available',
              availableDate: null,
              rateDate: '2026-12-24',
            ),
          ],
          chargesTotal: 1,
          source: 'ecb',
        ),
      );

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<EarningsReportProvider>(
              create: (_) => EarningsReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: EarningsReportScreen())),
      ));
      await tester.pumpAndSettle();

      expect(_anyTextContains(tester, 'Converted'), isTrue,
          reason: 'earnings has no single top-level rate_date, but must still say a '
              'conversion happened');
      expect(find.text('RATE DATE'), findsOneWidget,
          reason: 'the per-charge basis column must appear once a conversion happened');
    });
  });

  group('EarningsChargesScreen — I1: the detail page gets the Rate Date column too', () {
    testWidgets('a converted response shows the per-charge RATE DATE column',
        (tester) async {
      final apps = await _loadedApps();
      final service = _FakeEarningsReportService(
        result: EarningsReport(
          currency: 'INR',
          netEarningsCents: 100,
          pendingCents: 0,
          availableCents: 0,
          paidOutCents: 0,
          charges: [
            EarningsCharge(
              date: DateTime(2026, 12, 24),
              domain: 'x.myshopify.com',
              shopName: 'X',
              grossCents: 10,
              netCents: 8,
              status: 'available',
              availableDate: null,
              rateDate: '2026-12-24',
            ),
          ],
          chargesTotal: 1,
          source: 'ecb',
        ),
      );

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<EarningsReportProvider>(
              create: (_) => EarningsReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: EarningsChargesScreen())),
      ));
      await tester.pumpAndSettle();

      expect(find.text('RATE DATE'), findsOneWidget,
          reason: 'the Charges detail page is the one screen users open to read EVERY '
              'charge -- the report preview having the column is not enough');
      expect(find.text('2026-12-24'), findsOneWidget);
    });

    testWidgets('a native response shows no RATE DATE column', (tester) async {
      final apps = await _loadedApps();
      final service = _FakeEarningsReportService(
        result: EarningsReport(
          currency: 'USD',
          netEarningsCents: 100,
          pendingCents: 0,
          availableCents: 0,
          paidOutCents: 0,
          charges: [
            EarningsCharge(
              date: DateTime(2026, 12, 24),
              domain: 'x.myshopify.com',
              shopName: 'X',
              grossCents: 10,
              netCents: 8,
              status: 'available',
              availableDate: null,
            ),
          ],
          chargesTotal: 1,
        ),
      );

      await tester.pumpWidget(MultiProvider(
        providers: [
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<AppsProvider>.value(value: apps),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
              create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<SyncStatusProvider>(
              create: (_) => SyncStatusProvider(_FakeSyncStatusService())),
          ChangeNotifierProvider<EarningsReportProvider>(
              create: (_) => EarningsReportProvider(service)),
        ],
        child: const MaterialApp(home: Scaffold(body: EarningsChargesScreen())),
      ));
      await tester.pumpAndSettle();

      expect(find.text('RATE DATE'), findsNothing);
    });
  });
}
