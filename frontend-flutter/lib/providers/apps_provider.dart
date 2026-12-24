import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../models/app_model.dart';
import '../models/review_model.dart';
import '../services/app_service.dart';
import '../services/demo_service.dart';
import '../services/user_preferences_service.dart';
import '../core/utils/nullable_dates.dart';

class AppsProvider extends ChangeNotifier {
  final AppService _appService;
  final UserPreferencesService? _prefsService;
  static const _demoPrefKey = 'demo_mode';

  bool _isLoading = false;
  String? _error;
  bool _isServiceUnavailable = false;

  List<ShopifyApp> _liveApps = [];
  List<AppReview> _liveReviews = [];
  String? _selectedAppId;

  AppsProvider(this._appService, [this._prefsService]) {
    _clearLegacyDemoPref();
  }

  String? get selectedAppId => _selectedAppId;

  /// Clears the stale client-side demo flag left by the pre-ADR-055 toggle.
  ///
  /// Anyone who had demo mode on before upgrading has `demo_mode: true` sitting
  /// in SharedPreferences. Nothing reads it any more, but leaving it means a
  /// future reader finds a key that looks authoritative and is not.
  Future<void> _clearLegacyDemoPref() async {
    final prefs = await SharedPreferences.getInstance();
    if (prefs.containsKey(_demoPrefKey)) {
      await prefs.remove(_demoPrefKey);
    }
  }

  /// True when the account has a seeded demo app.
  ///
  /// Derived from the server's answer rather than held locally (ADR-055,
  /// Stage B2). It used to be a SharedPreferences bool that swapped 33
  /// providers onto hardcoded fixtures — so "am I in demo mode" was a client
  /// opinion that could disagree with the server, and the sample data existed
  /// only on this device.
  bool get demoMode => _liveApps.any((a) => a.isDemo);

  /// The currently selected app, or null before the list loads.
  ShopifyApp? get selectedApp {
    if (_selectedAppId == null) return null;
    for (final a in _liveApps) {
      if (a.id == _selectedAppId) return a;
    }
    return null;
  }

  /// True when the app being viewed is the seeded sample.
  ///
  /// This is what the banner keys on: a developer looking at a screen needs to
  /// know whether THIS app's numbers are theirs, which is not the same question
  /// as whether a demo app exists somewhere in their account.
  bool get selectedAppIsDemo => selectedApp?.isDemo ?? false;
  bool get isLoading => _isLoading;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;

  List<ShopifyApp> get apps => _liveApps;

  bool _isTogglingDemo = false;
  bool get isTogglingDemo => _isTogglingDemo;

  /// Turns demo mode on or off on the SERVER, then reloads the app list.
  ///
  /// Enabling seeds an ordinary app the developer can then select; disabling
  /// deletes it along with everything derived from it. The reload is what makes
  /// the result visible — demoMode and selectedAppIsDemo both read the list.
  ///
  /// Returns false and sets [error] on failure, so the switch can snap back
  /// rather than showing a state the server does not have.
  Future<bool> setDemoModeOnServer(bool enabled, DemoService demoService) async {
    if (_isTogglingDemo) return false;
    _isTogglingDemo = true;
    _error = null;
    notifyListeners();

    try {
      if (enabled) {
        await demoService.enable();
      } else {
        await demoService.disable();
        // If the demo app was the one being viewed, stop pointing at a row that
        // no longer exists.
        if (selectedApp?.isDemo ?? false) {
          _selectedAppId = null;
        }
      }
      await _reloadAfterDemoToggle();
      return true;
    } catch (e) {
      _error = enabled
          ? 'Could not turn demo mode on.'
          : 'Could not turn demo mode off.';
      return false;
    } finally {
      _isTogglingDemo = false;
      notifyListeners();
    }
  }

  /// loadApps() returns early while a load is in flight and does nothing if the
  /// list is already populated in some paths; after a toggle the list is known
  /// to be stale, so force it.
  Future<void> _reloadAfterDemoToggle() async {
    _isLoading = false;
    await loadApps();
  }

  Future<void> loadApps() async {
    debugPrint('[AppsProvider] loadApps called – isLoading=$_isLoading');
    if (_isLoading) return;
    _isLoading = true;
    _error = null;
    _isServiceUnavailable = false;
    notifyListeners();
    try {
      _liveApps = await _appService.fetchApps();
      debugPrint('[AppsProvider] loadApps success – ${_liveApps.length} apps loaded');

      // Resolve selected app from backend preference
      if (_liveApps.isNotEmpty && _selectedAppId == null) {
        final savedAppId = await _prefsService?.getDefaultApp();
        if (savedAppId != null &&
            _liveApps.any((a) => a.id == savedAppId)) {
          _selectedAppId = savedAppId;
        } else {
          _selectedAppId = _liveApps.first.id;
          if (_liveApps.length == 1) {
            _prefsService?.setDefaultApp(_selectedAppId!);
          }
        }
      }
    } on DioException catch (e) {
      if (e.response?.statusCode == 503) {
        _isServiceUnavailable = true;
        _error = 'Service temporarily unavailable. Retrying...';
      } else {
        _error = e.message ?? e.toString();
      }
      debugPrint('[AppsProvider] loadApps error – $e');
    } catch (e) {
      _error = e.toString();
      debugPrint('[AppsProvider] loadApps error – $e');
    }
    _isLoading = false;
    notifyListeners();
  }

  void setSelectedApp(String appId) {
    _selectedAppId = appId;
    _prefsService?.setDefaultApp(appId); // fire-and-forget
    notifyListeners();
  }

  Future<void> loadReviews(String appId) async {
    try {
      _liveReviews = await _appService.fetchReviews(appId);
      notifyListeners();
    } catch (e) {
      _error = e.toString();
      notifyListeners();
    }
  }

  List<AppReview> getReviewsForApp(String appId) {
    return _liveReviews.where((r) => r.appId == appId).toList()
      ..sort((a, b) => compareDatesUndatedLast(a.date, b.date));
  }

  List<AppReview> get allReviews {
    final reviews = _liveReviews.toList();
    return reviews..sort((a, b) => compareDatesUndatedLast(a.date, b.date));
  }

  double avgRatingForApp(String appId) {
    final reviews = getReviewsForApp(appId);
    if (reviews.isEmpty) return 0;
    return reviews.map((r) => r.rating).reduce((a, b) => a + b) /
        reviews.length;
  }

  Map<int, int> ratingDistribution(String appId) {
    final reviews = getReviewsForApp(appId);
    final dist = <int, int>{1: 0, 2: 0, 3: 0, 4: 0, 5: 0};
    for (final r in reviews) {
      dist[r.rating] = (dist[r.rating] ?? 0) + 1;
    }
    return dist;
  }
}
