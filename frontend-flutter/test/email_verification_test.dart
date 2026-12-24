import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/providers/auth_provider.dart';

/// Nothing in this app ever sent a verification email, and `AuthUser` did not
/// carry the verified flag — so no account could ever become verified through
/// the product.
///
/// That is not cosmetic. Two things depend on it server-side:
///
///   * `FIREBASE_REQUIRE_EMAIL_VERIFIED` can never be turned on, because nobody
///     would pass it. Its own config comment says enabling it needs "the client
///     to send verification emails" first — which did not exist.
///   * `RequirePlatformAdmin` **hard-requires** a verified email, independently
///     of that flag. With no verification flow, the entire `/admin` surface —
///     including the audit reader — is reachable only if the operator verified
///     their address out of band.
void main() {
  group('AuthUser', () {
    test('carries the verified flag, because the admin gate turns on it', () {
      // A plain constructor rather than a Firebase User, which cannot be built
      // in a unit test without platform mocks.
      const unverified = AuthUser(
          uid: 'u1', email: 'a@example.com', name: 'A', emailVerified: false);
      const verified = AuthUser(
          uid: 'u2', email: 'b@example.com', name: 'B', emailVerified: true);

      expect(unverified.emailVerified, isFalse);
      expect(verified.emailVerified, isTrue);
    });

    test('defaults to NOT verified', () {
      const u = AuthUser(uid: 'u3', email: 'c@example.com', name: 'C');
      expect(u.emailVerified, isFalse,
          reason: 'an absent flag must mean unverified. Defaulting the other '
              'way would let the admin gate pass on a value nobody set — the '
              'same shape as Fee Guard\'s `?? true`, which showed a green '
              'audit verdict for an audit that never ran.');
    });
  });
}
