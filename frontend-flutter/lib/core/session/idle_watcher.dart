import 'dart:async';

import 'package:flutter/widgets.dart';

import '../../services/session_service.dart';

/// Signs the user out after a period with no interaction.
///
/// What this protects against is the unattended device: a laptop left open, a
/// shared machine, a browser tab forgotten on a Friday. It is **not** a defence
/// against a stolen token — a token in an attacker's hands never goes idle.
/// That case is covered by the one-hour token lifetime and by the server-side
/// revoke this performs on the way out.
///
/// Two mechanisms, because one of them does not work on its own:
///
///  * a **timer**, which handles a session idling while the app is in front of
///    you; and
///  * a **resume check**, which is what actually catches the overnight case.
///    Timers do not fire reliably in a backgrounded app or a throttled browser
///    tab, so a watcher built on the timer alone would let a laptop closed at
///    18:00 and reopened at 09:00 walk straight back into the dashboard.
class IdleWatcher with WidgetsBindingObserver {
  final SessionService _sessions;
  final Future<void> Function() _onTimeout;
  final void Function(Duration remaining)? _onWarn;
  final void Function()? _onWarnCleared;

  /// Injectable so tests do not wait in real time.
  final DateTime Function() _now;

  SessionPolicy _policy = SessionPolicy.fallback;
  DateTime _lastActivity;
  Timer? _warnTimer;
  Timer? _logoutTimer;
  bool _started = false;
  bool _firing = false;

  IdleWatcher({
    required SessionService sessions,
    required Future<void> Function() onTimeout,
    void Function(Duration remaining)? onWarn,
    void Function()? onWarnCleared,
    DateTime Function()? now,
  })  : _sessions = sessions,
        _onTimeout = onTimeout,
        _onWarn = onWarn,
        _onWarnCleared = onWarnCleared,
        _now = now ?? DateTime.now,
        _lastActivity = (now ?? DateTime.now)();

  SessionPolicy get policy => _policy;
  DateTime get lastActivity => _lastActivity;

  /// Begins watching. Fetches the policy, then arms the timers.
  ///
  /// The fetch cannot block the arming: if `/me` is slow or the backend is
  /// down, the watcher must already be running on the fallback rather than
  /// waiting, or an outage becomes an unlimited session.
  Future<void> start() async {
    if (_started) return;
    _started = true;
    WidgetsBinding.instance.addObserver(this);
    _arm();

    final fetched = await _sessions.fetchPolicy();
    if (!_started) return; // stopped while we were waiting
    if (fetched != _policy) {
      _policy = fetched;
      _arm();
    }
  }

  void stop() {
    if (!_started) return;
    _started = false;
    WidgetsBinding.instance.removeObserver(this);
    _warnTimer?.cancel();
    _logoutTimer?.cancel();
    _warnTimer = null;
    _logoutTimer = null;
  }

  /// Call on any user interaction.
  void recordActivity() {
    if (!_started || _firing) return;
    _lastActivity = _now();
    _onWarnCleared?.call();
    _arm();
  }

  /// Re-check on resume: the timers may not have run while backgrounded.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!_started || state != AppLifecycleState.resumed) return;
    if (idleFor() >= _policy.idleTimeout) {
      unawaited(_fire());
    } else {
      _arm();
    }
  }

  Duration idleFor() => _now().difference(_lastActivity);

  void _arm() {
    _warnTimer?.cancel();
    _logoutTimer?.cancel();
    if (!_started) return;

    final remaining = _policy.idleTimeout - idleFor();
    if (remaining <= Duration.zero) {
      unawaited(_fire());
      return;
    }

    final untilWarn = remaining - _policy.warnBefore;
    if (_onWarn != null && _policy.warnBefore > Duration.zero) {
      if (untilWarn <= Duration.zero) {
        _onWarn(remaining);
      } else {
        _warnTimer = Timer(untilWarn, () => _onWarn(_policy.warnBefore));
      }
    }
    _logoutTimer = Timer(remaining, () => unawaited(_fire()));
  }

  Future<void> _fire() async {
    if (_firing) return; // the timer and the resume check can race
    _firing = true;
    _warnTimer?.cancel();
    _logoutTimer?.cancel();
    try {
      await _onTimeout();
    } catch (e) {
      debugPrint('[IdleWatcher] sign-out failed: $e');
    } finally {
      _firing = false;
    }
  }
}
