import 'package:flutter/foundation.dart';

import '../core/network/api_client.dart';

/// How long a client may sit idle before it signs the user out.
///
/// Served by `GET /me` so it can be changed with a backend env var and a
/// restart. Compiling it into the app would mean an app release and a full
/// rollout to adjust a security control — and the APK cannot be hot-fixed at
/// all, so the number would in practice never change.
@immutable
class SessionPolicy {
  final Duration idleTimeout;
  final Duration warnBefore;

  const SessionPolicy({required this.idleTimeout, required this.warnBefore});

  /// The policy used when the server has not told us one.
  ///
  /// A timeout, never "unlimited". If `/me` fails — the backend is down, the
  /// deploy is older than this feature, the network is gone — the control must
  /// still apply. Treating "no policy" as "no timeout" would mean an outage
  /// silently removes a security control, which is the failure mode that makes
  /// server-driven config dangerous.
  static const fallback = SessionPolicy(
    idleTimeout: Duration(minutes: 30),
    warnBefore: Duration(seconds: 60),
  );

  /// Parses the `session_policy` block of `/me`.
  ///
  /// Any value that cannot be honoured falls back rather than being used: a
  /// zero or negative timeout reads as "never sign out", and a warning longer
  /// than the timeout would fire on every interaction and train people to
  /// dismiss it.
  factory SessionPolicy.fromJson(Map<String, dynamic>? json) {
    if (json == null) return fallback;

    final minutes = (json['idle_timeout_minutes'] as num?)?.toInt() ?? 0;
    final warnSeconds = (json['warn_before_seconds'] as num?)?.toInt() ?? -1;

    final timeout = minutes > 0
        ? Duration(minutes: minutes)
        : fallback.idleTimeout;

    var warn = warnSeconds >= 0
        ? Duration(seconds: warnSeconds)
        : fallback.warnBefore;
    if (warn >= timeout) warn = fallback.warnBefore;
    if (warn >= timeout) warn = Duration.zero;

    return SessionPolicy(idleTimeout: timeout, warnBefore: warn);
  }

  @override
  bool operator ==(Object other) =>
      other is SessionPolicy &&
      other.idleTimeout == idleTimeout &&
      other.warnBefore == warnBefore;

  @override
  int get hashCode => Object.hash(idleTimeout, warnBefore);

  @override
  String toString() =>
      'SessionPolicy(idle: $idleTimeout, warn: $warnBefore)';
}

/// Talks to the two session endpoints: the policy on `/me`, and the
/// server-side revoke on `/auth/logout`.
class SessionService {
  final ApiClient _client;

  SessionService(this._client);

  /// Fetches the session policy. Never throws — a failure yields the fallback,
  /// because the caller's only sensible response to "we could not ask" is to
  /// apply the conservative default anyway.
  Future<SessionPolicy> fetchPolicy() async {
    try {
      final response = await _client.get('/api/v1/me');
      final data = response.data as Map<String, dynamic>?;
      return SessionPolicy.fromJson(
          data?['session_policy'] as Map<String, dynamic>?);
    } catch (e) {
      debugPrint('[SessionService] could not fetch the session policy: $e');
      return SessionPolicy.fallback;
    }
  }

  /// Revokes the caller's refresh tokens server-side.
  ///
  /// Nothing called this until 2026-12-25: sign-out ran `FirebaseAuth.signOut()`
  /// alone, which clears local credentials and leaves the refresh token valid
  /// at Firebase. The endpoint, its tests and its audit row all existed with no
  /// caller.
  ///
  /// Returns whether the revoke succeeded. **The caller must sign out either
  /// way** — see [AuthProvider.signOut]. Blocking sign-out on a server response
  /// would mean a dead backend leaves people permanently signed in, inverting
  /// the control it is meant to enforce.
  Future<bool> revoke() async {
    try {
      await _client.post('/api/v1/auth/logout');
      return true;
    } catch (e) {
      debugPrint('[SessionService] server-side revoke failed: $e');
      return false;
    }
  }
}
