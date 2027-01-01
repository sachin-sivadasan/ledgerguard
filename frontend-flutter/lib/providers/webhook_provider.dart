import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../models/webhook_model.dart';
import '../services/webhook_delivery_service.dart';
import 'events_provider.dart' show TimeRange;

/// Backs the Webhooks page. Until this fix (F57c) this provider had no
/// fetch at all: `_allWebhooks` was a hardcoded `<WebhookEvent>[]`, so every
/// figure on the page — total, failed, success rate — was computed over
/// nothing and rendered as a measurement (0, 0, "0%"). It now fetches
/// `GET /api/v1/apps/{appID}/webhook-deliveries`, following
/// [ChurnProvider]'s loading/error/service-unavailable shape, and the
/// source/status/time-range filters are sent to the server rather than
/// applied to a client-side list — the server's headline figures
/// (`totalInRange`/`failedInRange`/`successRate`) are computed over the
/// full filtered set, not the page, so they must never be recomputed here.
class WebhookProvider extends ChangeNotifier {
  final WebhookDeliveryService _service;

  WebhookProvider(this._service);

  bool _isLoading = false;
  String? _error;
  bool _isServiceUnavailable = false;
  CancelToken? _cancelToken;

  WebhookSource? _sourceFilter;
  WebhookStatus? _statusFilter;
  String? _selectedAppId;
  TimeRange _timeRange = TimeRange.today;

  WebhookDeliveriesReport? _report;

  bool get isLoading => _isLoading;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;
  WebhookSource? get sourceFilter => _sourceFilter;
  WebhookStatus? get statusFilter => _statusFilter;
  String? get selectedAppId => _selectedAppId;
  TimeRange get timeRange => _timeRange;

  /// Null before the first successful load completes — distinct from "a
  /// report came back with zero deliveries". A screen must check
  /// [isLoading]/[error]/[isServiceUnavailable] before reading anything
  /// below, the same way `ChurnProvider.report` is gated.
  WebhookDeliveriesReport? get report => _report;

  /// The page's three KPI cards. Each reads the SERVER's full-filtered-set
  /// figure, never a recomputation over [deliveries] (which is only a page
  /// of the set once paging is in play). Callers must gate on
  /// [isLoading]/[error]/[isServiceUnavailable]/[report] == null first —
  /// these fall back to 0/0.0 only so a not-yet-loaded read can't throw, not
  /// as a value meant to be shown on its own.
  int get totalInRange => _report?.totalInRange ?? 0;
  int get failedInRange => _report?.failedInRange ?? 0;

  /// '—' before a report has ever loaded; otherwise the server's
  /// `successRate` (0..1) formatted as a percentage. Never derived from
  /// [deliveries].length, which would silently go wrong under paging.
  String get successRate {
    final r = _report;
    if (r == null) return '—';
    return '${(r.successRate * 100).toStringAsFixed(1)}%';
  }

  List<WebhookEvent> get deliveries => _report?.deliveries ?? const [];

  /// Full filtered count before the `limit` this provider requests — so the
  /// screen's "Showing N of TOTAL" label reflects the server's count, not
  /// merely how many rows happened to come back.
  int get deliveriesTotal => _report?.deliveriesTotal ?? 0;

  /// True once a report has loaded successfully, no filter is applied, and
  /// the server reported zero deliveries in range. Distinct from "zero
  /// matches for the current filters" — webhook receiving is OFF BY DEFAULT
  /// (`WEBHOOK_VERIFY_MODE=off`, F74), so an unfiltered zero is the expected,
  /// correct shape on most hosts, not a failure. The endpoint does not
  /// currently say whether receiving is enabled, so this is inferred from
  /// "nothing at all came back, and nothing was asked to be excluded" rather
  /// than a server-confirmed flag — see this feature's status report.
  bool get looksUnconfigured =>
      _report != null &&
      _report!.totalInRange == 0 &&
      _sourceFilter == null &&
      _statusFilter == null;

  Future<void> loadDeliveries(String appId) async {
    _selectedAppId = appId;
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    _isServiceUnavailable = false;
    notifyListeners();
    final token = _cancelToken;
    final range = _startAndEndOfRange();
    try {
      _report = await _service.fetchDeliveries(
        appId,
        from: range.$1,
        to: range.$2,
        status: _statusFilter,
        source: _sourceFilter,
        limit: kWebhookDeliveriesPreview,
        cancelToken: token,
      );
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) {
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
    if (token == _cancelToken) {
      _isLoading = false;
      notifyListeners();
    }
  }

  (String, String) _startAndEndOfRange() {
    final now = DateTime.now();
    final to = _fmt(now);
    final from = switch (_timeRange) {
      TimeRange.today => _fmt(now),
      TimeRange.thisWeek => _fmt(now.subtract(const Duration(days: 7))),
      TimeRange.thisMonth => _fmt(DateTime(now.year, now.month, 1)),
    };
    return (from, to);
  }

  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) loadDeliveries(appId);
  }

  void setTimeRange(TimeRange range) {
    if (range == _timeRange) return;
    _timeRange = range;
    notifyListeners();
    _reload();
  }

  void setSourceFilter(WebhookSource? source) {
    _sourceFilter = source;
    notifyListeners();
    _reload();
  }

  void setStatusFilter(WebhookStatus? status) {
    _statusFilter = status;
    notifyListeners();
    _reload();
  }

  void clearFilters() {
    _sourceFilter = null;
    _statusFilter = null;
    notifyListeners();
    _reload();
  }

  void _reload() {
    final appId = _selectedAppId;
    if (appId != null) loadDeliveries(appId);
  }
}

String _fmt(DateTime d) =>
    '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

/// Rows shown on the Webhooks page before server-side paging would be
/// needed — matches the previous client-side `.take(50)` cutoff.
const int kWebhookDeliveriesPreview = 50;
