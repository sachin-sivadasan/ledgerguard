import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../services/activation_service.dart';

/// F62 (audit 2026-12-30): the Activation funnel is genuinely all-time by
/// design (`GetActivation`'s doc comment, matching the Installs report's own
/// "Lifecycle + Conversion are all-time snapshots" note) — it's built from
/// `computeLifecycleAndConversion`, which has no from/to parameter and never
/// did. The date-range picker that used to sit on this screen sent `from`/
/// `to` query params the handler never read, so picking a range had no
/// effect — a developer could "narrow" the funnel and see it never move. The
/// honest fix is this provider (and the screen) no longer offering a control
/// that cannot do anything, not a cosmetic window dressing. If a real
/// cohort/windowed Activation view is wanted later, it needs its own
/// handler-side computation (see docs/OPEN_WORK.md F62), not just re-wiring
/// these removed params.
class ActivationProvider extends ChangeNotifier {
  final ActivationService _service;

  bool _isLoading = false;
  String? _error;
  bool _isServiceUnavailable = false;
  String? _selectedAppId;
  CancelToken? _cancelToken;

  ActivationReport? _report;

  ActivationProvider(this._service);

  bool get isLoading => _isLoading;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;
  String? get selectedAppId => _selectedAppId;
  ActivationReport? get report => _report;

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
    try {
      _report = await _service.fetchReport(appId, cancelToken: token);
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
    return _service.fetchCsvBytes(appId, cancelToken: _cancelToken);
  }

  /// Mock dataset: 2-stage funnel, 62 installs → 29 paid (47%).
}
