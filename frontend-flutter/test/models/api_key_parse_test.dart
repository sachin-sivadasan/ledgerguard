import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/api_key_model.dart';

void main() {
  group('ApiKey.fromJson', () {
    test('parses what the server actually returns', () {
      final key = ApiKey.fromJson({
        'id': '7f3c2b11-0000-4000-8000-000000000001',
        'name': 'Production Key',
        'key_prefix': 'lgk_7f3c2b11...',
        'created_at': '2026-06-15T12:00:00Z',
        'last_used_at': '2026-06-20T09:30:00Z',
      });

      expect(key.id, '7f3c2b11-0000-4000-8000-000000000001');
      expect(key.name, 'Production Key');
      expect(key.keyPrefix, 'lgk_7f3c2b11...');
      expect(key.createdAt.toUtc().year, 2026);
      expect(key.lastUsedAt!.toUtc().day, 20);
    });

    test('a never-used key has a null lastUsedAt, not a zero date', () {
      final key = ApiKey.fromJson({
        'id': 'k1',
        'name': 'Fresh',
        'key_prefix': 'lgk_k1...',
        'created_at': '2026-06-15T12:00:00Z',
        'last_used_at': null,
      });

      // The screen prints "Never used" on null. A zero date would render as a
      // 1970 timestamp and read as a real last-use.
      expect(key.lastUsedAt, isNull);
    });

    test('the prefix is never the secret', () {
      // key_prefix is a display fragment. The full secret comes back exactly
      // once, from create, and is not on this model at all — the page used to
      // mint one locally on every copy press, which authenticated nothing (F18).
      final key = ApiKey.fromJson({
        'id': 'k1',
        'name': 'Fresh',
        'key_prefix': 'lgk_k1...',
        'created_at': '2026-06-15T12:00:00Z',
      });

      expect(key.keyPrefix.endsWith('...'), isTrue,
          reason: 'a truncated prefix, not a usable key');
    });

    test('a malformed created_at does not throw', () {
      // The list is rendered directly from this; one bad row must not take the
      // whole page down.
      final key = ApiKey.fromJson({
        'id': 'k1',
        'name': 'Odd',
        'key_prefix': 'lgk_k1...',
        'created_at': 'not-a-date',
      });

      expect(key.createdAt.millisecondsSinceEpoch, 0);
    });
  });
}
