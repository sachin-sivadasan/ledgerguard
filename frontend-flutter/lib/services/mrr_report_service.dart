import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// A single plan row in the MRR report.
class MrrPlan {
  final String planName;
  final int activeSubs;
  final int mrrCents;

  /// Share of total MRR as a 0..1 decimal. Clamped to [0,1] in [fromJson].
  final double pctOfTotal;

  MrrPlan({
    required this.planName,
    required this.activeSubs,
    required this.mrrCents,
    required this.pctOfTotal,
  });

  factory MrrPlan.fromJson(Map<String, dynamic> json) {
    return MrrPlan(
      planName: json['planName'] as String? ?? '',
      activeSubs: (json['activeSubs'] as num?)?.toInt() ?? 0,
      mrrCents: (json['mrrCents'] as num?)?.toInt() ?? 0,
      pctOfTotal:
          ((json['pctOfTotal'] as num?)?.toDouble() ?? 0).clamp(0.0, 1.0),
    );
  }
}

/// A single point in the MRR trend.
class MrrTrendPoint {
  final DateTime date;
  final int mrrCents;

  MrrTrendPoint({required this.date, required this.mrrCents});

  /// Null when the row carries no usable date.
  ///
  /// This defaulted to `DateTime.now()`, which puts a fabricated point at the
  /// right-hand edge of the trend — exactly where a reader looks for "now". A
  /// gap in the series is true; an invented datum is not. Callers drop nulls.
  static MrrTrendPoint? fromJson(Map<String, dynamic> json) {
    final d = _parseDate(json['date'] as String?);
    if (d == null) return null;
    return MrrTrendPoint(
      date: d,
      mrrCents: (json['mrrCents'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Full MRR report payload.
class MrrReport {
  final String currency;
  final int mrrCents;

  /// Signed growth ratio of MRR vs the start of the selected range
  /// ((latest − baseline) / baseline; e.g. 0.062 == +6.2%). Can be negative or
  /// >1 — NOT clamped; it is a growth ratio, not a rate. 0 when <2 snapshots.
  final double momChangePct;
  final int newMrrCents;
  final int churnedMrrCents;
  final List<MrrTrendPoint> trend;
  final List<MrrPlan> plans;

  /// The basis of a `?display_currency=` conversion: "" on a native response.
  /// camelCase on the wire (`rateDate`/`source`), matching this struct's own
  /// neighbours — a deliberate difference from the metrics endpoint's
  /// snake_case (fix round 1 ruling on the backend).
  final String rateDate;
  final String source;

  MrrReport({
    required this.currency,
    required this.mrrCents,
    required this.momChangePct,
    required this.newMrrCents,
    required this.churnedMrrCents,
    required this.trend,
    required this.plans,
    this.rateDate = '',
    this.source = '',
  });

  factory MrrReport.fromJson(Map<String, dynamic> json) {
    return MrrReport(
      currency: json['currency'] as String? ?? '',
      mrrCents: (json['mrrCents'] as num?)?.toInt() ?? 0,
      // Signed growth ratio — do NOT clamp.
      momChangePct: (json['momChangePct'] as num?)?.toDouble() ?? 0,
      newMrrCents: (json['newMrrCents'] as num?)?.toInt() ?? 0,
      churnedMrrCents: (json['churnedMrrCents'] as num?)?.toInt() ?? 0,
      trend: (json['trend'] as List<dynamic>?)
              ?.map((e) => MrrTrendPoint.fromJson(e as Map<String, dynamic>))
              .whereType<MrrTrendPoint>()
              .whereType<MrrTrendPoint>()
              .toList() ??
          [],
      plans: (json['plans'] as List<dynamic>?)
              ?.map((e) => MrrPlan.fromJson(e as Map<String, dynamic>))
              .toList() ??
          [],
      rateDate: json['rateDate'] as String? ?? '',
      source: json['source'] as String? ?? '',
    );
  }

  static MrrReport empty() => MrrReport(
        currency: '',
        mrrCents: 0,
        momChangePct: 0,
        newMrrCents: 0,
        churnedMrrCents: 0,
        trend: const [],
        plans: const [],
      );
}

class MrrReportService {
  final ApiClient _client;

  MrrReportService(this._client);

  /// [displayCurrency] is sent as `?display_currency=` only when non-empty —
  /// "" (native, the default) sends no such parameter at all.
  Future<MrrReport> fetchReport(
    String appId, {
    String? from,
    String? to,
    String displayCurrency = '',
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    if (displayCurrency.isNotEmpty) {
      queryParameters['display_currency'] = displayCurrency;
    }
    final response = await _client.get(
      '/api/v1/apps/$appId/reports/mrr',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
    );
    return MrrReport.fromJson(response.data as Map<String, dynamic>);
  }

  /// Fetches the CSV export of the MRR report through the authenticated
  /// [ApiClient] (Firebase Bearer token injected by the Dio interceptor).
  ///
  /// Returns the raw response bytes so the caller can trigger a client-side
  /// download without relying on an external browser navigation (which would
  /// 401 because it carries no auth header).
  /// [displayCurrency] is sent as `?display_currency=` only when non-empty
  /// (fix round 2, I2) -- the backend's "currency"/"rateDate" CSV columns
  /// appear only when it's present, so a CSV downloaded from a screen
  /// showing converted figures must carry the same conversion, not a
  /// silently-native file exported from under a ₹-labelled screen.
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
      '/api/v1/apps/$appId/reports/mrr',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(response.data ?? const <int>[]);
  }
}

DateTime? _parseDate(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    return DateTime.parse(value);
  } catch (e) {
    debugPrint('[MrrReportService] bad date: $value');
    return null;
  }
}
