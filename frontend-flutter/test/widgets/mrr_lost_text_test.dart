import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:ledgerguard_flutter/widgets/mrr_lost_text.dart';

/// F16b review: the Churn report's backend half (MRRLostUnknown) was
/// invisible to the client. `mrrLostCents: (json['mrrLostCents'] as
/// num?)?.toInt() ?? 0` turned an explicit server "we cannot tell" into a
/// measured zero, rendered as "-$0.00" — F67's class (hardcoded zeros
/// presented as measurements), on a field no existing guard covered.
void main() {
  testWidgets('a known figure renders as a negative currency amount',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: MrrLostText(cents: 298000, currency: 'USD'),
        ),
      ),
    );

    expect(find.textContaining('2,980.00'), findsOneWidget);
    expect(find.text('—'), findsNothing);
  });

  testWidgets(
      'an unknown figure renders an em dash, never "-\$0.00"',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: MrrLostText(cents: null, currency: 'USD'),
        ),
      ),
    );

    expect(find.text('—'), findsOneWidget);
    expect(find.textContaining('0.00'), findsNothing,
        reason: 'a null (unknown) figure must never render any currency '
            'amount, least of all a zero that reads as a measurement');
  });
}
