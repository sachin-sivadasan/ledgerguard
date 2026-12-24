import 'dart:async';

import 'package:fake_async/fake_async.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/session/idle_watcher.dart';
import 'package:ledgerguard_flutter/services/session_service.dart';

/// A SessionService whose policy fetch never completes — a backend that hangs
/// rather than refusing, which is the case that matters: a refusal returns the
/// fallback immediately, a hang returns nothing at all.
class _HangingSessions implements SessionService {
  @override
  Future<SessionPolicy> fetchPolicy() => Completer<SessionPolicy>().future;
  @override
  Future<bool> revoke() async => true;
}

/// A SessionService that answers from memory.
class _FakeSessions implements SessionService {
  final SessionPolicy? policy;
  int revokes = 0;
  _FakeSessions({this.policy});

  @override
  Future<SessionPolicy> fetchPolicy() async =>
      policy ?? SessionPolicy.fallback;

  @override
  Future<bool> revoke() async {
    revokes++;
    return true;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('SessionPolicy', () {
    test('a missing block falls back to a timeout, never to unlimited', () {
      expect(SessionPolicy.fromJson(null), SessionPolicy.fallback);
      expect(SessionPolicy.fallback.idleTimeout.inMinutes, 30);
    });

    test('zero and negative timeouts fall back rather than disabling', () {
      for (final bad in [0, -1, -999]) {
        final p = SessionPolicy.fromJson({'idle_timeout_minutes': bad});
        expect(p.idleTimeout, SessionPolicy.fallback.idleTimeout,
            reason: 'idle_timeout_minutes=$bad produced ${p.idleTimeout}. A '
                'non-positive timeout reads as "never sign out", so a typo in '
                'a compose file would silently remove the control.');
      }
    });

    test('a warning longer than the timeout is not honoured', () {
      // Would otherwise fire on every single interaction and train the user to
      // dismiss it.
      final p = SessionPolicy.fromJson(
          {'idle_timeout_minutes': 1, 'warn_before_seconds': 600});
      expect(p.warnBefore, lessThan(p.idleTimeout));
    });

    test('a valid policy is used as given', () {
      final p = SessionPolicy.fromJson(
          {'idle_timeout_minutes': 15, 'warn_before_seconds': 30});
      expect(p.idleTimeout, const Duration(minutes: 15));
      expect(p.warnBefore, const Duration(seconds: 30));
    });
  });

  group('IdleWatcher', () {
    test('signs out once the idle period has elapsed', () {
      FakeAsync().run((async) {
        var now = DateTime(2026, 12, 25, 12, 0);
        var signedOut = 0;
        final w = IdleWatcher(
          sessions: _FakeSessions(
              policy: const SessionPolicy(
                  idleTimeout: Duration(minutes: 10),
                  warnBefore: Duration(minutes: 1))),
          onTimeout: () async => signedOut++,
          now: () => now,
        );
        w.start();
        async.flushMicrotasks();

        // The injected clock moves with the fake timers, or idleFor() and the
        // Timer disagree and the test proves nothing about either.
        for (var i = 0; i < 11; i++) {
          now = now.add(const Duration(minutes: 1));
          async.elapse(const Duration(minutes: 1));
        }
        expect(signedOut, 1);
        w.stop();
      });
    });

    test('interaction postpones the sign-out', () {
      FakeAsync().run((async) {
        var now = DateTime(2026, 12, 25, 12, 0);
        var signedOut = 0;
        final w = IdleWatcher(
          sessions: _FakeSessions(
              policy: const SessionPolicy(
                  idleTimeout: Duration(minutes: 10),
                  warnBefore: Duration(minutes: 1))),
          onTimeout: () async => signedOut++,
          now: () => now,
        );
        w.start();
        async.flushMicrotasks();

        void tick(int minutes) {
          for (var i = 0; i < minutes; i++) {
            now = now.add(const Duration(minutes: 1));
            async.elapse(const Duration(minutes: 1));
          }
        }

        tick(9);
        expect(signedOut, 0);
        w.recordActivity();
        tick(9);
        expect(signedOut, 0, reason: 'activity should have reset the timer');
        tick(2);
        expect(signedOut, 1);
        w.stop();
      });
    });

    // The warning had no test, which is how it came to be an optional
    // callback that nothing passed: the watcher worked, every test passed, and
    // the feature silently signed people out mid-sentence.
    test('warns before signing out, then signs out', () {
      FakeAsync().run((async) {
        var now = DateTime(2026, 12, 25, 12, 0);
        final warnings = <Duration>[];
        var signedOut = 0;
        final w = IdleWatcher(
          sessions: _FakeSessions(
              policy: const SessionPolicy(
                  idleTimeout: Duration(minutes: 10),
                  warnBefore: Duration(minutes: 2))),
          onTimeout: () async => signedOut++,
          onWarn: warnings.add,
          now: () => now,
        );
        w.start();
        async.flushMicrotasks();

        void tick(int minutes) {
          for (var i = 0; i < minutes; i++) {
            now = now.add(const Duration(minutes: 1));
            async.elapse(const Duration(minutes: 1));
          }
        }

        tick(7);
        expect(warnings, isEmpty, reason: 'too early to warn');
        tick(1); // 8 of 10 — two minutes left
        expect(warnings, hasLength(1), reason: 'the warning should have fired');
        expect(signedOut, 0, reason: 'warning is not sign-out');
        tick(3);
        expect(signedOut, 1);
        w.stop();
      });
    });

    test('activity after the warning clears it and cancels the sign-out', () {
      FakeAsync().run((async) {
        var now = DateTime(2026, 12, 25, 12, 0);
        var cleared = 0;
        var signedOut = 0;
        final w = IdleWatcher(
          sessions: _FakeSessions(
              policy: const SessionPolicy(
                  idleTimeout: Duration(minutes: 10),
                  warnBefore: Duration(minutes: 2))),
          onTimeout: () async => signedOut++,
          onWarn: (_) {},
          onWarnCleared: () => cleared++,
          now: () => now,
        );
        w.start();
        async.flushMicrotasks();

        for (var i = 0; i < 9; i++) {
          now = now.add(const Duration(minutes: 1));
          async.elapse(const Duration(minutes: 1));
        }
        w.recordActivity();
        expect(cleared, greaterThan(0),
            reason: 'the warning must come down when the user returns, or it '
                'sits there contradicting what is happening');
        for (var i = 0; i < 5; i++) {
          now = now.add(const Duration(minutes: 1));
          async.elapse(const Duration(minutes: 1));
        }
        expect(signedOut, 0, reason: 'activity cancels the pending sign-out');
        w.stop();
      });
    });

    // The one that matters. A laptop closed at 18:00 and reopened at 09:00 runs
    // no timers in between; a watcher built on the timer alone walks straight
    // back into the dashboard.
    //
    // Two independent paths produce this: the explicit check in
    // didChangeAppLifecycleState, and _arm() firing when the remaining time is
    // already negative. Removing EITHER one keeps this test green — removing
    // both turns it red, which is how the redundancy was confirmed rather than
    // assumed. Do not "simplify" by deleting one and conclude it is covered.
    test('resuming after a long background signs out immediately', () async {
      var now = DateTime(2026, 12, 25, 18, 0);
      var signedOut = 0;
      final w = IdleWatcher(
        sessions: _FakeSessions(
            policy: const SessionPolicy(
                idleTimeout: Duration(minutes: 30),
                warnBefore: Duration(minutes: 1))),
        onTimeout: () async => signedOut++,
        now: () => now,
      );
      await w.start();

      // Overnight, with no timer ticks at all.
      now = DateTime(2026, 12, 26, 9, 0);
      w.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);

      expect(signedOut, 1,
          reason: 'the resume check is what catches a backgrounded app; '
              'timers do not fire reliably there');
      w.stop();
    });

    // There is no retry, and there must not be: the timer and the resume check
    // can both decide to fire, and a second sign-out means a second
    // POST /auth/logout carrying a token that is already dead — a 401 and an
    // error in the log that reads like a defect during an incident.
    test('signs out once even when the timer and the resume check both fire',
        () async {
      var now = DateTime(2026, 12, 25, 18, 0);
      var signedOut = 0;
      final gate = Completer<void>();
      final w = IdleWatcher(
        sessions: _FakeSessions(
            policy: const SessionPolicy(
                idleTimeout: Duration(minutes: 30),
                warnBefore: Duration(minutes: 1))),
        onTimeout: () async {
          signedOut++;
          await gate.future; // hold the first sign-out open
        },
        now: () => now,
      );
      await w.start();

      now = DateTime(2026, 12, 26, 9, 0);
      w.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);
      // A second resume while the first sign-out is still running.
      w.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);

      gate.complete();
      await Future<void>.delayed(Duration.zero);

      expect(signedOut, 1,
          reason: 'a second concurrent fire would sign out twice');
      w.stop();
    });

    test('a stopped watcher does not fire', () async {
      // Manual sign-out stops the watcher. A pending timer must not resurrect
      // it and sign out a user who is already gone.
      var now = DateTime(2026, 12, 25, 18, 0);
      var signedOut = 0;
      final w = IdleWatcher(
        sessions: _FakeSessions(
            policy: const SessionPolicy(
                idleTimeout: Duration(minutes: 30),
                warnBefore: Duration(minutes: 1))),
        onTimeout: () async => signedOut++,
        now: () => now,
      );
      await w.start();
      w.stop();

      now = DateTime(2026, 12, 26, 9, 0);
      w.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);

      expect(signedOut, 0,
          reason: 'a stopped watcher must stay stopped');
    });

    test('resuming within the window does not sign out', () async {
      var now = DateTime(2026, 12, 25, 18, 0);
      var signedOut = 0;
      final w = IdleWatcher(
        sessions: _FakeSessions(
            policy: const SessionPolicy(
                idleTimeout: Duration(minutes: 30),
                warnBefore: Duration(minutes: 1))),
        onTimeout: () async => signedOut++,
        now: () => now,
      );
      await w.start();

      now = DateTime(2026, 12, 25, 18, 5);
      w.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);

      expect(signedOut, 0);
      w.stop();
    });

    // The first version of this test used a fake that returned instantly and
    // asserted w.policy == fallback BEFORE start() — true straight from the
    // constructor, so it passed with the arming moved after the await. It
    // proved nothing. A hanging fetch is what distinguishes the two.
    test('watches on the fallback while the policy fetch hangs', () {
      FakeAsync().run((async) {
        var now = DateTime(2026, 12, 25, 12, 0);
        var signedOut = 0;
        final w = IdleWatcher(
          sessions: _HangingSessions(),
          onTimeout: () async => signedOut++,
          now: () => now,
        );
        w.start(); // deliberately not awaited: it never completes
        async.flushMicrotasks();

        for (var i = 0; i < 31; i++) {
          now = now.add(const Duration(minutes: 1));
          async.elapse(const Duration(minutes: 1));
        }

        expect(signedOut, 1,
            reason: 'a backend that hangs must not leave the session '
                'unwatched — the fallback has to be armed before the fetch');
        w.stop();
      });
    });
  });
}
