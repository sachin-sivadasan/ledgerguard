import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// A single churned store row in the Churn report.
class ChurnStore {
  final String domain;
  final String shopName;
  final int mrrLostCents;
  final DateTime? churnedDate;
  final int tenureDays;
  final String planName;

  ChurnStore({
    required this.domain,
    required this.shopName,
    required this.mrrLostCents,
    required this.churnedDate,
    required this.tenureDays,
    required this.planName,
  });

  factory ChurnStore.fromJson(Map<String, dynamic> json) {
    return ChurnStore(
      domain: json['domain'] as String? ?? '',
      shopName: json['shopName'] as String? ?? '',
      mrrLostCents: (json['mrrLostCents'] as num?)?.toInt() ?? 0,
      churnedDate: _parseDate(json['churnedDate'] as String?),
      tenureDays: (json['tenureDays'] as num?)?.toInt() ?? 0,
      planName: json['planName'] as String? ?? '',
    );
  }
}

/// A single point in the churn rate trend.
class ChurnTrendPoint {
  final DateTime date;
  final double churnRate;

  ChurnTrendPoint({required this.date, required this.churnRate});

  /// Null when the row carries no usable date.
  ///
  /// This defaulted to `DateTime.now()`, which puts a fabricated point at the
  /// right-hand edge of the trend — exactly where a reader looks for "now". A
  /// gap in the series is true; an invented datum is not. Callers drop nulls.
  static ChurnTrendPoint? fromJson(Map<String, dynamic> json) {
    final d = _parseDate(json['date'] as String?);
    if (d == null) return null;
    return ChurnTrendPoint(
      date: d,
      churnRate: ((json['churnRate'] as num?)?.toDouble() ?? 0).clamp(0.0, 1.0),
    );
  }
}

/// Full Churn report payload.
class ChurnReport {
  final String currency;

  /// Churn rate as a 0..1 decimal (e.g. 0.042 == 4.2%). Clamped to [0,1] in
  /// [fromJson] so the invariant holds regardless of producer.
  final double churnRate;
  final int churnedMrrLostCents;
  final int churnedCount;
  final List<ChurnTrendPoint> trend;
  final List<ChurnStore> stores;

  /// Full churned-store count before ?limit/?offset paging — drives the report
  /// preview's "View all N" affordance and the detail page's pagination.
  final int storesTotal;

  ChurnReport({
    required this.currency,
    required this.churnRate,
    required this.churnedMrrLostCents,
    required this.churnedCount,
    required this.trend,
    required this.stores,
    required this.storesTotal,
  });

  factory ChurnReport.fromJson(Map<String, dynamic> json) {
    final stores = (json['stores'] as List<dynamic>?)
            ?.map((e) => ChurnStore.fromJson(e as Map<String, dynamic>))
            .toList() ??
        [];
    return ChurnReport(
      currency: json['currency'] as String? ?? 'USD',
      churnRate: ((json['churnRate'] as num?)?.toDouble() ?? 0).clamp(0.0, 1.0),
      churnedMrrLostCents:
          (json['churnedMrrLostCents'] as num?)?.toInt() ?? 0,
      churnedCount: (json['churnedCount'] as num?)?.toInt() ?? 0,
      trend: (json['trend'] as List<dynamic>?)
              ?.map((e) =>
                  ChurnTrendPoint.fromJson(e as Map<String, dynamic>))
              .whereType<ChurnTrendPoint>()
              .toList() ??
          [],
      stores: stores,
      // Fall back to the visible count for older responses without the field.
      storesTotal: (json['storesTotal'] as num?)?.toInt() ?? stores.length,
    );
  }

  static ChurnReport empty() => ChurnReport(
        currency: 'USD',
        churnRate: 0,
        churnedMrrLostCents: 0,
        churnedCount: 0,
        trend: const [],
        stores: const [],
        storesTotal: 0,
      );
}

class ChurnService {
  final ApiClient _client;

  ChurnService(this._client);

  Future<ChurnReport> fetchReport(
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
      '/api/v1/apps/$appId/reports/churn',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
    );
    return ChurnReport.fromJson(response.data as Map<String, dynamic>);
  }

  /// Fetches the CSV export of the churned stores through the authenticated
  /// [ApiClient] (Firebase Bearer token injected by the Dio interceptor).
  ///
  /// Returns the raw response bytes so the caller can trigger a client-side
  /// download without relying on an external browser navigation (which would
  /// 401 because it carries no auth header).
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
      '/api/v1/apps/$appId/reports/churn',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(response.data ?? const <int>[]);
  }
}

/// Rows shown in the Churn report's churned-stores PREVIEW before "View all".
const int kChurnStoresPreview = 8;

/// Rows per page on the dedicated Churn stores detail screen.
const int kChurnStoresPageSize = 50;

DateTime? _parseDate(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    return DateTime.parse(value);
  } catch (e) {
    debugPrint('[ChurnService] bad date: $value');
    return null;
  }
}
