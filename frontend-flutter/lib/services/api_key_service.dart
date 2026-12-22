import 'package:dio/dio.dart';

import '../core/network/api_client.dart';
import '../models/api_key_model.dart';

/// Talks to the real API-key CRUD at /api/v1/api-keys.
///
/// Until F18 was fixed this page had no client at all: ApiKeyProvider held an
/// in-memory list seeded from mock_api_keys and minted an `lg_live_` prefix
/// locally, so a developer could "create" a key, see it listed, copy a string
/// that authenticated nothing, and never learn it was not real. The backend CRUD
/// below existed and was tested the whole time; nothing called it.
///
/// Two contract facts the fake version got wrong, and that the UI has to respect:
///
///  * **The full key is returned exactly once, by create.** There is no endpoint
///    that reveals it again — only a display prefix. The fake `copyKey` returned
///    a freshly-made string on every call.
///  * **List returns active keys only.** A revoked key is gone from the response,
///    not marked revoked, so there is no "revoked" state to render.
class ApiKeyService {
  final ApiClient _client;

  ApiKeyService(this._client);

  /// GET /api/v1/api-keys — active keys only.
  Future<List<ApiKey>> list({CancelToken? cancelToken}) async {
    final response = await _client.get<Map<String, dynamic>>(
      '/api/v1/api-keys',
      cancelToken: cancelToken,
    );

    final data = response.data;
    if (data == null) return const [];

    final raw = data['api_keys'] as List<dynamic>? ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(ApiKey.fromJson)
        .toList(growable: false);
  }

  /// POST /api/v1/api-keys. Returns the created key AND its full secret, which
  /// is the only time the secret is ever available.
  ///
  /// The server restricts this to the account OWNER and returns 403 otherwise;
  /// the caller surfaces that rather than pretending the key was made.
  Future<CreatedApiKey> create({
    required String name,
    int? rateLimitPerMinute,
    CancelToken? cancelToken,
  }) async {
    final response = await _client.post<Map<String, dynamic>>(
      '/api/v1/api-keys',
      data: {
        'name': name,
        'rate_limit_per_minute': ?rateLimitPerMinute,
      },
      cancelToken: cancelToken,
    );

    final data = response.data;
    if (data == null) {
      throw StateError('create returned no body');
    }

    final keyJson = data['api_key'] as Map<String, dynamic>?;
    if (keyJson == null) {
      throw StateError('create returned no api_key');
    }

    return CreatedApiKey(
      key: ApiKey.fromJson(keyJson),
      // Null rather than an empty string: the caller must be able to tell
      // "the server did not send a secret" from "the secret is blank".
      fullKey: data['full_key'] as String?,
    );
  }

  /// DELETE /api/v1/api-keys/{id}. The key disappears from list(); it is not
  /// returned with a revoked status.
  Future<void> revoke(String id, {CancelToken? cancelToken}) async {
    await _client.delete<void>(
      '/api/v1/api-keys/$id',
      cancelToken: cancelToken,
    );
  }
}

/// A newly created key plus its one-time secret.
class CreatedApiKey {
  final ApiKey key;

  /// The full secret, available only on the create response. Null means the
  /// server did not return one, which the UI must say rather than hide.
  final String? fullKey;

  const CreatedApiKey({required this.key, required this.fullKey});
}
