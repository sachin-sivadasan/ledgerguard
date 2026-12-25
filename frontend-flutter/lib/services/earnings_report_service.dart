import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// A single charge row in the Earnings report.
class EarningsCharge {
  final DateTime? date;
  final String domain;
  final String shopName;
  final int grossCents;
  final int netCents;
  final String status;
  final DateTime? availableDate;

  /// THIS row's own `?display_currency=` conversion basis — "" when native.
  /// There is no report-level rate_date: ConvertFlow prices each charge at
  /// its own transaction date, so rows can genuinely carry different dates
  /// (a holiday gap, a weekend), and a single top-level date would be a false
  /// claim about the whole table (see earnings_report_handler.go).
  final String rateDate;

  EarningsCharge({
    required this.date,
    required this.domain,
    required this.shopName,
    required this.grossCents,
    required this.netCents,
    required this.status,
    required this.availableDate,
    this.rateDate = '',
  });

  factory EarningsCharge.fromJson(Map<String, dynamic> json) {
    return EarningsCharge(
      date: _parseDate(json['date'] as String?),
      domain: json['domain'] as String? ?? '',
      shopName: json['shopName'] as String? ?? '',
      grossCents: (json['grossCents'] as num?)?.toInt() ?? 0,
      netCents: (json['netCents'] as num?)?.toInt() ?? 0,
      status: json['status'] as String? ?? '',
      availableDate: _parseDate(json['availableDate'] as String?),
      rateDate: json['rateDate'] as String? ?? '',
    );
  }
}

/// Full Earnings report payload.
class EarningsReport {
  final String currency;
  final int netEarningsCents;
  final int pendingCents;
  final int availableCents;
  final int paidOutCents;
  final List<EarningsCharge> charges;

  /// Full charge-row count before ?limit/?offset paging — drives the report
  /// preview's "View all N" affordance and the detail page's pagination.
  final int chargesTotal;

  /// The data source behind a `?display_currency=` conversion — "" when
  /// native. Constant across the response (one provider answers every
  /// lookup), unlike the rate date, which lives on each charge
  /// (see [EarningsCharge.rateDate]) — there is deliberately no top-level
  /// rate_date here.
  final String source;

  EarningsReport({
    required this.currency,
    required this.netEarningsCents,
    required this.pendingCents,
    required this.availableCents,
    required this.paidOutCents,
    required this.charges,
    required this.chargesTotal,
    this.source = '',
  });

  factory EarningsReport.fromJson(Map<String, dynamic> json) {
    final charges = (json['charges'] as List<dynamic>?)
            ?.map((e) => EarningsCharge.fromJson(e as Map<String, dynamic>))
            .toList() ??
        [];
    return EarningsReport(
      currency: json['currency'] as String? ?? '',
      netEarningsCents: (json['netEarningsCents'] as num?)?.toInt() ?? 0,
      pendingCents: (json['pendingCents'] as num?)?.toInt() ?? 0,
      availableCents: (json['availableCents'] as num?)?.toInt() ?? 0,
      paidOutCents: (json['paidOutCents'] as num?)?.toInt() ?? 0,
      charges: charges,
      // Fall back to the visible count for older responses without the field.
      chargesTotal: (json['chargesTotal'] as num?)?.toInt() ?? charges.length,
      source: json['source'] as String? ?? '',
    );
  }

  static EarningsReport empty() => EarningsReport(
        currency: '',
        netEarningsCents: 0,
        pendingCents: 0,
        availableCents: 0,
        paidOutCents: 0,
        charges: const [],
        chargesTotal: 0,
      );
}

class EarningsReportService {
  final ApiClient _client;

  EarningsReportService(this._client);

  /// [displayCurrency] is sent as `?display_currency=` only when non-empty —
  /// "" (native, the default) sends no such parameter at all.
  Future<EarningsReport> fetchReport(
    String appId, {
    String? from,
    String? to,
    int? limit,
    int? offset,
    String displayCurrency = '',
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    if (limit != null) queryParameters['limit'] = limit;
    if (offset != null) queryParameters['offset'] = offset;
    if (displayCurrency.isNotEmpty) {
      queryParameters['display_currency'] = displayCurrency;
    }
    final response = await _client.get(
      '/api/v1/apps/$appId/reports/earnings',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
    );
    return EarningsReport.fromJson(response.data as Map<String, dynamic>);
  }

  /// Fetches the CSV export of the earnings report through the authenticated
  /// [ApiClient] (Firebase Bearer token injected by the Dio interceptor).
  ///
  /// Returns the raw response bytes so the caller can trigger a client-side
  /// download without relying on an external browser navigation (which would
  /// 401 because it carries no auth header).
  /// [displayCurrency] is sent as `?display_currency=` only when non-empty
  /// (fix round 2, I2) -- see MrrReportService.fetchCsvBytes for why.
  Future<Uint8List> fetchCsvBytes(
    String appId, {
    String? from,
    String? to,
    String displayCurrency = '',
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{'format': 'csv'};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    if (displayCurrency.isNotEmpty) {
      queryParameters['display_currency'] = displayCurrency;
    }
    final response = await _client.get<List<int>>(
      '/api/v1/apps/$appId/reports/earnings',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(response.data ?? const <int>[]);
  }
}

/// Rows shown in the Earnings report's charge PREVIEW before "View all".
const int kEarningsChargesPreview = 8;

/// Rows per page on the dedicated Earnings charges detail screen.
const int kEarningsChargesPageSize = 50;

DateTime? _parseDate(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    return DateTime.parse(value);
  } catch (e) {
    debugPrint('[EarningsReportService] bad date: $value');
    return null;
  }
}
