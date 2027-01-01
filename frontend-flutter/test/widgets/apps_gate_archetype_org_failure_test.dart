import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:provider/single_child_widget.dart';

import 'package:ledgerguard_flutter/core/navigation/navigation_refresh_notifier.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/organization_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/churn_provider.dart';
import 'package:ledgerguard_flutter/providers/dashboard_provider.dart';
import 'package:ledgerguard_flutter/providers/earnings_provider.dart';
import 'package:ledgerguard_flutter/providers/fee_audit_provider.dart';
import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/providers/webhook_provider.dart';
import 'package:ledgerguard_flutter/screens/dashboard/dashboard_screen.dart';
import 'package:ledgerguard_flutter/screens/reports/churn_stores_screen.dart';
import 'package:ledgerguard_flutter/screens/reports/fee_audit_screen.dart';
import 'package:ledgerguard_flutter/screens/webhooks/webhooks_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/churn_service.dart';
import 'package:ledgerguard_flutter/services/earnings_service.dart';
import 'package:ledgerguard_flutter/services/fee_audit_service.dart';
import 'package:ledgerguard_flutter/services/metrics_service.dart';
import 'package:ledgerguard_flutter/services/mixpanel_service.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';
import 'package:ledgerguard_flutter/services/webhook_delivery_service.dart';

/// This is the REAL protection for F57/C1 — not the source-scan guard in
/// `test/error_before_empty_test.dart`, which was downgraded to a smoke
/// check after six rounds of heuristics each closing one probe and opening
/// another (see that file's doc comment). A test that pumps the actual
/// screen and asserts what renders cannot be defeated by a formatter
/// reflow, a renamed local, or a comment — the failure modes that kept
/// finding new holes in the text-based guard.
///
/// One representative screen per distinct shape the 43 screens come in,
/// not all 43 — every one of them funnels through the same
/// `appsOutageOrLoadingGate`, so a shape-level proof generalizes the same
/// way the removed "result is used" heuristic tried to and failed to:
///
/// - `ChurnStoresScreen` — the `_buildBody(AppsProvider)` shape (the 8
///   "_stores" drill-downs), where the outer `LgPage` is built once in
///   `build()` and the gate lives inside the helper it calls.
/// - `FeeAuditScreen` — the `_shell(Widget)` shape (5 screens), where every
///   branch routes through a local helper that supplies the page chrome.
/// - `WebhooksScreen` — a top-level nav screen. As of webhook-deliveries
///   part 3/3 it does use `DataLoadingMixin` like the report screens below,
///   but with `AppsProvider.apps` empty in every test here,
///   `_evaluateAndLoad` never has a `currentAppId` and so never calls
///   `loadData` — this screen's gate behavior is still exercised the same
///   way as before that change.
/// - `DashboardScreen` — the one screen whose onboarding treatment is
///   `LgOnboardingChecklist` (zeroed KPI cards), not `LgEmptyState`, and
///   the literal scenario named in the original task title.
///
/// Each test drives `OrganizationProvider` to a real `error` (not
/// `isServiceUnavailable`) via a non-503 failure and a genuinely empty
/// `AppsProvider` — the exact triple `app.dart` leaves the app in in a
/// supported partial-outage boot — and asserts the screen's own onboarding
/// copy is absent while the shared error treatment is present.
DioException _genericFailure(String path) => DioException(
      requestOptions: RequestOptions(path: path),
      response:
          Response(requestOptions: RequestOptions(path: path), statusCode: 500),
      type: DioExceptionType.badResponse,
    );

class _FailingOrgService extends OrganizationService {
  _FailingOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<OrgMembership>> listOrganizations() async {
    throw _genericFailure('/api/v1/orgs');
  }
}

class _EmptyOrgService extends OrganizationService {
  _EmptyOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<OrgMembership>> listOrganizations() async => const [];
}

class _EmptyAppsService extends AppService {
  _EmptyAppsService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => const [];

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

/// Common dependencies every `DataLoadingMixin` screen needs present in the
/// tree even though none of them ever fire: with `AppsProvider.apps` empty,
/// `DataLoadingMixin._evaluateAndLoad` never has a `currentAppId`, so it
/// never calls the screen's own `loadData`.
List<SingleChildWidget> _commonProviders(
    AppsProvider apps, OrganizationProvider org) {
  return [
    ChangeNotifierProvider<AppsProvider>.value(value: apps),
    ChangeNotifierProvider<OrganizationProvider>.value(value: org),
    ChangeNotifierProvider<NavigationRefreshNotifier>(
      create: (_) => NavigationRefreshNotifier(),
    ),
    ChangeNotifierProvider<SyncStatusProvider>(
      create: (_) =>
          SyncStatusProvider(SyncStatusService(ApiClient(baseUrl: 'http://localhost'))),
    ),
  ];
}

void main() {
  testWidgets(
    'ChurnStoresScreen (_buildBody shape): org.error hides "No app '
    'selected" and shows the error state',
    (tester) async {
      final org = OrganizationProvider(_FailingOrgService());
      await org.loadOrganizations();
      expect(org.error, isNotNull);
      expect(org.isServiceUnavailable, isFalse);

      final apps = AppsProvider(_EmptyAppsService());

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ..._commonProviders(apps, org),
            ChangeNotifierProvider<ChurnProvider>(
              create: (_) =>
                  ChurnProvider(ChurnService(ApiClient(baseUrl: 'http://localhost'))),
            ),
          ],
          child: const MaterialApp(home: Scaffold(body: ChurnStoresScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('No app selected'), findsNothing,
          reason: 'an org-level outage must not read as "pick a different '
              'app" — that is the onboarding treatment for this screen');
      expect(find.text('Something went wrong'), findsOneWidget);
    },
  );

  testWidgets(
    'FeeAuditScreen (_shell() shape): org.error hides "No data yet" and '
    'shows the error state',
    (tester) async {
      final org = OrganizationProvider(_FailingOrgService());
      await org.loadOrganizations();
      final apps = AppsProvider(_EmptyAppsService());

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ..._commonProviders(apps, org),
            ChangeNotifierProvider<FeeAuditProvider>(
              create: (_) => FeeAuditProvider(
                  FeeAuditService(ApiClient(baseUrl: 'http://localhost'))),
            ),
          ],
          child: const MaterialApp(home: Scaffold(body: FeeAuditScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('No data yet'), findsNothing,
          reason: 'an org-level outage must not read as "connect your '
              'Shopify app" — that is the onboarding treatment for this '
              'screen');
      expect(find.text('Something went wrong'), findsOneWidget);
    },
  );

  testWidgets(
    'WebhooksScreen (top-level nav screen): org.error hides "No webhooks '
    'yet" and shows the error state',
    (tester) async {
      final org = OrganizationProvider(_FailingOrgService());
      await org.loadOrganizations();
      final apps = AppsProvider(_EmptyAppsService());

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ..._commonProviders(apps, org),
            ChangeNotifierProvider<WebhookProvider>(
              create: (_) => WebhookProvider(
                  WebhookDeliveryService(ApiClient(baseUrl: 'http://localhost'))),
            ),
          ],
          child: const MaterialApp(home: Scaffold(body: WebhooksScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('No webhooks yet'), findsNothing,
          reason: 'an org-level outage must not read as "this account has '
              'never connected an app" on a top-level nav screen either');
      expect(find.text('Something went wrong'), findsOneWidget);
    },
  );

  testWidgets(
    'DashboardScreen: org.error hides the onboarding checklist and shows '
    'the error state',
    (tester) async {
      final org = OrganizationProvider(_FailingOrgService());
      await org.loadOrganizations();
      final apps = AppsProvider(_EmptyAppsService());

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ..._commonProviders(apps, org),
            ChangeNotifierProvider<DashboardProvider>(
              create: (_) => DashboardProvider(
                  MetricsService(ApiClient(baseUrl: 'http://localhost'))),
            ),
            ChangeNotifierProvider<EarningsProvider>(
              create: (_) => EarningsProvider(
                  EarningsService(ApiClient(baseUrl: 'http://localhost'))),
            ),
            Provider<MixpanelService>(create: (_) => MixpanelService()),
          ],
          child: const MaterialApp(home: Scaffold(body: DashboardScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Get Started with LedgerGuard'), findsNothing,
          reason: 'this is the literal scenario named in the task title — '
              'an outage rendering as the zeroed-KPI onboarding checklist, '
              'not an empty-state widget, which is exactly why the '
              'Dashboard needs its own behavioural proof and not just '
              'coverage via LgEmptyState-shaped screens');
      expect(find.text('Something went wrong'), findsOneWidget);
    },
  );

  testWidgets(
    'negative control: a genuinely new user (org succeeds with zero '
    'memberships, apps succeeds empty) still sees real onboarding copy',
    (tester) async {
      final org = OrganizationProvider(_EmptyOrgService());
      await org.loadOrganizations();
      expect(org.error, isNull);
      expect(org.currentOrg, isNull);

      final apps = AppsProvider(_EmptyAppsService());
      await apps.loadApps();

      await tester.pumpWidget(
        MultiProvider(
          providers: [
            ..._commonProviders(apps, org),
            ChangeNotifierProvider<WebhookProvider>(
              create: (_) => WebhookProvider(
                  WebhookDeliveryService(ApiClient(baseUrl: 'http://localhost'))),
            ),
          ],
          child: const MaterialApp(home: Scaffold(body: WebhooksScreen())),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('No webhooks yet'), findsOneWidget,
          reason: 'the fix for the outage case must not cost a genuinely '
              'new, fully-resolved account its real onboarding screen');
    },
  );
}
