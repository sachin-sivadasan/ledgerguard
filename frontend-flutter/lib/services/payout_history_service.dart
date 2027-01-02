import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:intl/intl.dart';

import '../core/network/api_client.dart';

/// A single historical payout period — a Shopify payout WINDOW of paid earnings
/// (F150, corrected 2027-01-02), not a calendar month. A month splits into exactly two
/// windows (1st-15th, 16th-to-end), each with its own pay date (the window's end
/// boundary plus one day — no business-day lag), so `period` never spans more than one
/// calendar month.
class PayoutHistoryRow {
  /// Payout window as raw "YYYY-MM-DD to YYYY-MM-DD" (PayoutWindow.Label() on the
  /// backend). Older payloads could carry a bare "YYYY-MM" month; [periodRange] and
  /// [periodLabel] fall back to the raw string when neither shape parses.
  final String period;
  final int amountCents;
  final int chargeCount;

  /// The payout window's pay date, as raw YYYY-MM-DD, or "" — Shopify's real payout
  /// date for the window (observed in four real payout exports, 2027-01-02), not a
  /// guess. Still a floor, not an unconditional guarantee: the $25-per-activity-type
  /// minimum isn't modeled, so the real payout can land later than this date for a
  /// store that hasn't cleared $25, never earlier.
  final String availableDate;

  PayoutHistoryRow({
    required this.period,
    required this.amountCents,
    required this.chargeCount,
    required this.availableDate,
  });

  /// Parsed payout window [start, end], or null when [period] doesn't match the
  /// "YYYY-MM-DD to YYYY-MM-DD" shape.
  ({DateTime start, DateTime end})? get periodRange => _parseWindow(period);

  /// Readable label for the payout window, e.g. "Jun 1–10, 2026". Falls back to the
  /// raw [period] string when it can't be parsed as a window (and, for
  /// backward-compatibility with pre-F150 payloads, as a bare "YYYY-MM" month).
  String get periodLabel {
    final range = periodRange;
    if (range != null) return _formatWindow(range.start, range.end);
    final month = _parseMonth(period);
    if (month != null) return DateFormat('MMM yyyy').format(month);
    return period;
  }

  /// Parsed availability date, or null when unset/unparseable (UI renders "—").
  DateTime? get availableDateTime => _parseDate(availableDate);

  factory PayoutHistoryRow.fromJson(Map<String, dynamic> json) {
    return PayoutHistoryRow(
      period: json['period'] as String? ?? '',
      amountCents: (json['amountCents'] as num?)?.toInt() ?? 0,
      chargeCount: (json['chargeCount'] as num?)?.toInt() ?? 0,
      availableDate: json['availableDate'] as String? ?? '',
    );
  }
}

/// Full Payout History report payload.
class PayoutHistoryReport {
  final String currency;
  final int totalPaidCents;
  final int payoutCount;
  final int avgPayoutCents;
  final List<PayoutHistoryRow> rows;

  /// Full payout-period count before ?limit/?offset paging — drives the report
  /// preview's "View all N" affordance and the detail page's pagination.
  final int rowsTotal;

  PayoutHistoryReport({
    required this.currency,
    required this.totalPaidCents,
    required this.payoutCount,
    required this.avgPayoutCents,
    required this.rows,
    required this.rowsTotal,
  });

  factory PayoutHistoryReport.fromJson(Map<String, dynamic> json) {
    final rows = (json['rows'] as List<dynamic>?)
            ?.map((e) => PayoutHistoryRow.fromJson(e as Map<String, dynamic>))
            .toList() ??
        [];
    return PayoutHistoryReport(
      currency: json['currency'] as String? ?? '',
      totalPaidCents: (json['totalPaidCents'] as num?)?.toInt() ?? 0,
      payoutCount: (json['payoutCount'] as num?)?.toInt() ?? 0,
      avgPayoutCents: (json['avgPayoutCents'] as num?)?.toInt() ?? 0,
      rows: rows,
      // Fall back to the visible count for older responses without the field.
      rowsTotal: (json['rowsTotal'] as num?)?.toInt() ?? rows.length,
    );
  }

  static PayoutHistoryReport empty() => PayoutHistoryReport(
        currency: '',
        totalPaidCents: 0,
        payoutCount: 0,
        avgPayoutCents: 0,
        rows: const [],
        rowsTotal: 0,
      );
}

class PayoutHistoryService {
  final ApiClient _client;

  PayoutHistoryService(this._client);

  Future<PayoutHistoryReport> fetchReport(
    String appId, {
    String? from,
    String? to,
    int? limit,
    int? offset,
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    if (limit != null) queryParameters['limit'] = limit;
    if (offset != null) queryParameters['offset'] = offset;
    final response = await _client.get(
      '/api/v1/apps/$appId/reports/payout-history',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
    );
    return PayoutHistoryReport.fromJson(response.data as Map<String, dynamic>);
  }

  /// Fetches the CSV export bytes through the authenticated [ApiClient] (Firebase
  /// Bearer token injected by the Dio interceptor) so the download carries auth.
  Future<Uint8List> fetchCsvBytes(
    String appId, {
    String? from,
    String? to,
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{'format': 'csv'};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    final response = await _client.get<List<int>>(
      '/api/v1/apps/$appId/reports/payout-history',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(response.data ?? const <int>[]);
  }
}

/// Rows shown in the Payout History report's PREVIEW before "View all".
const int kPayoutHistoryPreview = 8;

/// Rows per page on the dedicated Payout History payouts detail screen.
const int kPayoutHistoryPageSize = 50;

DateTime? _parseDate(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    return DateTime.parse(value);
  } catch (e) {
    debugPrint('[PayoutHistoryService] bad date: $value');
    return null;
  }
}

DateTime? _parseMonth(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    // "YYYY-MM" → first of the month.
    return DateTime.parse('$value-01');
  } catch (e) {
    return null;
  }
}

/// Parses the backend's `PayoutWindow.Label()` shape, "YYYY-MM-DD to YYYY-MM-DD".
({DateTime start, DateTime end})? _parseWindow(String? value) {
  if (value == null || value.isEmpty) return null;
  final parts = value.split(' to ');
  if (parts.length != 2) return null;
  try {
    return (start: DateTime.parse(parts[0]), end: DateTime.parse(parts[1]));
  } catch (e) {
    debugPrint('[PayoutHistoryService] bad period window: $value');
    return null;
  }
}

/// Formats a payout window readably. A window never crosses a calendar month
/// (PayoutCalculator.WindowFor keeps every window within one month), so same
/// month+year is the common case: "Jun 1–10, 2026". Cross-month/year is handled
/// defensively in case that invariant ever changes server-side.
String _formatWindow(DateTime start, DateTime end) {
  if (start.year == end.year && start.month == end.month) {
    return '${DateFormat('MMM d').format(start)}'
        '–${DateFormat('d, yyyy').format(end)}';
  }
  if (start.year == end.year) {
    return '${DateFormat('MMM d').format(start)}'
        '–${DateFormat('MMM d, yyyy').format(end)}';
  }
  return '${DateFormat('MMM d, yyyy').format(start)}'
      '–${DateFormat('MMM d, yyyy').format(end)}';
}
