import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../models/analytics_model.dart';
import '../services/earnings_service.dart';
import '../services/metrics_service.dart';

class AnalyticsProvider extends ChangeNotifier {
  final MetricsService _metricsService;
  final EarningsService? _earningsService;

  bool _isLoading = false;
  String? _error;
  int _selectedTab = 0;
  String? _selectedAppId;
  CancelToken? _cancelToken;

  DashboardMetrics? _liveMetrics;
  List<MrrSnapshot>? _liveMrrTrend;
  List<MrrMovement>? _liveMrrMovements;
  List<ForecastPoint>? _liveForecast;
  ForecastResult? _forecastResult;
  String _forecastModel = 'linear';
  String? _forecastError;
  List<ExpenseBreakdown>? _liveExpenses;
  List<CohortData>? _liveCohorts;
  List<AppComparison>? _liveApps;
  RevenueConcentration? _revenueConcentration;
  DateTime? _snapshotDate;
  DashboardMetrics? _snapshotMetrics;

  AnalyticsProvider(this._metricsService, [this._earningsService]);

  String get forecastModel => _forecastModel;
  ForecastResult? get forecastResult => _forecastResult;
  String? get forecastError => _forecastError;

  bool get isLoading => _isLoading;
  String? get error => _error;
  int get selectedTab => _selectedTab;
  String? get selectedAppId => _selectedAppId;


  void setTab(int tab) {
    _selectedTab = tab;
    notifyListeners();
  }

  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadAnalytics(appId);
    }
  }

  Future<void> loadAnalytics(String appId) async {
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    notifyListeners();
    try {
      _liveMetrics = await _metricsService.fetchMetrics(appId,
          cancelToken: _cancelToken);
      // Load secondary data in parallel (non-blocking)
      _metricsService
          .fetchMrrMovements(appId, cancelToken: _cancelToken)
          .then((movements) {
        _liveMrrMovements = movements;
        notifyListeners();
      });
      // Load MRR trend with weekly granularity for cleaner chart
      _metricsService
          .fetchMrrTrend(appId,
              months: 6, granularity: 'weekly', cancelToken: _cancelToken)
          .then((trend) {
        _liveMrrTrend = trend;
        notifyListeners();
      });
      _loadForecast(appId);
      _loadCohorts(appId);
      _loadExpenses(appId);
      _loadApps();
      _loadRevenueConcentration(appId);
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) return;
      _error = e.message;
    } catch (e) {
      _error = e.toString();
    }
    _isLoading = false;
    notifyListeners();
  }

  Future<void> _loadForecast(String appId) async {
    _forecastError = null;
    debugPrint('[AnalyticsProvider] _loadForecast called for $appId (model: $_forecastModel)');
    final (result, error) = await _metricsService.fetchForecast(appId,
        model: _forecastModel, cancelToken: _cancelToken);
    debugPrint('[AnalyticsProvider] forecast result: ${result != null ? '${result.points.length} points' : 'null'}, error: $error');
    if (result != null) {
      _forecastResult = result;
      _liveForecast = result.points;
      _forecastError = null;
    } else if (error != null) {
      _forecastError = error;
    }
    notifyListeners();
  }

  Future<void> _loadCohorts(String appId) async {
    final cohorts = await _metricsService.fetchCohorts(appId,
        cancelToken: _cancelToken);
    _liveCohorts = cohorts;
    notifyListeners();
  }

  Future<void> _loadExpenses(String appId) async {
    if (_earningsService == null) return;
    final expenses = await _earningsService.fetchMonthlyProfit(appId,
        cancelToken: _cancelToken);
    _liveExpenses = expenses;
    notifyListeners();
  }

  Future<void> _loadRevenueConcentration(String appId) async {
    final result = await _metricsService.fetchRevenueConcentration(appId,
        cancelToken: _cancelToken);
    _revenueConcentration = result;
    notifyListeners();
  }

  Future<void> _loadApps() async {
    final apps = await _metricsService.fetchAppComparison(
        cancelToken: _cancelToken);
    _liveApps = apps;
    notifyListeners();
  }

  void setForecastModel(String model) {
    _forecastModel = model;
    notifyListeners();
    if (_selectedAppId != null) {
      _loadForecast(_selectedAppId!);
    }
  }

  // Historical snapshot
  DateTime? get snapshotDate => _snapshotDate;
  DashboardMetrics? get snapshotMetrics => _snapshotMetrics;

  Future<void> setSnapshotDate(DateTime? date) async {
    _snapshotDate = date;
    _snapshotMetrics = null;
    notifyListeners();
    if (date != null && _selectedAppId != null) {
      final metrics = await _metricsService.fetchSnapshotForDate(
          _selectedAppId!, date,
          cancelToken: _cancelToken);
      _snapshotMetrics = metrics;
      notifyListeners();
    }
  }

  // Revenue tab
  RevenueConcentration? get revenueConcentration {
        return _revenueConcentration;
  }

  List<MrrSnapshot> get mrrSnapshots {
    // Prefer dedicated trend API (weekly granularity, cleaner chart)
    if (_liveMrrTrend != null && _liveMrrTrend!.isNotEmpty) {
      return _liveMrrTrend!;
    }
    return _liveMetrics?.mrrTrend ?? [];
  
  }

  List<MrrMovement> get mrrMovements {
    return _liveMrrMovements ?? [];
  }

  RevenueMix get revenueMix {
    return _liveMetrics?.revenueMix ??
        const RevenueMix(
            recurringCents: 0, usageCents: 0, oneTimeCents: 0);
  
  }

  // Forecasting tab
  List<ForecastPoint> get forecast {
    return _liveForecast ?? [];
  }

  // Profit tab
  List<ExpenseBreakdown> get expenses {
    return _liveExpenses ?? [];
  }

  double get avgProfitMargin {
    final data = expenses;
    if (data.isEmpty) return 0;
    return data.map((e) => e.profitMarginPct).reduce((a, b) => a + b) /
        data.length;
  }

  // Cohorts tab
  List<CohortData> get cohorts {
    return _liveCohorts ?? [];
  }

  // Multi-app tab
  List<AppComparison> get apps {
    return _liveApps ?? [];
    // Convert mock ShopifyApps to AppComparison for demo mode
  }
}
