import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../models/payment_history_model.dart';
import '../models/risk_timeline_model.dart';
import '../models/subscription_model.dart';
import '../services/subscription_service.dart';
import '../widgets/lg_risk_badge.dart';
import '../widgets/lg_status_badge.dart';

class SubscriptionProvider extends ChangeNotifier {
  final SubscriptionService _subscriptionService;

  bool _isLoading = false;
  bool _isLoadingMore = false;
  String? _error;
  CancelToken? _cancelToken;
  Timer? _searchDebounce;

  String _searchQuery = '';
  SubscriptionStatus? _statusFilter;
  RiskState? _riskFilter;
  String? _planFilter;
  String? _selectedAppId;

  List<Subscription> _liveSubscriptions = [];
  int _currentPage = 1;
  int _totalPages = 1;
  int _totalCount = 0;
  // Server-side KPI totals over ALL subscriptions (live mode). Null until loaded / in
  // demo mode, where the counts are computed from the local list instead.
  SubscriptionSummary? _summary;
  static const int _pageSize = 25;

  // Per-subscription detail, keyed by subscription id. A key present in
  // _paymentHistory means "loaded"; absence means "never asked", which is a
  // different thing from an empty list.
  final Map<String, List<PaymentHistoryEntry>> _paymentHistory = {};
  final Map<String, List<RiskTimelineEntry>> _riskTimeline = {};
  final Set<String> _detailLoading = {};
  final Map<String, String> _detailError = {};

  SubscriptionProvider(this._subscriptionService);

  bool get isLoading => _isLoading;
  bool get isLoadingMore => _isLoadingMore;
  String? get error => _error;
  String get searchQuery => _searchQuery;
  SubscriptionStatus? get statusFilter => _statusFilter;
  RiskState? get riskFilter => _riskFilter;
  String? get planFilter => _planFilter;
  String? get selectedAppId => _selectedAppId;
  bool get hasMore => _currentPage < _totalPages;
  int get totalCount => _totalCount;


  Future<void> loadSubscriptions(String appId) async {
    _cancelToken?.cancel('Superseded');
    final token = _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    _currentPage = 1;
    _liveSubscriptions = [];
    _summary = null;
    notifyListeners();
    try {
      final result = await _subscriptionService.fetchSubscriptions(
        appId,
        page: 1,
        pageSize: _pageSize,
        search: _searchQuery.isNotEmpty ? _searchQuery : null,
        riskState: _riskFilter != null
            ? Subscription.riskStateToApi(_riskFilter!)
            : null,
        status: _statusFilter != null
            ? Subscription.statusToApi(_statusFilter!)
            : null,
        plan: _planFilter,
        cancelToken: token,
      );
      // Guard against a superseded load resolving late and clobbering the newer one.
      if (token != _cancelToken) return;
      _liveSubscriptions = result.items;
      _totalCount = result.total;
      _totalPages = result.totalPages;
      _currentPage = result.page;
      // KPI counts come from a server-side aggregate over ALL subscriptions, not the
      // loaded page (returns null on failure → KPIs fall back to 0 rather than a
      // page-scoped undercount).
      final summary = await _subscriptionService.fetchSummary(
        appId,
        cancelToken: token,
      );
      if (token != _cancelToken) return;
      _summary = summary;
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel || token != _cancelToken) return;
      _error = e.message;
    } catch (e) {
      if (token != _cancelToken) return;
      _error = e.toString();
    }
    _isLoading = false;
    notifyListeners();
  }

  Future<void> loadMore() async {
    if (_isLoadingMore || !hasMore || _selectedAppId == null) {
      return;
    }
    _isLoadingMore = true;
    notifyListeners();
    try {
      final result = await _subscriptionService.fetchSubscriptions(
        _selectedAppId!,
        page: _currentPage + 1,
        pageSize: _pageSize,
        search: _searchQuery.isNotEmpty ? _searchQuery : null,
        riskState: _riskFilter != null
            ? Subscription.riskStateToApi(_riskFilter!)
            : null,
        status: _statusFilter != null
            ? Subscription.statusToApi(_statusFilter!)
            : null,
        plan: _planFilter,
      );
      _liveSubscriptions.addAll(result.items);
      _currentPage = result.page;
      _totalPages = result.totalPages;
      _totalCount = result.total;
    } catch (e) {
      debugPrint('[SubscriptionProvider] loadMore error: $e');
    }
    _isLoadingMore = false;
    notifyListeners();
  }

  List<Subscription> get _allSubscriptions =>
      _liveSubscriptions;

  List<Subscription> get subscriptions {
    var list = _allSubscriptions.toList();

    // Only filter by app in demo mode — live data is already fetched per-app

    // Client-side search only in demo mode — live mode uses server-side search

    // Live mode filters server-side (see loadSubscriptions); only demo mode filters
    // the local mock list here.

    return list;
  }

  /// Distinct non-empty plan names for the Plan filter dropdown (from loaded rows;
  /// empty for apps whose subscriptions carry no plan name).
  List<String> get availablePlans {
    final names = _allSubscriptions
        .map((s) => s.planName)
        .where((p) => p.isNotEmpty)
        .toSet()
        .toList()
      ..sort();
    return names;
  }

  Subscription? getById(String id) {
    try {
      return _allSubscriptions.firstWhere((s) => s.id == id);
    } catch (_) {
      return null;
    }
  }

  /// Payment history for a subscription, from the server (F144/F145 routed the
  /// endpoint; before that this returned a fabricated ledger for a real store).
  ///
  /// Empty both before [loadSubscriptionDetail] has run and when the
  /// subscription genuinely has no payments — callers must consult
  /// [isDetailLoaded], [isDetailLoading] and [detailError] before telling the
  /// user there is nothing, or a failed request reads as "no payments".
  List<PaymentHistoryEntry> getPaymentHistory(String subscriptionId) =>
      _paymentHistory[subscriptionId] ?? const [];

  /// Risk timeline for a subscription — see [getPaymentHistory] for the
  /// empty-vs-unloaded-vs-failed distinction.
  List<RiskTimelineEntry> getRiskTimeline(String subscriptionId) =>
      _riskTimeline[subscriptionId] ?? const [];

  bool isDetailLoading(String subscriptionId) =>
      _detailLoading.contains(subscriptionId);

  /// True once a load for this subscription has completed successfully. An
  /// empty list is only meaningful when this is true.
  bool isDetailLoaded(String subscriptionId) =>
      _paymentHistory.containsKey(subscriptionId);

  String? detailError(String subscriptionId) => _detailError[subscriptionId];

  /// Fetches payment history and risk timeline for one subscription.
  ///
  /// Both endpoints are app-scoped and tenant-checked server-side, so this
  /// needs [selectedAppId]; with no app selected there is nothing to ask for.
  /// Re-entrant calls for the same subscription are dropped rather than
  /// duplicated — the detail screen triggers this on every build.
  Future<void> loadSubscriptionDetail(String subscriptionId,
      {bool force = false}) async {
    final appId = _selectedAppId;
    if (appId == null) return;
    if (_detailLoading.contains(subscriptionId)) return;
    if (!force && isDetailLoaded(subscriptionId)) return;

    _detailLoading.add(subscriptionId);
    _detailError.remove(subscriptionId);
    notifyListeners();
    try {
      final results = await Future.wait([
        _subscriptionService.fetchPaymentHistory(appId, subscriptionId),
        _subscriptionService.fetchRiskTimeline(appId, subscriptionId),
      ]);
      _paymentHistory[subscriptionId] =
          results[0] as List<PaymentHistoryEntry>;
      _riskTimeline[subscriptionId] = results[1] as List<RiskTimelineEntry>;
    } on DioException catch (e) {
      if (e.type != DioExceptionType.cancel) {
        _detailError[subscriptionId] = e.message ?? 'Request failed';
      }
    } catch (e) {
      _detailError[subscriptionId] = e.toString();
    }
    _detailLoading.remove(subscriptionId);
    notifyListeners();
  }


  // KPI counts: live mode uses the server-side summary (all subscriptions); demo mode
  // computes from the local mock list. This keeps the cards accurate regardless of how
  // many pages are loaded. (Live "active" = SAFE risk_state, matching the server's
  // SAFE/at-risk/churned partition of the total.)
  int get activeCount => (_summary?.activeCount ?? 0);

  int get atRiskCount => (_summary?.atRiskCount ?? 0);

  int get churnedCount => (_summary?.churnedCount ?? 0);

  String get avgPrice {
    return '\$${((_summary?.avgPriceCents ?? 0) / 100).toStringAsFixed(2)}';
  
  }

  void setSelectedApp(String? appId) {
    if (appId != _selectedAppId) {
      // Detail is app-scoped; keeping another app's history cached would show
      // it under the new app after a switch.
      _paymentHistory.clear();
      _riskTimeline.clear();
      _detailError.clear();
    }
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadSubscriptions(appId);
    }
  }

  void setSearch(String query) {
    _searchQuery = query;
    notifyListeners();
    if (_selectedAppId != null) {
      _searchDebounce?.cancel();
      _searchDebounce = Timer(const Duration(milliseconds: 300), () {
        loadSubscriptions(_selectedAppId!);
      });
    }
  }

  void setStatusFilter(SubscriptionStatus? status) {
    _statusFilter = status;
    notifyListeners();
    _reloadForFilterChange();
  }

  void setRiskFilter(RiskState? risk) {
    _riskFilter = risk;
    notifyListeners();
    _reloadForFilterChange();
  }

  void setPlanFilter(String? plan) {
    _planFilter = plan;
    notifyListeners();
    _reloadForFilterChange();
  }

  void clearFilters() {
    _searchQuery = '';
    _statusFilter = null;
    _riskFilter = null;
    _planFilter = null;
    notifyListeners();
    _reloadForFilterChange();
  }

  // Live mode re-queries the server with the active filters (server-side filtering over
  // ALL subscriptions, not just the loaded page). Demo mode filters the local list.
  void _reloadForFilterChange() {
    if (_selectedAppId != null) {
      loadSubscriptions(_selectedAppId!);
    }
  }
}
