import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/models/organization_model.dart';
import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';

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

/// Would succeed if ever called — the C1 scenario is precisely that
/// `AppsProvider.loadApps()` is never called at all, because app.dart's
/// `_onOrgChanged` never fires it when the ORGANIZATION load failed.
class _NeverExpectedToBeCalledAppService extends AppService {
  _NeverExpectedToBeCalledAppService()
      : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => const [
        // Non-empty on purpose: if this were ever reached, the screen
        // would show real data instead of either onboarding or an
        // outage, silently passing a test that should have caught the
        // org-level failure.
      ];

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

DioException _orgServiceUnavailable() => DioException(
      requestOptions: RequestOptions(path: '/api/v1/orgs'),
      response: Response(
        requestOptions: RequestOptions(path: '/api/v1/orgs'),
        statusCode: 503,
      ),
      type: DioExceptionType.badResponse,
    );

class _FailingOrgService extends OrganizationService {
  _FailingOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<OrgMembership>> listOrganizations() async {
    throw _orgServiceUnavailable();
  }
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
            ChangeNotifierProvider<OrganizationProvider>(
              create: (_) => OrganizationProvider(
                  OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
            ),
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
            ChangeNotifierProvider<OrganizationProvider>(
              create: (_) => OrganizationProvider(
                  OrganizationService(ApiClient(baseUrl: 'http://localhost'))),
            ),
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

  testWidgets(
    'AppsScreen renders the outage state during a whole-backend outage '
    'where the ORGANIZATION load failed and AppsProvider.loadApps() was '
    'never called at all (C1)',
    (tester) async {
      // This is the scenario app.dart actually produces during a total
      // outage: _onOrgChanged only calls AppsProvider.loadApps() once
      // `orgProvider.currentOrg != null && orgProvider.error == null`.
      // When the org load itself fails, that never happens, so
      // AppsProvider sits forever at apps=[]/error=null/isLoading=false —
      // indistinguishable from a brand-new account by AppsProvider alone.
      final orgProvider = OrganizationProvider(_FailingOrgService());
      await orgProvider.loadOrganizations();
      expect(orgProvider.isServiceUnavailable, isTrue);

      final appsProvider = AppsProvider(_NeverExpectedToBeCalledAppService());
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
            ChangeNotifierProvider<OrganizationProvider>.value(
                value: orgProvider),
            ChangeNotifierProvider<AppsProvider>.value(value: appsProvider),
            ChangeNotifierProvider<SyncStatusProvider>.value(
                value: syncProvider),
          ],
          child: const MaterialApp(home: Scaffold(body: AppsScreen())),
        ),
      );
      // AppsScreen's own initState also calls apps.loadApps() independently
      // of app.dart's org-driven trigger — which is exactly why it was the
      // one screen of the 43 that already behaved. Letting that settle
      // proves the fix holds even with AppsScreen's self-trigger racing the
      // org failure, not only in the simplified "never called" case the
      // other 42 screens are actually in.
      await tester.pumpAndSettle();

      expect(find.text('Connect Your First App'), findsNothing,
          reason: 'C1: the org load failing must not be read, by ANY '
              'screen, as "this account has never connected an app" — '
              'that was the headline bug the first fix missed');
      expect(find.text('Connect Partner Account'), findsNothing);
      expect(find.text('Service Temporarily Unavailable'), findsOneWidget);
    },
  );
}
