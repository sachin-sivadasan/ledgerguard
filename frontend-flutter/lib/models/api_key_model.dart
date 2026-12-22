/// A key the server knows about.
///
/// There is no `revoked` member and no `permissions` list, deliberately. The
/// API returns active keys only — revoking deletes the key from the response
/// rather than marking it — and it has no concept of per-key permissions. Both
/// existed on the mock model and neither was ever real, so rendering them was
/// inventing a capability (F18).
class ApiKey {
  final String id;
  final String name;
  final String keyPrefix;
  final DateTime createdAt;
  final DateTime? lastUsedAt;

  const ApiKey({
    required this.id,
    required this.name,
    required this.keyPrefix,
    required this.createdAt,
    this.lastUsedAt,
  });

  factory ApiKey.fromJson(Map<String, dynamic> json) {
    return ApiKey(
      id: json['id'] as String? ?? '',
      name: json['name'] as String? ?? '',
      // A display fragment, never the secret. The secret is returned once, by
      // create, and is not recoverable afterwards.
      keyPrefix: json['key_prefix'] as String? ?? '',
      createdAt: DateTime.tryParse(json['created_at'] as String? ?? '') ??
          DateTime.fromMillisecondsSinceEpoch(0),
      lastUsedAt: json['last_used_at'] == null
          ? null
          : DateTime.tryParse(json['last_used_at'] as String),
    );
  }

  ApiKey copyWith({DateTime? lastUsedAt}) {
    return ApiKey(
      id: id,
      name: name,
      keyPrefix: keyPrefix,
      createdAt: createdAt,
      lastUsedAt: lastUsedAt ?? this.lastUsedAt,
    );
  }
}
