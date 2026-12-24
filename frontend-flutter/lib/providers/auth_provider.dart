import 'dart:async';
import 'package:firebase_auth/firebase_auth.dart';

import '../services/session_service.dart';
import 'package:flutter/foundation.dart';

import '../services/mixpanel_service.dart';
import '../services/push_notification_service.dart';

class AuthUser {
  final String uid;
  final String email;
  final String name;

  /// Whether Firebase considers the address verified.
  ///
  /// Defaults to FALSE — an absent flag means unverified, never the reverse.
  /// The server's platform-admin gate refuses a request whose token lacks this
  /// claim, so a permissive default here would be a claim nobody made.
  final bool emailVerified;

  const AuthUser({
    required this.uid,
    required this.email,
    required this.name,
    this.emailVerified = false,
  });

  factory AuthUser.fromFirebase(User user) {
    return AuthUser(
      uid: user.uid,
      email: user.email ?? '',
      name: user.displayName ?? user.email?.split('@').first ?? '',
      emailVerified: user.emailVerified,
    );
  }
}

class AuthProvider extends ChangeNotifier {
  MixpanelService? _mixpanel;
  StreamSubscription<User?>? _authSubscription;

  AuthUser? _user;
  bool _isLoading = false;
  String? _error;

  AuthProvider() {
    _authSubscription =
        FirebaseAuth.instance.authStateChanges().listen(_onAuthStateChanged);
  }

  void setMixpanel(MixpanelService mixpanel) => _mixpanel = mixpanel;

  PushNotificationService? _pushService;
  void setPushService(PushNotificationService push) => _pushService = push;

  SessionService? _sessions;
  void setSessionService(SessionService s) => _sessions = s;

  AuthUser? get user => _user;
  bool get isAuthenticated => _user != null;
  bool get isLoading => _isLoading;
  String? get error => _error;

  void _onAuthStateChanged(User? firebaseUser) {
    if (firebaseUser != null) {
      _user = AuthUser.fromFirebase(firebaseUser);
      _mixpanel?.identify(firebaseUser.uid, email: firebaseUser.email ?? '');
      _pushService?.registerToken(); // fire-and-forget: register this device for push
    } else {
      _user = null;
    }
    notifyListeners();
  }

  Future<void> signIn(String email, String password) async {
    _error = null;
    _isLoading = true;
    notifyListeners();

    try {
      await FirebaseAuth.instance.signInWithEmailAndPassword(
        email: email.trim(),
        password: password,
      );
      _mixpanel?.trackLogin('email');
    } on FirebaseAuthException catch (e) {
      _error = _mapAuthError(e.code);
    } catch (e) {
      _error = 'An unexpected error occurred. Please try again.';
    }

    _isLoading = false;
    notifyListeners();
  }

  Future<void> signUp(String name, String email, String password) async {
    _error = null;
    _isLoading = true;
    notifyListeners();

    try {
      final credential =
          await FirebaseAuth.instance.createUserWithEmailAndPassword(
        email: email.trim(),
        password: password,
      );
      await credential.user?.updateDisplayName(name.trim());

      // Send the verification email. Nothing did this before, so no account
      // created through this product could ever become verified — which meant
      // FIREBASE_REQUIRE_EMAIL_VERIFIED could never be switched on, and the
      // platform-admin gate (which requires verification independently of that
      // flag) was passable only by verifying out of band.
      //
      // Best-effort: a failure here must not fail the signup. The account
      // exists either way, and resendVerificationEmail covers the retry.
      try {
        await credential.user?.sendEmailVerification();
      } catch (e) {
        debugPrint("[Auth] could not send the verification email: $e");
      }

      // Reload to pick up display name
      await credential.user?.reload();
      _user = AuthUser.fromFirebase(FirebaseAuth.instance.currentUser!);
      _mixpanel?.trackSignup('email');
    } on FirebaseAuthException catch (e) {
      _error = _mapAuthError(e.code);
    } catch (e) {
      _error = 'An unexpected error occurred. Please try again.';
    }

    _isLoading = false;
    notifyListeners();
  }

  /// Re-sends the verification email to the signed-in user.
  ///
  /// Needed because the original can be lost, and because every account created
  /// before this flow existed has never had one.
  Future<bool> resendVerificationEmail() async {
    final user = FirebaseAuth.instance.currentUser;
    if (user == null) {
      _error = 'Sign in first.';
      notifyListeners();
      return false;
    }
    if (user.emailVerified) return true;

    try {
      await user.sendEmailVerification();
      return true;
    } on FirebaseAuthException catch (e) {
      _error = _mapAuthError(e.code);
      notifyListeners();
      return false;
    }
  }

  /// Re-reads the verification state from Firebase.
  ///
  /// Clicking the link in the email changes state on Firebase's side, not in
  /// this process — without a reload the app keeps showing "unverified" until
  /// the next sign-in.
  Future<void> refreshVerificationStatus() async {
    final user = FirebaseAuth.instance.currentUser;
    if (user == null) return;
    await user.reload();
    final refreshed = FirebaseAuth.instance.currentUser;
    if (refreshed != null) {
      _user = AuthUser.fromFirebase(refreshed);
      notifyListeners();
    }
  }

  Future<bool> resetPassword(String email) async {
    _error = null;
    _isLoading = true;
    notifyListeners();

    try {
      await FirebaseAuth.instance.sendPasswordResetEmail(email: email.trim());
      _isLoading = false;
      notifyListeners();
      return true;
    } on FirebaseAuthException catch (e) {
      _error = _mapAuthError(e.code);
      _isLoading = false;
      notifyListeners();
      return false;
    } catch (e) {
      _error = 'An unexpected error occurred. Please try again.';
      _isLoading = false;
      notifyListeners();
      return false;
    }
  }

  Future<void> signOut() async {
    // Unregister the device token BEFORE signing out so a shared device stops
    // receiving the previous user's push alerts (Review Focus #4).
    await _pushService?.unregister();

    // Revoke server-side so the refresh token actually dies at Firebase.
    //
    // Until 2026-12-25 sign-out was FirebaseAuth.signOut() alone, which clears
    // local credentials and leaves the refresh token valid — the /auth/logout
    // endpoint, its tests and its audit row all existed with no caller.
    //
    // Deliberately NOT awaited into a failure path: if the backend is down,
    // this must not prevent signing out. Blocking sign-out on a server
    // response would leave people permanently signed in during an outage,
    // inverting the control. SessionService.revoke swallows and reports.
    final revoked = await _sessions?.revoke() ?? false;
    if (!revoked) {
      debugPrint('[AuthProvider] signing out locally; '
          'the server-side revoke did not succeed');
    }

    _mixpanel?.trackLogout();
    _mixpanel?.reset();
    await FirebaseAuth.instance.signOut();
    _error = null;
  }

  void clearError() {
    _error = null;
    notifyListeners();
  }

  String _mapAuthError(String code) {
    switch (code) {
      case 'invalid-email':
        return 'Please enter a valid email address.';
      case 'user-disabled':
        return 'This account has been disabled.';
      case 'user-not-found':
        return 'No account found with this email.';
      case 'wrong-password':
      case 'invalid-credential':
        return 'Incorrect email or password.';
      case 'email-already-in-use':
        return 'An account already exists with this email.';
      case 'weak-password':
        return 'Password must be at least 6 characters.';
      case 'too-many-requests':
        return 'Too many attempts. Please try again later.';
      case 'network-request-failed':
        return 'Network error. Please check your connection.';
      default:
        return 'Authentication failed. Please try again.';
    }
  }

  @override
  void dispose() {
    _authSubscription?.cancel();
    super.dispose();
  }
}
