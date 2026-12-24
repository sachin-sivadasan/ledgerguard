import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// The result of minting an app's webhook URL token.
///
/// [token] is the plaintext, and this is the ONLY time it exists outside the
/// developer's clipboard — the server stores a SHA-256 and cannot return it
/// again (F74). Nothing here persists it: showing it once and forgetting it is
/// the design, not a limitation to work around.
@immutable
class WebhookTokenMint {
  final String token;
  final String webhookUrl;
  final String note;

  const WebhookTokenMint({
    required this.token,
    required this.webhookUrl,
    required this.note,
  });

  factory WebhookTokenMint.fromJson(Map<String, dynamic> json) =>
      WebhookTokenMint(
        token: json['token'] as String? ?? '',
        webhookUrl: json['webhook_url'] as String? ?? '',
        note: json['note'] as String? ?? '',
      );
}

class WebhookTokenService {
  final ApiClient _client;

  WebhookTokenService(this._client);

  /// Mints (or re-mints) the app's webhook token.
  ///
  /// Re-minting REVOKES the previous URL — the server replaces the stored hash,
  /// and the old token is unrecoverable. The caller must say so before asking.
  ///
  /// Errors are rethrown rather than swallowed into a null. A failed mint that
  /// looked like success would leave the developer pasting a URL that resolves
  /// to nothing, and the failure is not visible anywhere else.
  Future<WebhookTokenMint> mint(String appId) async {
    final res = await _client.post('/api/v1/apps/$appId/webhook-token');
    final data = res.data;
    if (data is! Map<String, dynamic>) {
      throw DioException(
        requestOptions: res.requestOptions,
        message: 'unexpected response shape from webhook-token',
      );
    }
    return WebhookTokenMint.fromJson(data);
  }

  /// Revokes the app's token, stopping its URL working immediately.
  Future<void> revoke(String appId) async {
    await _client.delete('/api/v1/apps/$appId/webhook-token');
  }
}
