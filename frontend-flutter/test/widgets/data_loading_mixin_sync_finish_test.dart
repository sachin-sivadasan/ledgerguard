import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/core/mixins/data_loading_mixin.dart';
import 'package:ledgerguard_flutter/core/navigation/navigation_refresh_notifier.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';

// F48: a sync finishing must auto-reload the screen that was watching it.
// `_onSyncStatusChanged` used to force that reload by setting
// `_lastLoadedAt = null` — but `_evaluateAndLoad`'s `isStale` check requires
// `_lastLoadedAt != null` to be TRUE, so nulling it made `isStale` false, not
// true, and the reload guard could never fire from that path. Pull-to-refresh
// and retryLoad (which null BOTH `_lastLoadedAppId` and `_lastLoadedAt`,
// making `_lastLoadedAppId == null` the true condition) masked this — only
// the sync-finish path was broken.

class _FakeAppService extends AppService {
  _FakeAppService(this._apps) : super(ApiClient(baseUrl: 'http://localhost'));
  final List<ShopifyApp> _apps;
  @override
  Future<List<ShopifyApp>> fetchApps() async => _apps;
  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

/// A sync status service whose active-job list is swapped mid-test to
/// simulate a sync starting then finishing.
class _ScriptedSyncStatusService extends SyncStatusService {
  _ScriptedSyncStatusService() : super(ApiClient(baseUrl: 'http://localhost'));

  List<SyncJob> jobsToReturn = const [];

  @override
  Future<List<SyncJob>> getRecentSyncJobs(String appUuid) async => jobsToReturn;
}

SyncJob _processingJob() => SyncJob.fromJson({
      'id': 'j1',
      'app_id': 'app1',
      'status': 'processing',
      'job_type': 'full_sync',
      'created_at': DateTime(2026, 1, 1).toIso8601String(),
    });

class _LoaderScreen extends StatefulWidget {
  const _LoaderScreen({required this.onLoad});
  final void Function(String appId) onLoad;

  @override
  State<_LoaderScreen> createState() => _LoaderScreenState();
}

class _LoaderScreenState extends State<_LoaderScreen> with DataLoadingMixin {
  @override
  void loadData(String appId) => widget.onLoad(appId);

  @override
  Widget build(BuildContext context) => const SizedBox.shrink();
}

ShopifyApp _app() => ShopifyApp.fromJson({
      'uuid': 'app1',
      'id': 'app1',
      'name': 'Real App',
      'is_demo': false,
    });

void main() {
  testWidgets('a sync finishing triggers an immediate reload, not just a staleness timeout', (tester) async {
    final appsProvider = AppsProvider(_FakeAppService([_app()]));
    await appsProvider.loadApps();
    final syncService = _ScriptedSyncStatusService();
    final syncProvider = SyncStatusProvider(syncService);
    addTearDown(syncProvider.stopWatching);

    var loadCount = 0;
    final loadedAppIds = <String>[];

    await tester.pumpWidget(
      MultiProvider(
        providers: [
          ChangeNotifierProvider<AppsProvider>.value(value: appsProvider),
          ChangeNotifierProvider<SyncStatusProvider>.value(value: syncProvider),
          ChangeNotifierProvider<NavigationRefreshNotifier>(
            create: (_) => NavigationRefreshNotifier(),
          ),
        ],
        child: MaterialApp(
          home: _LoaderScreen(onLoad: (appId) {
            loadCount++;
            loadedAppIds.add(appId);
          }),
        ),
      ),
    );
    await tester.pump();
    await tester.pump();

    expect(loadCount, 1, reason: 'the first load (app selected) must happen');
    expect(loadedAppIds.last, 'app1');

    // Sync starts.
    syncService.jobsToReturn = [_processingJob()];
    syncProvider.startWatching(['app1']);
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump(const Duration(milliseconds: 5));
    expect(syncProvider.getState('app1').isSyncing, isTrue);
    expect(loadCount, 1, reason: 'starting a sync must not itself reload');

    // Sync finishes (no more active jobs).
    syncService.jobsToReturn = const [];
    syncProvider.startWatching(['app1']);
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump(const Duration(milliseconds: 5));
    await tester.pump();

    expect(syncProvider.getState('app1').isSyncing, isFalse);
    expect(loadCount, 2,
        reason: 'the sync-finish transition must force an immediate reload '
            '(F48) — it must not need the 2-minute staleness window');

    syncProvider.stopWatching();
  });
}
