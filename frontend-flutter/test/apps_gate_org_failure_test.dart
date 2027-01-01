import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/core/utils/apps_gate.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/models/organization_model.dart';
import 'package:ledgerguard_flutter/providers/apps_provider.dart';
import 'package:ledgerguard_flutter/providers/organization_provider.dart';
import 'package:ledgerguard_flutter/services/app_service.dart';
import 'package:ledgerguard_flutter/services/organization_service.dart';
import 'package:ledgerguard_flutter/widgets/lg_service_unavailable.dart';

/// C1: `app.dart`'s `_onOrgChanged` only calls `AppsProvider.loadApps()`
/// once `OrganizationProvider.currentOrg != null && error == null`. During a
/// whole-backend outage the organization load itself fails, so
/// `AppsProvider.loadApps()` is never called at all — `apps` sits forever at
/// `[]`, `error` at `null`, `isLoading` at `false`. That triple was
/// previously indistinguishable, by [appsOutageOrLoadingGate] alone, from a
/// brand-new account with genuinely nothing to load — every one of the 43
/// screens that call it (everything except `AppsScreen`, which happens to
/// kick off its own independent `loadApps()`) showed onboarding copy
/// throughout the outage.
///
/// This test exercises [appsOutageOrLoadingGate] directly rather than
/// pumping 43 separate screens, because every one of them calls this exact
/// function with no screen-specific branching on the result — proving the
/// function's behavior proves it for all 43 by construction. A focused,
/// screen-level proof for the two scenarios that matter in practice
/// (`AppsScreen`, the one the brief names explicitly, and `DashboardScreen`,
/// the one that renders the zeroed-KPI onboarding treatment instead of
/// `LgEmptyState`) lives in `test/widgets/apps_screen_outage_not_onboarding_test.dart`.
///
/// Uses `testWidgets` rather than plain `test`, matching this codebase's
/// existing pattern for anything that constructs an [AppsProvider]: its
/// constructor fires an unawaited SharedPreferences read
/// (`_clearLegacyDemoPref`), which needs Flutter's test bindings —
/// and, specifically, the mocked platform channels `testWidgets` wires up —
/// initialized first.

DioException _serviceUnavailable(String path) => DioException(
      requestOptions: RequestOptions(path: path),
      response:
          Response(requestOptions: RequestOptions(path: path), statusCode: 503),
      type: DioExceptionType.badResponse,
    );

DioException _notFound(String path) => DioException(
      requestOptions: RequestOptions(path: path),
      response:
          Response(requestOptions: RequestOptions(path: path), statusCode: 404),
      type: DioExceptionType.badResponse,
    );

/// Throws [_exception] from `get()` without ever touching Dio, a real
/// network call, or ApiClient's `_AuthInterceptor` (which calls
/// `FirebaseAuth.instance` and hangs in a test that never initialized
/// Firebase). This still exercises the REAL, non-overridden
/// [OrganizationService.listOrganizations] — only the transport underneath
/// it is faked — so the service-layer fix is actually exercised, not
/// assumed.
class _FakeApiClient extends ApiClient {
  _FakeApiClient(this._exception) : super(baseUrl: 'http://localhost');
  final DioException _exception;

  @override
  Future<Response<T>> get<T>(
    String path, {
    Map<String, dynamic>? queryParameters,
    Options? options,
    CancelToken? cancelToken,
  }) async {
    throw _exception;
  }
}

/// Succeeds `GET /api/v1/orgs` with one membership, then throws
/// [_exception] for the `GET /api/v1/orgs/{id}` auto-select that follows —
/// exercising the REAL (non-overridden) `OrganizationService` across BOTH
/// calls, so the I1 fix (the swallow in `getOrganization`, the sibling of
/// the one already fixed in `listOrganizations`) is exercised rather than
/// assumed.
class _ListSucceedsGetFailsApiClient extends ApiClient {
  _ListSucceedsGetFailsApiClient(this._exception)
      : super(baseUrl: 'http://localhost');
  final DioException _exception;

  @override
  Future<Response<T>> get<T>(
    String path, {
    Map<String, dynamic>? queryParameters,
    Options? options,
    CancelToken? cancelToken,
  }) async {
    if (path == '/api/v1/orgs') {
      return Response<T>(
        requestOptions: RequestOptions(path: path),
        statusCode: 200,
        data: {
          'organizations': [
            {'org_id': 'org-1', 'role': 'OWNER', 'status': 'ACTIVE'},
          ],
        } as T,
      );
    }
    throw _exception;
  }
}

class _FailingOrgService extends OrganizationService {
  _FailingOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  int callCount = 0;

  @override
  Future<List<OrgMembership>> listOrganizations() async {
    callCount++;
    throw _serviceUnavailable('/api/v1/orgs');
  }
}

class _EmptyOrgService extends OrganizationService {
  _EmptyOrgService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<OrgMembership>> listOrganizations() async => const [];
}

class _WorkingOrgService extends OrganizationService {
  _WorkingOrgService(this._org) : super(ApiClient(baseUrl: 'http://localhost'));
  final Organization _org;

  @override
  Future<List<OrgMembership>> listOrganizations() async => [
        OrgMembership.fromJson({
          'org_id': _org.id,
          'role': 'OWNER',
          'status': 'ACTIVE',
        }),
      ];

  @override
  Future<Organization?> getOrganization(String orgId) async => _org;
}

class _EmptyAppsService extends AppService {
  _EmptyAppsService() : super(ApiClient(baseUrl: 'http://localhost'));

  @override
  Future<List<ShopifyApp>> fetchApps() async => const [];
}

Organization _org() => Organization.fromJson({
      'id': 'org-1',
      'name': 'Acme',
      'slug': 'acme',
      'plan_tier': 'PRO',
    });

void main() {
  testWidgets(
    'a failed organization load is surfaced, not read as "no apps yet", '
    'even though AppsProvider was never asked',
    (tester) async {
      final org = OrganizationProvider(_FailingOrgService());
      await org.loadOrganizations();
      expect(org.isServiceUnavailable, isTrue,
          reason: 'a 503 on the org load must leave OrganizationProvider '
              'carrying the outage flag — if this fails, OrganizationProvider '
              'itself stopped setting it, a different defect than the one '
              'this test pins');

      // The exact triple app.dart leaves AppsProvider at when the org load
      // fails and _onOrgChanged's guard (currentOrg != null && error == null)
      // never fires: never asked, not loading, no error of its own.
      final apps = AppsProvider(_EmptyAppsService());
      expect(apps.apps, isEmpty);
      expect(apps.error, isNull);
      expect(apps.isLoading, isFalse);

      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNotNull,
          reason: 'the gate returned null — meaning every one of the 43 '
              'screens would fall through to their own "apps.isEmpty" '
              'check and render onboarding copy during a total outage, '
              'which is the exact defect (F57/C1) this gate exists to close');
    },
  );

  testWidgets(
    'a 404 on /api/v1/orgs — what a no-database boot actually returns, '
    'because the org routes are never registered — is surfaced too, not '
    'swallowed into "zero organizations"',
    (tester) async {
      // Exercises the REAL OrganizationService.listOrganizations (no
      // override) against a fake transport, because the defect this pins
      // was IN that method: it used to catch every non-503 DioException
      // and return an empty list, which reads identically to a genuinely
      // org-less account. A 503 is the easy case (OrganizationProvider's
      // own branch is straightforward); a 404 is the one a real
      // no-database boot produces, and it has to reach OrganizationProvider
      // as a failure, not as "this account has zero organizations".
      final org = OrganizationProvider(
        OrganizationService(_FakeApiClient(_notFound('/api/v1/orgs'))),
      );
      await org.loadOrganizations();

      expect(org.isServiceUnavailable, isFalse,
          reason: 'a 404 is not a 503 — it must not be reported as the '
              '"service unavailable" case, which would also be wrong, '
              'just in a different way');
      expect(org.error, isNotNull,
          reason: 'a 404 must still leave OrganizationProvider carrying '
              'an error. If this is null, OrganizationService went back '
              'to swallowing it into an empty membership list, which is '
              'indistinguishable from a genuinely org-less account and '
              'is exactly how a no-database boot (the org routes never '
              'get registered, see router.go\'s OrgHandler != nil gate) '
              'would show every one of the 43 screens onboarding copy '
              'for the entire session, not one frame');
      expect(org.currentOrg, isNull);

      final apps = AppsProvider(_EmptyAppsService());
      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNotNull,
          reason: 'the gate must surface this 404 the same as any other '
              'org-level failure — it checks org.error, not only the 503 '
              'flag, for exactly this case');
    },
  );

  testWidgets(
    'I1: listOrganizations succeeding with a membership, followed by '
    'getOrganization failing (anything non-503) on the auto-select that '
    'follows, is surfaced — not swallowed into "zero organizations" one '
    'call deeper',
    (tester) async {
      // Exercises the REAL (non-overridden) OrganizationService across
      // BOTH calls loadOrganizations makes on this path: listOrganizations
      // succeeds with one membership, which triggers selectOrganization,
      // which calls getOrganization — and THAT is the call that fails
      // here. This is C1 one level down: the same ambiguous triple, reached
      // through the auto-select path instead of the list call.
      final org = OrganizationProvider(
        OrganizationService(
          _ListSucceedsGetFailsApiClient(_notFound('/api/v1/orgs/org-1')),
        ),
      );
      await org.loadOrganizations();

      expect(org.currentOrg, isNull);
      expect(org.error, isNotNull,
          reason: 'getOrganization failing must still leave '
              'OrganizationProvider carrying an error. If this is null, '
              'OrganizationService.getOrganization went back to '
              'swallowing the failure into `null`, which reads exactly '
              'like a genuinely org-less account one call deeper than '
              'the listOrganizations fix covers');

      final apps = AppsProvider(_EmptyAppsService());
      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNotNull,
          reason: 'the gate must surface this failure the same as the '
              'listOrganizations case — both reach OrganizationProvider '
              'as org.error now');
    },
  );

  testWidgets(
    'the org-outage widget retries the ORGANIZATION load, not the apps load',
    (tester) async {
      final orgService = _FailingOrgService();
      final org = OrganizationProvider(orgService);
      await org.loadOrganizations();
      expect(orgService.callCount, 1);

      final apps = AppsProvider(_EmptyAppsService());
      var appsRetried = false;
      final gate = appsOutageOrLoadingGate(
        apps,
        org,
        onRetry: () => appsRetried = true,
      );

      expect(gate, isA<LgServiceUnavailable>(),
          reason: 'an org-level 503 must render the same outage widget an '
              'apps-level 503 does, not some bespoke org-only treatment — '
              'consistency is what makes this a reorder, not a new UI');
      final widget = gate as LgServiceUnavailable;
      expect(widget.onRetry, isNotNull);

      widget.onRetry!();
      await tester.pump();

      expect(orgService.callCount, 2,
          reason: 'tapping retry on the org-outage widget must re-drive '
              'OrganizationProvider.loadOrganizations(), which is the only '
              'thing that can ever get AppsProvider asked in the first '
              'place — retrying the apps fetch alone can never recover '
              'from an org-level failure');
      expect(appsRetried, isFalse,
          reason: 'retrying the wrong provider is not a fix — it would show '
              'a spinner that clears on success without ever having fixed '
              'the org state that caused the outage');
    },
  );

  testWidgets(
    'org loading in flight is shown as loading, not onboarding',
    (tester) async {
      final org = OrganizationProvider(_EmptyOrgService());
      final apps = AppsProvider(_EmptyAppsService());

      // Start the load but do not await it — this is the in-flight window.
      final future = org.loadOrganizations();
      expect(org.isLoading, isTrue);

      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNotNull,
          reason: 'an org load still in flight must not be read as '
              '"no apps yet" either — the account might turn out to have '
              'apps once the org (and then the apps fetch) resolves');

      await future; // let it settle so the test does not leak a pending timer
    },
  );

  testWidgets(
    'a genuinely new user — org loaded, zero memberships, zero apps — '
    'still falls through to the real onboarding empty-state',
    (tester) async {
      final org = OrganizationProvider(_EmptyOrgService());
      await org.loadOrganizations();
      expect(org.isLoading, isFalse);
      expect(org.error, isNull);
      expect(org.currentOrg, isNull,
          reason: 'zero memberships is a real, successfully-resolved state '
              '— not an error and not still loading');

      final apps = AppsProvider(_EmptyAppsService());
      await apps.loadApps();

      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNull,
          reason: 'a genuinely empty, fully-resolved account must still '
              'fall through to the caller\'s own onboarding empty-state — '
              'the org-outage fix must not trade a false "onboarding" for a '
              'false, permanent "loading" on every new signup');
    },
  );

  testWidgets(
    'a genuinely new user whose org load succeeded and has real apps '
    'is unaffected',
    (tester) async {
      final realOrg = _org();
      final org = OrganizationProvider(_WorkingOrgService(realOrg));
      await org.loadOrganizations();
      expect(org.currentOrg, isNotNull);

      final apps = AppsProvider(_EmptyAppsService());
      final gate = appsOutageOrLoadingGate(apps, org, onRetry: apps.loadApps);
      expect(gate, isNull,
          reason: 'a healthy org with a genuinely empty apps list must '
              'still read as "connect your first app", not an outage');
    },
  );
}
