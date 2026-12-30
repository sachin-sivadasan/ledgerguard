import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../core/dashboard_registry.dart';
import '../core/format/money.dart';
import '../models/analytics_model.dart';
import '../services/metrics_service.dart';
import '../services/user_preferences_service.dart';
import 'settings_provider.dart';

enum DashboardTimeRange { thisWeek, thisMonth, lastMonth, threeMonths }

class DashboardProvider extends ChangeNotifier {
  final MetricsService _metricsService;
  final UserPreferencesService? _prefsService;

  // The Settings currency preference. Optional, like [_prefsService] — nil in
  // tests that don't need it. Listened to so a changed preference refreshes
  // the dashboard without an app restart (Task 4f requirement 3).
  final SettingsProvider? _settings;
  String? _lastAppliedCurrency;

  bool _isLoading = false;
  String? _error;
  bool _isServiceUnavailable = false;
  Timer? _retryTimer;
  int _retryCount = 0;
  static const int _maxRetries = 3;
  static const Duration _retryInterval = Duration(seconds: 15);
  String? _selectedAppId;
  DashboardTimeRange _timeRange = DashboardTimeRange.thisWeek;
  CancelToken? _cancelToken;

  DashboardMetrics? _metrics;
  List<MrrSnapshot> _liveMrrTrend = const [];
  ForecastResult? _liveForecast;
  String? _forecastError;

  List<String> _primaryKpis = List.of(kDefaultKpiIds);
  List<String> _secondaryWidgets = List.of(kDefaultWidgetIds);

  DashboardProvider(this._metricsService, [this._prefsService, this._settings]) {
    _lastAppliedCurrency = _settings?.currency ?? '';
    _settings?.addListener(_onSettingsChanged);
  }

  void _onSettingsChanged() {
    final currency = _settings?.currency ?? '';
    if (currency == _lastAppliedCurrency) return;
    _lastAppliedCurrency = currency;
    final appId = _selectedAppId;
    if (appId != null) {
      loadMetrics(appId, refreshTrendForecast: false);
    }
  }

  bool get isLoading => _isLoading;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;
  String? get selectedAppId => _selectedAppId;
  DashboardTimeRange get timeRange => _timeRange;
  List<String> get primaryKpis => _primaryKpis;
  List<String> get secondaryWidgets => _secondaryWidgets;

  Future<void> loadDashboardPreferences() async {
    final prefs = await _prefsService?.getDashboardPreferences();
    if (prefs != null) {
      _primaryKpis = prefs.primaryKpis;
      _secondaryWidgets = prefs.secondaryWidgets;
      notifyListeners();
    }
  }

  void saveDashboardPreferences(List<String> kpis, List<String> widgets) {
    _primaryKpis = kpis;
    _secondaryWidgets = widgets;
    notifyListeners();
    _prefsService?.saveDashboardPreferences(kpis, widgets);
  }

  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadMetrics(appId);
    }
  }

  /// Re-fetches metrics for whatever is already selected, without changing
  /// the selection itself.
  ///
  /// Used by [DataLoadingMixin]'s staleness and sync-finish reloads (via
  /// `DashboardScreen.loadData`), which must not call [setSelectedApp] in
  /// that case — that would silently overwrite a chip pick (including "All
  /// Apps", `_selectedAppId == null`) with the globally selected app (F50).
  /// "All Apps" has no live aggregate fetch yet, so there is nothing to
  /// refresh in that case.
  void refreshSelected() {
    final appId = _selectedAppId;
    if (appId != null) {
      loadMetrics(appId);
    }
  }

  void setTimeRange(DashboardTimeRange range) {
    if (range == _timeRange) return;
    _timeRange = range;
    notifyListeners();
    // Live KPIs are period-scoped on the backend, so re-fetch just /metrics for the new
    // window — the 12-month trend and the forecast don't depend on the chip.
    if (_selectedAppId != null) {
      loadMetrics(_selectedAppId!, refreshTrendForecast: false);
    }
  }

  /// The [start, end] window sent to /metrics for the selected chip (backend derives the
  /// previous period + deltas from it). Uses calendar-day arithmetic (DateTime(y, m, d) with
  /// out-of-range fields normalized), which is DST-safe and rolls over years correctly.
  @visibleForTesting
  static ({DateTime from, DateTime to}) periodRangeFor(
    DashboardTimeRange range,
    DateTime now,
  ) {
    return switch (range) {
      DashboardTimeRange.thisWeek => (
        from: DateTime(
          now.year,
          now.month,
          now.day - 6,
        ), // trailing 7 days incl. today
        to: now,
      ),
      DashboardTimeRange.thisMonth => (
        from: DateTime(now.year, now.month, 1),
        to: now,
      ),
      DashboardTimeRange.lastMonth => (
        from: DateTime(now.year, now.month - 1, 1),
        to: DateTime(now.year, now.month, 0), // last day of the previous month
      ),
      DashboardTimeRange.threeMonths => (
        from: DateTime(now.year, now.month - 2, 1),
        to: now,
      ),
    };
  }

  Future<void> loadMetrics(
    String appId, {
    bool refreshTrendForecast = true,
  }) async {
    debugPrint(
      '[DashboardProvider] loadMetrics called – appId=$appId isLoading=$_isLoading',
    );
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    _isServiceUnavailable = false;
    notifyListeners();
    try {
      final range = periodRangeFor(_timeRange, DateTime.now());
      _metrics = await _metricsService.fetchMetrics(
        appId,
        from: range.from,
        to: range.to,
        displayCurrency: _settings?.currency ?? '',
        cancelToken: _cancelToken,
      );
      // Trend + forecast come from their own endpoints (the /metrics payload has neither)
      // and are period-independent, so only fetch them on a full load (initial / app switch),
      // not on a chip toggle. A failure in either degrades that widget only, not the KPIs.
      final token = _cancelToken;
      final results = refreshTrendForecast
          ? await Future.wait([
              _metricsService.fetchMrrTrend(
                appId,
                months: 12,
                cancelToken: token,
              ),
              _metricsService.fetchForecast(appId, cancelToken: token),
            ])
          : null;
      // Bail if a newer loadMetrics superseded this one mid-flight (the trend/forecast
      // services swallow their own cancel errors; fetchMetrics now rethrows cancel).
      if (token != _cancelToken) return;
      if (results != null) {
        _liveMrrTrend = results[0] as List<MrrSnapshot>;
        final (forecast, forecastErr) =
            results[1] as (ForecastResult?, String?);
        _liveForecast = forecast;
        _forecastError = forecastErr;
      }
      _resetRetry();
      debugPrint('[DashboardProvider] loadMetrics success');
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) return;
      if (e.response?.statusCode == 503) {
        _isServiceUnavailable = true;
        _error = 'Service temporarily unavailable. Retrying...';
        // A stale successful result (from before the failure, e.g. a rate
        // that just became unavailable) must not keep being readable through
        // mrrCents/currency/rateDate — the screen's isServiceUnavailable gate
        // is the ONLY thing standing between a rate failure and stale money
        // on screen otherwise (fix round 2, I3).
        _metrics = null;
        _scheduleRetry(appId);
      } else {
        _error = e.message;
      }
      debugPrint('[DashboardProvider] loadMetrics error – $e');
    } catch (e) {
      _error = e.toString();
      debugPrint('[DashboardProvider] loadMetrics error – $e');
    }
    _isLoading = false;
    notifyListeners();
  }

  void _scheduleRetry(String appId) {
    if (_retryCount >= _maxRetries) return;
    _retryTimer?.cancel();
    _retryTimer = Timer(_retryInterval, () {
      _retryCount++;
      loadMetrics(appId);
    });
  }

  void _resetRetry() {
    _retryTimer?.cancel();
    _retryTimer = null;
    _retryCount = 0;
  }

  @override
  void dispose() {
    _retryTimer?.cancel();
    _cancelToken?.cancel('disposed');
    _settings?.removeListener(_onSettingsChanged);
    super.dispose();
  }

  /// The basis of a currency conversion that actually happened: "" when the
  /// response is native. See [formatRateDateLabel].
  String get rateDate => _metrics?.rateDate ?? '';
  String get currencySource => _metrics?.source ?? '';

  /// Currency the KPI amounts are denominated in, or "" when the API does not
  /// know. Never defaulted — see core/format/money.dart.
  String get currency => _metrics?.currency ?? '';

  // KPIs
  int get mrrCents {
    return _metrics?.mrrCents ?? 0;
  }

  String get mrrFormatted => formatMoneyCentsWhole(mrrCents, currency);

  double get renewalRate {
    return _metrics?.renewalRate ?? 0;
  }

  int get revenueAtRiskCents {
    return _metrics?.revenueAtRiskCents ?? 0;
  }

  String get revenueAtRiskFormatted =>
      formatMoneyCentsWhole(revenueAtRiskCents, currency);

  int get usageRevenueCents {
    return _metrics?.usageRevenueCents ?? 0;
  }

  String get usageRevenueFormatted =>
      formatMoneyCentsWhole(usageRevenueCents, currency);

  String get totalRevenueFormatted =>
      formatMoneyCentsWhole(mrrCents + usageRevenueCents, currency);

  Map<String, int> get activity {
    return {};
  }

  String get activityTitle => switch (_timeRange) {
    DashboardTimeRange.thisWeek => 'This Week Activity',
    DashboardTimeRange.thisMonth => 'This Month Activity',
    DashboardTimeRange.lastMonth => 'Last Month Activity',
    DashboardTimeRange.threeMonths => 'Last 3 Months Activity',
  };

  List<MrrSnapshot> get mrrTrend {
    return _liveMrrTrend;
  }

  RiskDistribution get riskDistribution {
    return _metrics?.riskDistribution ??
        const RiskDistribution(safe: 0, oneCycle: 0, twoCycle: 0, churned: 0);
  }

  RevenueMix get revenueMix {
    return _metrics?.revenueMix ??
        const RevenueMix(recurringCents: 0, usageCents: 0, oneTimeCents: 0);
  }

  /// Next-period forecast: the first real forecast point when live (else the demo mock).
  /// Null in live mode when the backend can't forecast yet (too few snapshots).
  ForecastPoint? get nextMonthForecast {
    return _liveForecast?.points.isNotEmpty == true
        ? _liveForecast!.points.first
        : null;
  }

  /// Explains why the forecast is unavailable in live mode (e.g. insufficient snapshots).
  String? get forecastError => _forecastError;

  /// The NATIVE currency of the forecast figures — the forecast endpoint's
  /// own `currency`, never [currency].
  ///
  /// The forecast is excluded from conversion by design (ADR-067 section 7),
  /// so with INR selected it is still native. Formatting it with [currency]
  /// put a ₹ in front of dollars.
  String get forecastCurrency => _liveForecast?.currency ?? '';

  /// True when the KPI figures on this dashboard were currency-CONVERTED.
  ///
  /// Read from the conversion basis the API returns, not from the requested
  /// preference: a request can ask for INR and get native figures back only
  /// by 503'ing, so a non-empty basis is the one signal that the numbers on
  /// screen are not the stored ones. Used to mark the surfaces that are
  /// NOT converted (forecast, MRR trend) so they are not read as if they
  /// were.
  bool get isCurrencyConverted => rateDate.isNotEmpty;

  /// Real period-over-period trend for a KPI card: a signed "%" label + whether it's a
  /// GOOD move (green). Null when there's no live delta (demo mode or a KPI without one) —
  /// the card then shows no badge rather than a stale hardcoded one. Risk is inverted: a
  /// drop is good.
  ({String label, bool positive})? kpiTrend(String kpiId) {
    if (_metrics == null) return null;
    final m = _metrics!;
    final (double? pct, bool upIsGood) = switch (kpiId) {
      'active_mrr' => (m.mrrDeltaPct, true),
      'renewal_success_rate' => (m.renewalDeltaPct, true),
      'usage_revenue' => (m.usageDeltaPct, true),
      'revenue_at_risk' => (m.riskDeltaPct, false),
      _ => (null, true),
    };
    if (pct == null) return null;
    final label = '${pct >= 0 ? '+' : ''}${pct.toStringAsFixed(1)}%';
    return (label: label, positive: upIsGood ? pct >= 0 : pct <= 0);
  }
}

// The hardcoded '\$' that used to live here is gone: it rendered every
// partner's earnings in dollars regardless of what they were actually paid in.
// Formatting now goes through formatMoneyCents with the currency the API
// reports, and renders unlabelled when the API does not know.
