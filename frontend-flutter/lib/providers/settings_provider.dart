import 'package:flutter/foundation.dart';

import '../services/user_preferences_service.dart';

/// The display-currency choices offered in Settings, keyed by the wire value
/// `setCurrency`/`currency` use.
///
/// This list must match `currency.DisplayCurrencies` in
/// `backend/internal/domain/currency/pairs.go`, which is where the backend's
/// API accept-list and the FX scheduler's synced pairs are both derived from.
/// `TestFlutterOffersExactlyTheSupportedDisplayCurrencies` parses THIS file
/// and fails if the two diverge -- offering a currency the scheduler holds no
/// rates for shows the user a permanent "Service temporarily unavailable". Deliberately NOT the
/// USD/EUR/GBP/CAD/AUD set the dropdown offered before 2026-12-25 — those
/// options had no conversion behind them; these three do (metrics, MRR, and
/// earnings honour exactly native/USD/INR via `?display_currency=`).
const Map<String, String> kDisplayCurrencyOptions = {
  '': 'Native (as Shopify pays you)',
  'USD': 'USD',
  'INR': 'INR',
};

/// Normalises anything outside [kDisplayCurrencyOptions] to '' (native).
///
/// Fix round 2, C2: a STORED preference can hold a value from the retired
/// USD/EUR/GBP/CAD/AUD dropdown (removed 2026-12-25) or any other garbage —
/// the server already normalises what it reads back (see
/// user_preferences.go's normalizeDisplayCurrency), but this client must not
/// rely on that alone, because every provider that sends `display_currency`
/// reads [SettingsProvider.currency] directly. Guarding only the Settings
/// screen's DISPLAYED dropdown value (while leaving the stored field as
/// 'EUR') left the screen showing "Native" while EUR was still sent on every
/// request, and made picking "Native" from the dropdown a no-op (it already
/// LOOKED selected, so DropdownButton.onChanged never fired). Normalising
/// here, at the point the value is read, fixes the STORED value itself —
/// there is nothing left to guard at the display layer.
String normalizeDisplayCurrency(String currency) =>
    kDisplayCurrencyOptions.containsKey(currency) ? currency : '';

class SettingsProvider extends ChangeNotifier {
  final UserPreferencesService? _prefsService;

  SettingsProvider([this._prefsService]);

  // Loading state
  bool _isLoading = false;
  bool get isLoading => _isLoading;

  // Notification preferences
  bool _emailAlerts = true;
  bool _slackAlerts = false;
  bool _churnAlerts = true;
  bool _revenueAlerts = true;
  bool _reviewAlerts = true;
  int _riskThresholdDays = 30;

  // Sync schedule
  String _syncFrequency = 'Every 6 hours';
  bool _autoSync = true;

  // Workspace
  String _workspaceName = 'My Shopify Apps';

  // Display currency preference: '' (native, the default), 'USD', or 'INR'.
  // '' is not "unset" here — it IS the native choice, on the wire exactly as
  // this codebase already says "no currency specified" elsewhere (see
  // core/format/money.dart). Defaulted to 'USD' until 2026-12-25, which
  // silently claimed every new user's figures were dollars before they ever
  // touched this setting.
  String _currency = '';
  String _timezone = 'America/New_York';

  bool get emailAlerts => _emailAlerts;
  bool get slackAlerts => _slackAlerts;
  bool get churnAlerts => _churnAlerts;
  bool get revenueAlerts => _revenueAlerts;
  bool get reviewAlerts => _reviewAlerts;
  int get riskThresholdDays => _riskThresholdDays;
  String get syncFrequency => _syncFrequency;
  bool get autoSync => _autoSync;
  String get workspaceName => _workspaceName;
  String get currency => _currency;
  String get timezone => _timezone;

  /// Load all preferences from the backend API
  Future<void> loadPreferences() async {
    if (_prefsService == null) return;
    _isLoading = true;
    notifyListeners();

    try {
      final results = await Future.wait([
        _prefsService.getNotificationPreferences(),
        _prefsService.getSyncWorkspacePreferences(),
      ]);

      final notifPrefs = results[0] as NotificationPrefs?;
      if (notifPrefs != null) {
        _emailAlerts = notifPrefs.emailEnabled;
        _slackAlerts = notifPrefs.slackEnabled;
        _churnAlerts = notifPrefs.churnAlertsEnabled;
        _revenueAlerts = notifPrefs.revenueAlertsEnabled;
        _reviewAlerts = notifPrefs.reviewAlertsEnabled;
        _riskThresholdDays = notifPrefs.riskThresholdDays;
      }

      final swPrefs = results[1] as SyncWorkspacePrefs?;
      if (swPrefs != null) {
        _autoSync = swPrefs.autoSync;
        _syncFrequency = swPrefs.syncFrequency;
        _workspaceName = swPrefs.workspaceName;
        _currency = normalizeDisplayCurrency(swPrefs.currency);
        _timezone = swPrefs.timezone;
      }
    } catch (e) {
      debugPrint('[SettingsProvider] loadPreferences error: $e');
    } finally {
      _isLoading = false;
      notifyListeners();
    }
  }

  // --- Notification setters (optimistic + fire-and-forget save) ---

  void setEmailAlerts(bool v) {
    _emailAlerts = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  void setSlackAlerts(bool v) {
    _slackAlerts = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  void setChurnAlerts(bool v) {
    _churnAlerts = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  void setRevenueAlerts(bool v) {
    _revenueAlerts = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  void setReviewAlerts(bool v) {
    _reviewAlerts = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  void setRiskThresholdDays(int v) {
    _riskThresholdDays = v;
    notifyListeners();
    _saveNotificationPreferences();
  }

  // --- Sync/workspace setters (optimistic + fire-and-forget save) ---

  void setSyncFrequency(String v) {
    _syncFrequency = v;
    notifyListeners();
    _saveSyncWorkspacePreferences();
  }

  void setAutoSync(bool v) {
    _autoSync = v;
    notifyListeners();
    _saveSyncWorkspacePreferences();
  }

  void setWorkspaceName(String v) {
    _workspaceName = v;
    notifyListeners();
    _saveSyncWorkspacePreferences();
  }

  void setCurrency(String v) {
    _currency = normalizeDisplayCurrency(v);
    notifyListeners();
    _saveSyncWorkspacePreferences();
  }

  void setTimezone(String v) {
    _timezone = v;
    notifyListeners();
    _saveSyncWorkspacePreferences();
  }

  // --- Private save helpers ---

  void _saveNotificationPreferences() {
    _prefsService?.saveNotificationPreferences(NotificationPrefs(
      emailEnabled: _emailAlerts,
      slackEnabled: _slackAlerts,
      churnAlertsEnabled: _churnAlerts,
      revenueAlertsEnabled: _revenueAlerts,
      reviewAlertsEnabled: _reviewAlerts,
      riskThresholdDays: _riskThresholdDays,
    ));
  }

  void _saveSyncWorkspacePreferences() {
    _prefsService?.saveSyncWorkspacePreferences(SyncWorkspacePrefs(
      autoSync: _autoSync,
      syncFrequency: _syncFrequency,
      workspaceName: _workspaceName,
      currency: _currency,
      timezone: _timezone,
    ));
  }
}
