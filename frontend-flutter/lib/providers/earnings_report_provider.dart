import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../core/date_range.dart';
import '../services/earnings_report_service.dart';
import 'settings_provider.dart';

class EarningsReportProvider extends ChangeNotifier {
  final EarningsReportService _service;

  // Optional — nil in tests that don't need the currency preference.
  // Listened to so a changed preference refreshes the report without an
  // app restart.
  final SettingsProvider? _settings;
  String? _lastAppliedCurrency;

  bool _isLoading = false;
  String? _error;
  bool _isServiceUnavailable = false;
  String? _selectedAppId;
  DateRangePreset _dateRange = DateRangePreset.defaultPreset;
  CancelToken? _cancelToken;

  EarningsReport? _report;

  EarningsReportProvider(this._service, [this._settings]) {
    _lastAppliedCurrency = _settings?.currency ?? '';
    _settings?.addListener(_onSettingsChanged);
  }

  void _onSettingsChanged() {
    final currency = _settings?.currency ?? '';
    if (currency == _lastAppliedCurrency) return;
    _lastAppliedCurrency = currency;
    final appId = _selectedAppId;
    if (appId != null) {
      loadReport(appId);
    }
  }

  bool get isLoading => _isLoading;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;
  String? get selectedAppId => _selectedAppId;
  DateRangePreset get dateRange => _dateRange;
  EarningsReport? get report => _report;

  /// Wired from the LgPage date-range selector. Re-loads the report for the new window.
  void setDateRange(DateRangePreset preset) {
    if (preset == _dateRange) return;
    _dateRange = preset;
    notifyListeners();
    final appId = _selectedAppId;
    if (appId != null) {
      loadReport(appId);
    }
  }


  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadReport(appId);
    }
  }

  Future<void> loadReport(String appId) async {
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    _isServiceUnavailable = false;
    notifyListeners();
    final token = _cancelToken;
    final range = resolveDateRange(_dateRange, DateTime.now());
    try {
      // Report page shows a preview; the full table lives on the dedicated
      // charges detail screen (server-paged). KPIs stay full regardless of limit.
      _report = await _service.fetchReport(appId,
          from: range.from,
          to: range.to,
          limit: kEarningsChargesPreview,
          displayCurrency: _settings?.currency ?? '',
          cancelToken: token);
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) {
        // A newer load superseded this one and will manage loading state.
        // But if this token is still the active one (a lone cancel with no
        // successor), fall through so we clear the spinner instead of leaving
        // it stuck forever.
        if (token != _cancelToken) return;
      } else if (e.response?.statusCode == 503) {
        _isServiceUnavailable = true;
        _error = 'Service temporarily unavailable.';
        // See DashboardProvider's loadMetrics for why (fix round 2, I3).
        _report = null;
      } else {
        _error = e.message ?? e.toString();
      }
    } catch (e) {
      _error = e.toString();
    }
    // Only the most recent request is allowed to settle loading state, so a
    // superseded request can't stomp a newer in-flight load.
    if (token == _cancelToken) {
      _isLoading = false;
      notifyListeners();
    }
  }

  /// Fetches the CSV export bytes for the currently selected app through the
  /// authenticated ApiClient. Returns null if no app is selected.
  Future<Uint8List?> fetchCsvBytes() {
    final appId = _selectedAppId;
    if (appId == null) return Future.value(null);
    final range = resolveDateRange(_dateRange, DateTime.now());
    return _service.fetchCsvBytes(appId,
        from: range.from,
        to: range.to,
        displayCurrency: _settings?.currency ?? '',
        cancelToken: _cancelToken);
  }

  /// Fetches a single server-paged window of the charges table for the dedicated
  /// detail screen, using the currently selected app + date range. KPIs come back
  /// too (full-set) but the detail screen only uses the paged rows + chargesTotal.
  Future<EarningsReport> fetchChargesPage({
    required int limit,
    required int offset,
  }) {
    final appId = _selectedAppId;
    if (appId == null) return Future.value(EarningsReport.empty());
    final range = resolveDateRange(_dateRange, DateTime.now());
    return _service.fetchReport(appId,
        from: range.from,
        to: range.to,
        limit: limit,
        offset: offset,
        displayCurrency: _settings?.currency ?? '');
  }

  @override
  void dispose() {
    _settings?.removeListener(_onSettingsChanged);
    super.dispose();
  }
}
