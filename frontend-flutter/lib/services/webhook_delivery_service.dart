import 'package:dio/dio.dart';

import '../core/network/api_client.dart';
import '../models/webhook_model.dart';

/// Fetches the Webhooks page's delivery list, following
/// [ChurnService]/`RevenueAtRiskService`'s shape: one app-scoped GET with
/// date/status/source filters, server-paged, server-computed headline
/// figures.
class WebhookDeliveryService {
  final ApiClient _client;

  WebhookDeliveryService(this._client);

  Future<WebhookDeliveriesReport> fetchDeliveries(
    String appId, {
    String? from,
    String? to,
    WebhookStatus? status,
    WebhookSource? source,
    int? limit,
    int? offset,
    CancelToken? cancelToken,
  }) async {
    final queryParameters = <String, dynamic>{};
    if (from != null) queryParameters['from'] = from;
    if (to != null) queryParameters['to'] = to;
    if (status != null) {
      queryParameters['status'] =
          status == WebhookStatus.success ? 'success' : 'failed';
    }
    if (source != null) {
      // WebhookSource has only one value on this app-scoped page (I2) —
      // see WebhookSource's doc for why Razorpay was removed rather than
      // kept as a filter value that could never match.
      queryParameters['source'] = switch (source) {
        WebhookSource.shopify => 'shopify',
      };
    }
    if (limit != null) queryParameters['limit'] = limit;
    if (offset != null) queryParameters['offset'] = offset;

    final response = await _client.get(
      '/api/v1/apps/$appId/webhook-deliveries',
      queryParameters: queryParameters,
      cancelToken: cancelToken,
    );
    return WebhookDeliveriesReport.fromJson(
        response.data as Map<String, dynamic>);
  }
}
