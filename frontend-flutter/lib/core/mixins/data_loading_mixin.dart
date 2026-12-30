import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import '../../providers/apps_provider.dart';
import '../../providers/sync_status_provider.dart';
import '../navigation/navigation_refresh_notifier.dart';

/// Mixin that replaces the `_wasDemoMode` and `hasAttemptedLoad` patterns
/// with a single listener-based approach for data loading.
///
/// Detects demo->live transitions, app switches, initial loads,
/// staleness (>2 min since last load), and sync completion via listeners.
mixin DataLoadingMixin<T extends StatefulWidget> on State<T> {
  bool? _lastKnownDemoMode;
  String? _lastLoadedAppId;
  DateTime? _lastLoadedAt;
  bool _wasSyncing = false;
  bool _forceReload = false;
  bool _lastLoadWasAppSwitch = true;
  static const _staleDuration = Duration(minutes: 2);

  /// Subclasses implement this to perform their data load.
  void loadData(String appId);

  /// True when the most recent (or about-to-happen) [loadData] call follows
  /// the globally selected app actually changing — including the first load
  /// and a demo->live transition — rather than the periodic staleness check
  /// or a sync finishing.
  ///
  /// A screen that keeps its own, divergent notion of "selected app" (the
  /// Dashboard's chip, which also offers an "All Apps" view [AppsProvider]
  /// has no concept of) reads this from [loadData] to decide whether to
  /// follow the global switch or just refresh what it is already showing.
  /// Without it, a staleness or sync-finish reload looks identical to a real
  /// app switch and silently reverts that screen's own selection back to the
  /// global app (F50).
  @protected
  bool get lastLoadWasAppSwitch => _lastLoadWasAppSwitch;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        context.read<AppsProvider>().addListener(_onAppsChanged);
        context.read<NavigationRefreshNotifier>().addListener(_onNavigationRefresh);
        context.read<SyncStatusProvider>().addListener(_onSyncStatusChanged);
        _evaluateAndLoad();
      }
    });
  }

  @override
  void dispose() {
    try {
      context.read<AppsProvider>().removeListener(_onAppsChanged);
    } catch (_) {
      // Provider may already be disposed during app shutdown.
    }
    try {
      context.read<NavigationRefreshNotifier>().removeListener(_onNavigationRefresh);
    } catch (_) {}
    try {
      context.read<SyncStatusProvider>().removeListener(_onSyncStatusChanged);
    } catch (_) {}
    super.dispose();
  }

  void _onAppsChanged() {
    if (mounted) _evaluateAndLoad();
  }

  void _onNavigationRefresh() {
    if (mounted) _evaluateAndLoad();
  }

  void _onSyncStatusChanged() {
    if (!mounted) return;
    final syncProvider = context.read<SyncStatusProvider>();
    final currentAppId = _lastLoadedAppId ?? '';
    final currentState = syncProvider.getState(currentAppId);

    // Auto-reload when sync transitions from syncing -> done. This must force
    // a reload without looking like a fresh app selection (F48): nulling
    // _lastLoadedAppId here previously made `_lastLoadedAppId == null` true,
    // which also marks the reload as an app switch (see
    // [lastLoadWasAppSwitch]) and would itself have reintroduced F50 for any
    // screen with a local override. _forceReload is a dedicated signal for
    // exactly that case.
    if (!currentState.isSyncing && _wasSyncing) {
      _forceReload = true;
      _evaluateAndLoad();
    }
    _wasSyncing = currentState.isSyncing;
  }

  void _evaluateAndLoad() {
    final appsProvider = context.read<AppsProvider>();
    final isDemoMode = appsProvider.demoMode;
    final currentAppId = appsProvider.selectedAppId;

    final isFirstLoad = _lastLoadedAppId == null;
    final wasDemoNowLive = _lastKnownDemoMode == true && !isDemoMode;
    final appChanged =
        currentAppId != null && currentAppId != _lastLoadedAppId;
    final isStale = _lastLoadedAt != null &&
        DateTime.now().difference(_lastLoadedAt!) > _staleDuration;
    final forceReload = _forceReload;
    _forceReload = false;

    _lastKnownDemoMode = isDemoMode;

    if (!isDemoMode && currentAppId != null) {
      if (isFirstLoad || wasDemoNowLive || appChanged || isStale || forceReload) {
        // Only a real app switch (or the first load, or a demo->live
        // transition) counts as "the app changed" for subclasses that track
        // their own selection — a pure staleness tick or sync-finish reload
        // must not look like one (F50).
        _lastLoadWasAppSwitch = isFirstLoad || wasDemoNowLive || appChanged;
        _lastLoadedAppId = currentAppId;
        _lastLoadedAt = DateTime.now();
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) loadData(currentAppId);
        });
      }
    }

    // Reset on demo mode entry so next live transition re-fires.
    if (isDemoMode) {
      _lastLoadedAppId = null;
      _lastLoadedAt = null;
    }
  }

  /// Call from a "Retry" button in error UI.
  void retryLoad() {
    _lastLoadedAppId = null;
    _lastLoadedAt = null;
    _evaluateAndLoad();
  }

  /// Call from a manual refresh button.
  void refreshData() {
    _lastLoadedAt = null;
    _lastLoadedAppId = null;
    _evaluateAndLoad();
  }
}
