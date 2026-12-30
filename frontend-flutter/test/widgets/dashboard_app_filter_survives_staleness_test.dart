import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/core/navigation/navigation_refresh_notifier.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/analytics_model.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/dashboard_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/screens/dashboard/dashboard_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';
import 'package:ledgerguard_flutter/providers/earnings_provider.dart';
import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/services/earnings_service.dart';
import 'package:ledgerguard_flutter/services/mixpanel_service.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';

// F50: the Dashboard's app chip writes DashboardProvider.setSelectedApp,
// while DataLoadingMixin's reload gate reads AppsProvider.selectedAppId. A
// staleness or sync-finish reload used to call loadData(globalAppId) ->
// dp.setSelectedApp(globalAppId) unconditionally, silently reverting a
// developer's chip pick back to the globally selected app. This pins that a
// non-app-switch reload (modelled here by calling the screen's own loadData
// override directly, the same thing DataLoadingMixin invokes on a staleness
// tick or a sync-finish reload) leaves a user's chip override alone.

class _FakeAppService extends AppService {
  _FakeAppService(this._apps) : super(ApiClient(baseUrl: 'http://localhost'));
  final List<ShopifyApp> _apps;
  @override
  Future<List<ShopifyApp>> fetchApps() async => _apps;
  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

/// A sync status service whose active-job list is swapped mid-test, so the
/// test can drive a real syncing -> finished transition through
/// SyncStatusProvider — the same transition DataLoadingMixin's
/// `_onSyncStatusChanged` reacts to.
class _ScriptedSyncStatusService extends SyncStatusService {
  _ScriptedSyncStatusService() : super(ApiClient(baseUrl: 'http://localhost'));
  List<SyncJob> jobsToReturn = const [];

  @override
  Future<List<SyncJob>> getRecentSyncJobs(String appUuid) async => jobsToReturn;
}

SyncJob _processingJob(String appId) => SyncJob.fromJson({
      'id': 'j1',
      'app_id': appId,
      'status': 'processing',
      'job_type': 'full_sync',
      'created_at': DateTime(2026, 1, 1).toIso8601String(),
    });

/// Tracks which appId each fetch happened for.
class _TrackingMetricsService extends MetricsService {
  _TrackingMetricsService() : super(ApiClient(baseUrl: 'http://localhost'));
  final List<String> fetchedForAppId = [];

  @override
  Future<DashboardMetrics> fetchMetrics(String appId,
      {DateTime? from, DateTime? to, String displayCurrency = '', CancelToken? cancelToken}) async {
    fetchedForAppId.add(appId);
    return DashboardMetrics(
      mrrCents: 100,
      renewalRate: 0,
      revenueAtRiskCents: 0,
      usageRevenueCents: 0,
      riskDistribution: RiskDistribution(safe: 0, oneCycle: 0, twoCycle: 0, churned: 0),
      revenueMix: RevenueMix(recurringCents: 0, usageCents: 0, oneTimeCents: 0),
      mrrTrend: const [],
    );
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

ShopifyApp _app(String id, String name) =>
    ShopifyApp.fromJson({'uuid': id, 'id': id, 'name': name, 'is_demo': false});

void main() {
  testWidgets('a staleness/sync-finish reload refreshes the chip-selected app instead of reverting to the global one', (tester) async {
    final appsProvider = AppsProvider(_FakeAppService([_app('app1', 'App One'), _app('app2', 'App Two')]));
    await appsProvider.loadApps();
    expect(appsProvider.selectedAppId, 'app1', reason: 'global selection defaults to the first app');

    final metrics = _TrackingMetricsService();
    final dashboardProvider = DashboardProvider(metrics);
    final syncService = _ScriptedSyncStatusService();
    final syncProvider = SyncStatusProvider(syncService);
    addTearDown(syncProvider.stopWatching);

    await tester.pumpWidget(
      MultiProvider(
        providers: [
          ChangeNotifierProvider<AppsProvider>.value(value: appsProvider),
          ChangeNotifierProvider<DashboardProvider>.value(value: dashboardProvider),
          ChangeNotifierProvider<SyncStatusProvider>.value(value: syncProvider),
          ChangeNotifierProvider<NavigationRefreshNotifier>(create: (_) => NavigationRefreshNotifier()),
          ChangeNotifierProvider<OrganizationProvider>(
            create: (_) => OrganizationProvider(
                OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          ChangeNotifierProvider<EarningsProvider>(
            create: (_) =>
                EarningsProvider(EarningsService(ApiClient(baseUrl: 'http://localhost'))),
          ),
          Provider<MixpanelService>(create: (_) => MixpanelService()),
        ],
        child: const MaterialApp(home: Scaffold(body: DashboardScreen())),
      ),
    );
    await tester.pump();
    await tester.pump();

    expect(dashboardProvider.selectedAppId, 'app1',
        reason: 'the first (app-switch) load must follow the global selection');
    expect(metrics.fetchedForAppId, ['app1']);

    // The user picks a DIFFERENT app via the Dashboard's own chip — this is
    // exactly what dashboard_screen.dart's PopupMenuButton.onSelected does
    // (dp.setSelectedApp), independent of AppsProvider.
    dashboardProvider.setSelectedApp('app2');
    await tester.pump();
    expect(dashboardProvider.selectedAppId, 'app2');
    expect(metrics.fetchedForAppId, ['app1', 'app2']);

    // Now drive a real sync-finish reload the way it actually happens: a
    // sync starts and finishes for the GLOBALLY selected app (app1) — this
    // is exactly the transition DataLoadingMixin's `_onSyncStatusChanged`
    // reacts to, which calls loadData('app1') without the app having
    // actually changed.
    syncService.jobsToReturn = [_processingJob('app1')];
    syncProvider.startWatching(['app1']);
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump(const Duration(milliseconds: 5));
    expect(syncProvider.getState('app1').isSyncing, isTrue);

    syncService.jobsToReturn = const [];
    syncProvider.startWatching(['app1']);
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump();

    expect(dashboardProvider.selectedAppId, 'app2',
        reason: 'a sync-finish reload must not revert the chip pick back '
            'to the global app (F50)');
    expect(metrics.fetchedForAppId, ['app1', 'app2', 'app2'],
        reason: 'it should still refresh whatever is currently shown (app2)');

    syncProvider.stopWatching();
  });
}
