import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:ledgerguard_flutter/widgets/lg_service_unavailable.dart';

/// F57: 24 of 25 report screens rendered "Retrying automatically..." with no
/// real timer behind them; only DashboardProvider has one. The widget must
/// only claim automatic retry when the caller explicitly says it is real
/// (autoRetrying: true), and must default to an honest manual-retry message
/// otherwise.
void main() {
  testWidgets(
      'defaults to the honest manual-retry message when autoRetrying is not set',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: LgServiceUnavailable()),
      ),
    );

    expect(find.text('The backend service is unreachable. Tap Retry to try again.'),
        findsOneWidget);
    expect(
        find.text('The backend service is unreachable. Retrying automatically...'),
        findsNothing);
  });

  testWidgets('shows the automatic-retry message only when autoRetrying is true',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: LgServiceUnavailable(autoRetrying: true)),
      ),
    );

    expect(
        find.text('The backend service is unreachable. Retrying automatically...'),
        findsOneWidget);
    expect(find.text('The backend service is unreachable. Tap Retry to try again.'),
        findsNothing);
  });

  testWidgets('explicit autoRetrying: false is the same as the default',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: LgServiceUnavailable(autoRetrying: false)),
      ),
    );

    expect(find.text('The backend service is unreachable. Tap Retry to try again.'),
        findsOneWidget);
  });
}
