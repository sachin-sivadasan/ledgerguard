import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/providers/settings_provider.dart';
import 'package:ledgerguard_flutter/services/user_preferences_service.dart';

/// A fake backend: `save` writes into the same slot `get` reads from, so a
/// round trip through this class behaves like a real server that persisted
/// the value — not like a get that merely echoes whatever was last set
/// in-process.
class _FakeUserPreferencesService extends UserPreferencesService {
  _FakeUserPreferencesService({String? storedCurrency})
      : _stored = storedCurrency,
        super(ApiClient(baseUrl: 'http://localhost:1'));

  String? _stored;
  int saveCalls = 0;

  // loadPreferences() fetches this too (Future.wait alongside
  // getSyncWorkspacePreferences) — left un-stubbed it hits the real
  // ApiClient, whose auth interceptor touches FirebaseAuth.instance and
  // hangs/throws with no Firebase app initialized in `flutter test`.
  @override
  Future<NotificationPrefs?> getNotificationPreferences() async {
    return const NotificationPrefs(
      emailEnabled: true,
      slackEnabled: false,
      churnAlertsEnabled: true,
      revenueAlertsEnabled: true,
      reviewAlertsEnabled: true,
      riskThresholdDays: 30,
    );
  }

  @override
  Future<SyncWorkspacePrefs?> getSyncWorkspacePreferences() async {
    return SyncWorkspacePrefs(
      autoSync: true,
      syncFrequency: 'Every 6 hours',
      workspaceName: 'My Shopify Apps',
      currency: _stored ?? '',
      timezone: 'America/New_York',
    );
  }

  @override
  Future<void> saveSyncWorkspacePreferences(SyncWorkspacePrefs prefs) async {
    saveCalls++;
    _stored = prefs.currency;
  }
}

void main() {
  group('SettingsProvider — currency preference', () {
    test('defaults to native ("") before any preference loads', () {
      final provider = SettingsProvider();
      expect(provider.currency, isEmpty);
    });

    test('setCurrency("INR") persists and survives a fresh provider reading it back', () async {
      final backend = _FakeUserPreferencesService();
      final provider = SettingsProvider(backend);

      provider.setCurrency('INR');
      expect(provider.currency, 'INR', reason: 'optimistic update applies immediately');
      // setCurrency's save is fire-and-forget; give it a turn to land before
      // asserting against the fake backend.
      await Future<void>.delayed(Duration.zero);
      expect(backend.saveCalls, 1);

      // A SEPARATE provider instance, reading the SAME backend, proves the
      // value round-tripped through persistence rather than being read back
      // from the first provider's own in-memory field.
      final reloaded = SettingsProvider(backend);
      await reloaded.loadPreferences();
      expect(reloaded.currency, 'INR');
    });

    test('setCurrency("") (native) round-trips the same way', () async {
      final backend = _FakeUserPreferencesService(storedCurrency: 'USD');
      final provider = SettingsProvider(backend);
      await provider.loadPreferences();
      expect(provider.currency, 'USD');

      provider.setCurrency('');
      await Future<void>.delayed(Duration.zero);

      final reloaded = SettingsProvider(backend);
      await reloaded.loadPreferences();
      expect(reloaded.currency, isEmpty);
    });

    test('kDisplayCurrencyOptions offers exactly native/USD/INR', () {
      expect(kDisplayCurrencyOptions.keys.toSet(), {'', 'USD', 'INR'});
    });
  });
}
