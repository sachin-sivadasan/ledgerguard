import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';
import '../models/paginated_result.dart';
import '../models/payment_history_model.dart';
import '../models/risk_timeline_model.dart';
import '../models/subscription_model.dart';

/// Aggregate subscription counts computed server-side over ALL subscriptions
/// (GET /subscriptions/summary), so KPIs don't depend on how many pages are loaded.
/// Active/AtRisk/Churned partition the total by risk_state (SAFE / one|two-cycle-missed /
/// CHURNED).
class SubscriptionSummary {
  final int activeCount;
  final int atRiskCount;
  final int churnedCount;
  final int avgPriceCents;
  final int totalCount;

  const SubscriptionSummary({
    required this.activeCount,
    required this.atRiskCount,
    required this.churnedCount,
    required this.avgPriceCents,
    required this.totalCount,
  });

  factory SubscriptionSummary.fromJson(Map<String, dynamic> j) =>
      SubscriptionSummary(
        activeCount: (j['activeCount'] as num?)?.toInt() ?? 0,
        atRiskCount: (j['atRiskCount'] as num?)?.toInt() ?? 0,
        churnedCount: (j['churnedCount'] as num?)?.toInt() ?? 0,
        avgPriceCents: (j['avgPriceCents'] as num?)?.toInt() ?? 0,
        totalCount: (j['totalCount'] as num?)?.toInt() ?? 0,
      );
}

class SubscriptionService {
  final ApiClient _client;

  SubscriptionService(this._client);

  /// Fetches the server-side aggregate summary (all subscriptions for the app).
  Future<SubscriptionSummary?> fetchSummary(
    String appId, {
    CancelToken? cancelToken,
  }) async {
    try {
      final response = await _client.get(
        '/api/v1/apps/$appId/subscriptions/summary',
        cancelToken: cancelToken,
      );
      return SubscriptionSummary.fromJson(response.data as Map<String, dynamic>);
    } on DioException catch (e) {
      debugPrint('[SubscriptionService] summary error: ${e.response?.statusCode}');
      return null;
    }
  }

  Future<PaginatedResult<Subscription>> fetchSubscriptions(
    String appId, {
    int page = 1,
    int pageSize = 25,
    String? search,
    String? riskState, // server risk filter → ?risk_state=
    String? status, // server subscription-status filter → ?subscription_status=
    String? plan, // server plan filter → ?plan=
    CancelToken? cancelToken,
  }) async {
    try {
      final params = <String, dynamic>{'page': page, 'pageSize': pageSize};
      if (search != null && search.isNotEmpty) params['search'] = search;
      if (riskState != null && riskState.isNotEmpty) {
        params['risk_state'] = riskState;
      }
      if (status != null && status.isNotEmpty) {
        params['subscription_status'] = status;
      }
      if (plan != null && plan.isNotEmpty) params['plan'] = plan;
      final response = await _client.get(
        '/api/v1/apps/$appId/subscriptions',
        queryParameters: params,
        cancelToken: cancelToken,
      );
      final data = response.data;
      final list = data['subscriptions'] as List<dynamic>? ?? [];
      return PaginatedResult(
        items: list
            .map((json) => Subscription.fromJson(json as Map<String, dynamic>))
            .toList(),
        total: data['total'] as int? ?? list.length,
        page: data['page'] as int? ?? 1,
        pageSize: data['pageSize'] as int? ?? pageSize,
        totalPages: data['totalPages'] as int? ?? 1,
      );
    } on DioException catch (e) {
      // Propagate so the provider can (a) short-circuit superseded/cancelled requests via
      // its cancel guard, and (b) surface real failures as an error state instead of
      // silently rendering an empty list as "0 subscriptions".
      debugPrint('[SubscriptionService] error: ${e.response?.statusCode}');
      rethrow;
    }
  }

  Future<Subscription?> fetchSubscription(
      String appId, String subscriptionId) async {
    try {
      final response = await _client
          .get('/api/v1/apps/$appId/subscriptions/$subscriptionId');
      final data = response.data;
      final sub = data is Map<String, dynamic> && data.containsKey('subscription')
          ? data['subscription'] as Map<String, dynamic>
          : data as Map<String, dynamic>;
      return Subscription.fromJson(sub);
    } on DioException catch (e) {
      debugPrint('[SubscriptionService] fetchSubscription error: ${e.response?.statusCode}');
      return null;
    }
  }

  /// GET /api/v1/apps/{appId}/subscriptions/{id}/history
  ///
  /// Throws rather than returning an empty list: the detail screen must be able
  /// to tell "this subscription has no payments" from "the request failed", and
  /// show the second as an error instead of a reassuring empty state.
  Future<List<PaymentHistoryEntry>> fetchPaymentHistory(
    String appId,
    String subscriptionId, {
    int limit = 50,
    CancelToken? cancelToken,
  }) async {
    final response = await _client.get(
      '/api/v1/apps/$appId/subscriptions/$subscriptionId/history',
      queryParameters: {'limit': limit},
      cancelToken: cancelToken,
    );
    final data = response.data as Map<String, dynamic>;
    return (data['payments'] as List<dynamic>? ?? const [])
        .map((e) => PaymentHistoryEntry.fromJson(e as Map<String, dynamic>))
        .toList();
  }

  /// GET /api/v1/apps/{appId}/subscriptions/{id}/risk-timeline
  ///
  /// Throws on failure — see [fetchPaymentHistory]. An empty timeline is a real
  /// answer ("never left SAFE"), so it must not double as the failure signal.
  Future<List<RiskTimelineEntry>> fetchRiskTimeline(
    String appId,
    String subscriptionId, {
    CancelToken? cancelToken,
  }) async {
    final response = await _client.get(
      '/api/v1/apps/$appId/subscriptions/$subscriptionId/risk-timeline',
      cancelToken: cancelToken,
    );
    final data = response.data as Map<String, dynamic>;
    return (data['events'] as List<dynamic>? ?? const [])
        .map((e) => RiskTimelineEntry.fromJson(e as Map<String, dynamic>))
        .toList();
  }
}
