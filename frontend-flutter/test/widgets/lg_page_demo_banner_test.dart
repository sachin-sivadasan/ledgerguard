import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';
import 'package:ledgerguard_flutter/widgets/lg_page.dart';

/// Pumps the real LgPage, not a hand-built imitation of it.
///
/// A sibling test asserts the banner's trigger condition in isolation, and that
/// is not enough: swapping LgPage's `selectedAppIsDemo` for `demoMode` compiles,
/// leaves that test green, and makes the banner appear over a developer's REAL
/// app whenever a demo app exists anywhere in their account. Crying wolf over
/// real revenue is how a warning gets ignored.
///
/// This is the caller-tested, callee-tested, join-untested shape that review has
/// caught repeatedly in this project, so the join gets its own test.
class _FakeAppService extends AppService {
  _FakeAppService(this._apps) : super(ApiClient(baseUrl: 'http://localhost'));

  final List<ShopifyApp> _apps;

  @override
  Future<List<ShopifyApp>> fetchApps() async => _apps;

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

class _FakeSyncStatusService extends SyncStatusService {
  _FakeSyncStatusService() : super(ApiClient(baseUrl: 'http://localhost'));
}

ShopifyApp _app({required String id, required bool isDemo}) =>
    ShopifyApp.fromJson({
      'uuid': id,
      'id': id,
      'name': isDemo ? '[DEMO] Sample App' : 'Real App',
      'is_demo': isDemo,
    });

Future<AppsProvider> _loadedProvider(List<ShopifyApp> apps) async {
  final provider = AppsProvider(_FakeAppService(apps));
  await provider.loadApps();
  return provider;
}

Future<void> _pump(WidgetTester tester, AppsProvider apps) async {
  await tester.pumpWidget(
    MultiProvider(
      providers: [
        ChangeNotifierProvider<AppsProvider>.value(value: apps),
        ChangeNotifierProvider<SyncStatusProvider>(
          create: (_) => SyncStatusProvider(_FakeSyncStatusService()),
        ),
      ],
      child: const MaterialApp(
        home: Scaffold(
          body: LgPage(title: 'Dashboard', child: Text('body')),
        ),
      ),
    ),
  );
  await tester.pump();
}

void main() {
  const bannerText = 'not your revenue';

  testWidgets('no banner when the selected app is real, even though a demo app exists',
      (tester) async {
    final apps = await _loadedProvider([
      _app(id: 'real', isDemo: false),
      _app(id: 'demo', isDemo: true),
    ]);
    apps.setSelectedApp('real');

    await _pump(tester, apps);

    expect(find.textContaining(bannerText), findsNothing,
        reason: 'the banner must key on the app being VIEWED, not on whether '
            'the account owns a demo app somewhere');
  });

  testWidgets('banner when the selected app is the demo app', (tester) async {
    final apps = await _loadedProvider([
      _app(id: 'real', isDemo: false),
      _app(id: 'demo', isDemo: true),
    ]);
    apps.setSelectedApp('demo');

    await _pump(tester, apps);

    expect(find.textContaining(bannerText), findsOneWidget);
  });

  testWidgets('no banner for an account with no demo app at all', (tester) async {
    final apps = await _loadedProvider([_app(id: 'real', isDemo: false)]);
    apps.setSelectedApp('real');

    await _pump(tester, apps);

    expect(find.textContaining(bannerText), findsNothing);
  });
}
