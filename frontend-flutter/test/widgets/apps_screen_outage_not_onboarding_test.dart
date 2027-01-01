import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/screens/apps/apps_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';

/// Always fails the apps fetch with a 503, the same shape a real backend
/// outage produces (AppsProvider.loadApps's DioException branch).
class _FailingAppService extends AppService {
  _FailingAppService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async {
    throw DioException(
      requestOptions: RequestOptions(path: '/apps'),
      response: Response(
        requestOptions: RequestOptions(path: '/apps'),
        statusCode: 503,
      ),
      type: DioExceptionType.badResponse,
    );
  }

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

/// A genuinely new account: the fetch succeeds and returns nothing.
class _EmptyAppService extends AppService {
  _EmptyAppService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => const [];

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

void main() {
  testWidgets(
    'AppsScreen renders the outage state, not the onboarding empty-state, '
    'when AppsProvider.apps is empty because the fetch failed',
    (tester) async {
      // This is the exact production scenario from F57: apps.isEmpty is
      // true and provider.error is set — the only question is which one
      // AppsScreen reads first.
      final appsProvider = AppsProvider(_FailingAppService());
      await appsProvider.loadApps();
      expect(appsProvider.apps, isEmpty);
      expect(appsProvider.error, isNotNull,
          reason: 'a 503 must leave AppsProvider carrying an error — if '
              'this fails, AppsProvider itself stopped setting one, which '
              'is a different defect than the one this test pins');
      expect(appsProvider.isServiceUnavailable, isTrue);

      final syncProvider = SyncStatusProvider(
        SyncStatusService(ApiClient(baseUrl: 'http://localhost')),
      );
      addTearDown(syncProvider.stopWatching);

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ChangeNotifierProvider<AppsProvider>.value(value: appsProvider),
            ChangeNotifierProvider<SyncStatusProvider>.value(
                value: syncProvider),
          ],
          child: const MaterialApp(home: Scaffold(body: AppsScreen())),
        ),
      );
      // AppsScreen's initState fires its own loadApps() on the first
      // post-frame callback; let that async round-trip (fail again, the
      // same way) settle before asserting.
      await tester.pumpAndSettle();

      expect(find.text('Connect Your First App'), findsNothing,
          reason: 'an outage must not be read as "this account has never '
              'connected an app" — that is exactly how a backend outage '
              'rendered as the onboarding screen (F57)');
      expect(find.text('Connect Partner Account'), findsNothing);

      // The outage treatment (LgServiceUnavailable's own copy) must be
      // showing instead.
      expect(find.text('Service Temporarily Unavailable'), findsOneWidget);
    },
  );

  testWidgets(
    'AppsScreen still shows the real onboarding empty-state for a '
    'genuinely new account (no error, not loading)',
    (tester) async {
      // A brand-new account: the fetch succeeds and returns nothing, so
      // apps stays empty with no error and no loading in flight — the one
      // case that should still read as onboarding. AppsScreen's own
      // initState will call loadApps() again via its post-frame callback;
      // that is fine here because it succeeds the same way.
      final appsProvider = AppsProvider(_EmptyAppService());
      await appsProvider.loadApps();
      expect(appsProvider.apps, isEmpty);
      expect(appsProvider.error, isNull);
      expect(appsProvider.isLoading, isFalse);

      final syncProvider = SyncStatusProvider(
        SyncStatusService(ApiClient(baseUrl: 'http://localhost')),
      );
      addTearDown(syncProvider.stopWatching);

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ChangeNotifierProvider<AppsProvider>.value(value: appsProvider),
            ChangeNotifierProvider<SyncStatusProvider>.value(
                value: syncProvider),
          ],
          child: const MaterialApp(home: Scaffold(body: AppsScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Connect Your First App'), findsOneWidget);
    },
  );
}
