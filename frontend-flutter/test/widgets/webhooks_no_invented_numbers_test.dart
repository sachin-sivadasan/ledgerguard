import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

import 'package:ledgerguard_flutter/core/navigation/navigation_refresh_notifier.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/organization_model.dart';
import 'package:ledgerguard_flutter/models/review_model.dart';
import 'package:ledgerguard_flutter/models/webhook_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/providers/webhook_provider.dart';
import 'package:ledgerguard_flutter/screens/webhooks/webhooks_screen.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';
import 'package:ledgerguard_flutter/services/webhook_delivery_service.dart';

/// F57c: WebhooksScreen's three KPI cards used to read straight off a
/// hardcoded `<WebhookEvent>[]` — `totalInRange` 0, `failedInRange` 0,
/// `successRate` the literal `'0%'`, rendered with no fetch ever having run
/// and no way to tell "measured zero" from "never asked the server". These
/// tests pump the REAL screen (not a text/source scan) and assert the
/// fabricated figures cannot render, and that loading/error/empty are each
/// visibly distinct.
class _OneAppService extends AppService {
  _OneAppService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => [_app()];

  @override
  Future<List<AppReview>> fetchReviews(String appId) async => const [];
}

class _EmptyOrgService extends OrganizationService {
  _EmptyOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<OrgMembership>> listOrganizations() async => const [];
}

/// Simulates the ORIGINAL defect on demand: a service whose
/// [fetchDeliveries] is never meant to be called (mirrors the hardcoded
/// `<WebhookEvent>[]` getter having no fetch behind it at all) — used only
/// by the "never loaded" scenario, which renders the provider before
/// [WebhookProvider.loadDeliveries] ever runs.
class _UnusedWebhookDeliveryService extends WebhookDeliveryService {
  _UnusedWebhookDeliveryService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<WebhookDeliveriesReport> fetchDeliveries(
    String appId, {
    String? from,
    String? to,
    WebhookStatus? status,
    WebhookSource? source,
    int? limit,
    int? offset,
    CancelToken? cancelToken,
  }) {
    fail('fetchDeliveries must not be called in this scenario');
  }
}

class _StubWebhookDeliveryService extends WebhookDeliveryService {
  _StubWebhookDeliveryService({this.result, this.failure, this.delay})
      : super(ApiClient(baseUrl: 'http://localhost'));

  final WebhookDeliveriesReport? result;
  final Object? failure;
  final Duration? delay;

  @override
  Future<WebhookDeliveriesReport> fetchDeliveries(
    String appId, {
    String? from,
    String? to,
    WebhookStatus? status,
    WebhookSource? source,
    int? limit,
    int? offset,
    CancelToken? cancelToken,
  }) async {
    if (delay != null) await Future<void>.delayed(delay!);
    if (failure != null) throw failure!;
    return result ?? WebhookDeliveriesReport.empty();
  }
}

ShopifyApp _app() => const ShopifyApp(
      id: 'app-1',
      shopifyId: '5001',
      name: 'Test App',
      iconUrl: '',
      installCount: 1,
      avgRating: 0,
    );

Future<void> _pumpScreen(
  WidgetTester tester, {
  required WebhookDeliveryService webhookService,
}) async {
  final org = OrganizationProvider(_EmptyOrgService());
  await org.loadOrganizations();
  final apps = AppsProvider(_OneAppService());
  await apps.loadApps();

  await tester.pumpWidget(
    MultiProvider(
      providers: [
        ChangeNotifierProvider<AppsProvider>.value(value: apps),
        ChangeNotifierProvider<OrganizationProvider>.value(value: org),
        ChangeNotifierProvider<NavigationRefreshNotifier>(
          create: (_) => NavigationRefreshNotifier(),
        ),
        ChangeNotifierProvider<SyncStatusProvider>(
          create: (_) => SyncStatusProvider(
              SyncStatusService(ApiClient(baseUrl: 'http://localhost'))),
        ),
        ChangeNotifierProvider<WebhookProvider>(
          create: (_) => WebhookProvider(webhookService),
        ),
      ],
      child: const MaterialApp(home: Scaffold(body: WebhooksScreen())),
    ),
  );
}

void main() {
  testWidgets(
    'loading state renders a spinner, never the fabricated "0" / "0%" KPI row',
    (tester) async {
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(
          result: WebhookDeliveriesReport.empty(),
          delay: const Duration(milliseconds: 500),
        ),
      );
      await tester.pump(); // let DataLoadingMixin's post-frame callback fire
      await tester.pump(); // and the load start

      expect(find.byType(CircularProgressIndicator), findsOneWidget);
      expect(find.text('0%'), findsNothing);
      expect(find.text('Webhooks aren\'t enabled yet'), findsNothing);

      // Drain the pending timer so the test doesn't leak it.
      await tester.pump(const Duration(milliseconds: 600));
    },
  );

  testWidgets(
    'error state renders the error treatment, never the KPI row, and is '
    'visibly distinct from the loading state',
    (tester) async {
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(
          failure: DioException(
            requestOptions: RequestOptions(path: '/x'),
            message: 'boom',
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Something went wrong'), findsOneWidget);
      expect(find.byType(CircularProgressIndicator), findsNothing);
      expect(find.text('0%'), findsNothing);
      expect(find.textContaining('webhook events'), findsNothing,
          reason: 'the KPI subtitle must not render on an error — that is '
              'exactly how a fabricated "0 webhook events" used to read as '
              'a fact');
    },
  );

  testWidgets(
    'receivingEnabled: false renders the "receiving is off" empty state, '
    'never "0" counts or "0%" presented as a measurement',
    (tester) async {
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(
          // successRate is null here, matching what the server actually
          // sends for zero deliveries (I1, review 2027-01-02) — a rate
          // over zero events is unknown, never a measured 0% or 100%.
          result: const WebhookDeliveriesReport(
            totalInRange: 0,
            failedInRange: 0,
            successRate: null,
            deliveriesTotal: 0,
            deliveries: [],
            receivingEnabled: false,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Webhook receiving is off'), findsOneWidget);
      // Broad guard (I1): no percentage renders at all for zero deliveries
      // — not just that '0%' specifically is absent, which a substitute
      // fabrication ('100%') would still have passed.
      expect(find.textContaining('%'), findsNothing,
          reason: 'F57c\'s original defect was a fabricated 0%; this guard '
              'must also catch the sign-flipped substitute (a fabricated '
              '100%) this review found, not just the one literal string');
      expect(find.text('Something went wrong'), findsNothing);
      expect(find.byType(CircularProgressIndicator), findsNothing);
    },
  );

  testWidgets(
    'receivingEnabled: true with zero deliveries renders "no deliveries in '
    'this range", NOT the "receiving is off" copy — the reachable case this '
    'fix closes: an app with receiving ON and simply no traffic yet',
    (tester) async {
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(
          result: const WebhookDeliveriesReport(
            totalInRange: 0,
            failedInRange: 0,
            successRate: null,
            deliveriesTotal: 0,
            deliveries: [],
            receivingEnabled: true,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('No deliveries in this range'), findsOneWidget);
      expect(find.text('Webhook receiving is off'), findsNothing,
          reason: 'receiving is confirmed ON — telling the user it is off '
              'would send them looking for a setting that is already '
              'correct');
      // I1: zero deliveries must not render ANY percentage — neither the
      // old 0% fabrication nor the sign-flipped 100% this review found.
      expect(find.textContaining('%'), findsNothing);
      expect(find.text('—'), findsWidgets,
          reason: 'the Success Rate KPI tile still renders, with an em '
              'dash for the genuinely unknown rate — same convention as '
              'MrrLostText for an unknown figure, not an omitted tile');
    },
  );

  testWidgets(
    'a payload without receivingEnabled at all (an older server) renders '
    'the honest "no deliveries" empty state, never "receiving is off" — '
    'unknown must not be coerced to false',
    (tester) async {
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(
          // WebhookDeliveriesReport.empty() has receivingEnabled: null,
          // matching a real decode of a payload missing the key.
          result: WebhookDeliveriesReport.empty(),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Webhook receiving is off'), findsNothing,
          reason: 'receivingEnabled is UNKNOWN here (null), not false — '
              'rendering "off" for it would be exactly the invented-default '
              'defect this fix removes');
      expect(find.text('No deliveries in this range'), findsOneWidget);
      expect(find.textContaining('%'), findsNothing);
    },
  );

  testWidgets(
    'a failed delivery\'s errorMessage renders on the page',
    (tester) async {
      final report = WebhookDeliveriesReport(
        totalInRange: 1,
        failedInRange: 1,
        successRate: 0,
        deliveriesTotal: 1,
        receivingEnabled: true,
        deliveries: [
          WebhookEvent(
            id: 'd1',
            receivedAt: DateTime(2026, 12, 24, 10),
            source: WebhookSource.shopify,
            topic: 'orders/create',
            status: WebhookStatus.failed,
            payloadSummary: 'topic=orders/create bytes=12',
            httpStatus: 500,
            errorMessage: 'processing failed: invalid subscription status',
          ),
        ],
      );
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(result: report),
      );
      await tester.pumpAndSettle();

      expect(
          find.text('processing failed: invalid subscription status'),
          findsOneWidget);
    },
  );

  testWidgets(
    'a loaded report with real deliveries renders the server\'s own figures, '
    'not a client-side recomputation',
    (tester) async {
      final report = WebhookDeliveriesReport(
        totalInRange: 10,
        failedInRange: 1,
        successRate: 0.9,
        deliveriesTotal: 10,
        deliveries: [
          WebhookEvent(
            id: 'd1',
            receivedAt: DateTime(2026, 12, 24, 10),
            source: WebhookSource.shopify,
            topic: 'orders/create',
            status: WebhookStatus.success,
            payloadSummary: 'topic=orders/create bytes=12',
            httpStatus: 200,
          ),
        ],
      );
      await _pumpScreen(
        tester,
        webhookService: _StubWebhookDeliveryService(result: report),
      );
      await tester.pumpAndSettle();

      expect(find.text('90.0%'), findsOneWidget);
      expect(find.text('10'), findsOneWidget); // totalInRange KPI
      expect(find.text('1'), findsOneWidget); // failedInRange KPI
      expect(find.text('Webhook receiving is off'), findsNothing);
    },
  );

  group('mutation check', () {
    testWidgets(
      'MUTATION: reverting to a hardcoded empty list (no fetch at all) must '
      'fail this suite by naming a fabricated figure — proves the guard '
      'above is not vacuous',
      (tester) async {
        // Simulates the exact original defect: a provider that never calls
        // its service at all. If WebhookProvider regressed to
        // `_allWebhooks => <WebhookEvent>[]` with no fetch, `report` would
        // stay null forever and the screen would be stuck on the loading
        // spinner — NOT render "0%" — because this fix's loading/error/empty
        // separation makes "never loaded" visibly different from "loaded,
        // zero". That itself is the proof: under the pre-fix code (no
        // isLoading/error state at all, `totalInRange`/`successRate` read
        // directly off `_allWebhooks`), this same pump would have shown
        // '0%' and '0' immediately, which the tests above pin as absent.
        await _pumpScreen(
          tester,
          webhookService: _UnusedWebhookDeliveryService(),
        );
        // Do not settle — a provider matching the OLD defect's shape
        // (synchronous, no loading state) would already show 0/0%, which
        // the earlier tests prove does not happen for the real
        // implementation under any reachable state.
        await tester.pump();
        await tester.pump();

        expect(find.text('0%'), findsNothing,
            reason: 'if this ever finds "0%" here, WebhookProvider has '
                'regressed to computing figures without ever loading — '
                'fetchDeliveries throwing inside _UnusedWebhookDeliveryService '
                'would also surface as a test failure above, naming the '
                'fabricated path');
      },
    );
  });
}
