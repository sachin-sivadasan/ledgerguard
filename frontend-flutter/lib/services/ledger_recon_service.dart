import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// One month of the ledger reconciliation: does gross == net + revenue share +
/// processing? The residual is whatever those three buckets don't account for.
class ReconMonth {
  final String month;
  final int grossCents;
  final int netCents;
  final int revenueShareCents;
  final int processingCents;
  final int accountedCents;
  final double processingPct;
  final bool processingSuspect;
  final int residualCents;
  final int txCount;
  final bool reconciled;

  /// F58 (audit 2026-12-30): true when the backend's transaction query for this
  /// month errored. Every other field on this row is zero/absent — NOT a
  /// measured "no activity this month". This used to be a bare `continue` that
  /// dropped the month from the response entirely, so the report silently
  /// shrank its own range and could still read "reconciled" over fewer rows —
  /// on the one report whose purpose is proving the money ties out. The
  /// backend now includes the month and flags it; the UI must show it as a
  /// failure, not as a clean or empty month.
  final bool queryFailed;

  const ReconMonth({
    required this.month,
    required this.grossCents,
    required this.netCents,
    required this.revenueShareCents,
    required this.processingCents,
    required this.accountedCents,
    required this.processingPct,
    required this.processingSuspect,
    required this.residualCents,
    required this.txCount,
    required this.reconciled,
    required this.queryFailed,
  });

  factory ReconMonth.fromJson(Map<String, dynamic> json) => ReconMonth(
        month: json['month'] as String? ?? '',
        grossCents: (json['gross_cents'] as num?)?.toInt() ?? 0,
        netCents: (json['net_cents'] as num?)?.toInt() ?? 0,
        revenueShareCents: (json['revenue_share_cents'] as num?)?.toInt() ?? 0,
        processingCents: (json['processing_cents'] as num?)?.toInt() ?? 0,
        accountedCents: (json['accounted_cents'] as num?)?.toInt() ?? 0,
        processingPct: (json['processing_pct'] as num?)?.toDouble() ?? 0,
        processingSuspect: json['processing_suspect'] as bool? ?? false,
        residualCents: (json['residual_cents'] as num?)?.toInt() ?? 0,
        txCount: (json['tx_count'] as num?)?.toInt() ?? 0,
        reconciled: json['reconciled'] as bool? ?? true,
        queryFailed: json['query_failed'] as bool? ?? false,
      );
}

class ReconReport {
  final String currency;
  final int totalGrossCents;
  final int totalNetCents;
  final int totalRevenueShareCents;
  final int totalProcessingCents;
  final int residualCents;
  final bool reconciled;
  final int monthsReconciled;
  final int monthsFlagged;
  final int monthsAudited;
  final int monthsFailed;
  final List<ReconMonth> months;

  const ReconReport({
    required this.currency,
    required this.totalGrossCents,
    required this.totalNetCents,
    required this.totalRevenueShareCents,
    required this.totalProcessingCents,
    required this.residualCents,
    required this.reconciled,
    required this.monthsReconciled,
    required this.monthsFlagged,
    required this.monthsAudited,
    required this.monthsFailed,
    required this.months,
  });

  factory ReconReport.fromJson(Map<String, dynamic> json) => ReconReport(
        currency: json['currency'] as String? ?? '',
        totalGrossCents: (json['total_gross_cents'] as num?)?.toInt() ?? 0,
        totalNetCents: (json['total_net_cents'] as num?)?.toInt() ?? 0,
        totalRevenueShareCents:
            (json['total_revenue_share_cents'] as num?)?.toInt() ?? 0,
        totalProcessingCents:
            (json['total_processing_cents'] as num?)?.toInt() ?? 0,
        residualCents: (json['residual_cents'] as num?)?.toInt() ?? 0,
        reconciled: json['reconciled'] as bool? ?? true,
        monthsReconciled: (json['months_reconciled'] as num?)?.toInt() ?? 0,
        monthsFlagged: (json['months_flagged'] as num?)?.toInt() ?? 0,
        monthsAudited: (json['months_audited'] as num?)?.toInt() ?? 0,
        monthsFailed: (json['months_failed'] as num?)?.toInt() ?? 0,
        months: (json['months'] as List<dynamic>?)
                ?.map((e) => ReconMonth.fromJson(e as Map<String, dynamic>))
                .toList() ??
            const [],
      );

  static ReconReport empty() => const ReconReport(
        currency: '',
        totalGrossCents: 0,
        totalNetCents: 0,
        totalRevenueShareCents: 0,
        totalProcessingCents: 0,
        residualCents: 0,
        reconciled: true,
        monthsReconciled: 0,
        monthsFlagged: 0,
        monthsAudited: 0,
        monthsFailed: 0,
        months: [],
      );
}

class LedgerReconService {
  final ApiClient _client;

  LedgerReconService(this._client);

  Future<ReconReport> fetchReport(String appId,
      {int months = 6, CancelToken? cancelToken}) async {
    final response = await _client.get(
      '/api/v1/apps/$appId/reports/ledger-reconciliation',
      queryParameters: {'months': months},
      cancelToken: cancelToken,
    );
    return ReconReport.fromJson(response.data as Map<String, dynamic>);
  }

  Future<Uint8List> fetchCsvBytes(String appId,
      {int months = 6, CancelToken? cancelToken}) async {
    final response = await _client.get<List<int>>(
      '/api/v1/apps/$appId/reports/ledger-reconciliation',
      queryParameters: {'months': months, 'format': 'csv'},
      cancelToken: cancelToken,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(response.data ?? const <int>[]);
  }
}
