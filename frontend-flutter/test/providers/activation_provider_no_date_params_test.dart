import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/providers/activation_provider.dart';
import 'package:ledgerguard_flutter/services/activation_service.dart';

import '../helpers/fake_api_client.dart';

/// F62 (audit 2026-12-30): the Activation report's date-range picker on the
/// screen was wired to `ActivationProvider.setDateRange`, which re-loaded the
/// report with `from`/`to` query params — and `GetActivation` on the backend
/// never read them (`buildActivationReport` takes no date-range argument at
/// all; the report is all-time by design, same as the Installs report's
/// lifecycle/conversion tiles). Picking a range therefore changed nothing a
/// user could see. The fix removes the control and the params it sent,
/// rather than inventing a windowed semantics the handler never had.
///
/// This exercises the actual request `ActivationProvider` sends (not just
/// `ActivationService` called directly with no args), so reverting the
/// provider back to resolving and sending a date range fails this test.
void main() {
  test('ActivationProvider.loadReport sends no from/to query parameters',
      () async {
    final api = FakeApiClient(jsonBody: {
      'installs': 10,
      'paid': 2,
      'overallPct': 0.2,
      'stages': [],
    });
    final provider = ActivationProvider(ActivationService(api));

    await provider.loadReport('app1');

    final (path, query) = api.lastGet!;
    expect(path, '/api/v1/apps/app1/reports/activation');
    expect(query == null || query.isEmpty, isTrue,
        reason: 'the handler this hits never reads from/to; sending them '
            'reintroduces the inert date-range control (F62)');
  });

  test('ActivationProvider has no date-range state to wire a picker to', () {
    // setSelectedApp/loadReport and the getters below are the provider's
    // whole public surface; there is deliberately no dateRange getter or
    // setDateRange method for a screen to bind a date-range picker to.
    final provider = ActivationProvider(
      ActivationService(FakeApiClient(jsonBody: const {})),
    );
    expect(provider.selectedAppId, isNull);
    expect(provider.report, isNull);
  });
}
