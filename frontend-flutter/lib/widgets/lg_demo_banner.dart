import 'package:flutter/material.dart';

import '../theme/app_colors.dart';
import '../theme/app_spacing.dart';

/// Says, on every screen, that the numbers belong to the sample app.
///
/// Stage A seeded the demo app with REAL rows — subscriptions, transactions and
/// snapshots derived by the production ledger rebuild — precisely so no screen
/// has to special-case it. The cost of that is that nothing about the data looks
/// unusual, so without this the only clue is a `[DEMO] ` prefix in the app
/// switcher, which a developer can rename away.
///
/// It is driven by the server's `is_demo`, not by a client flag and not by the
/// name prefix (ADR-055).
class LgDemoBanner extends StatelessWidget {
  const LgDemoBanner({super.key});

  @override
  Widget build(BuildContext context) {
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: LgSpacing.s400),
      padding: const EdgeInsets.symmetric(
        horizontal: LgSpacing.s400,
        vertical: LgSpacing.s300,
      ),
      decoration: BoxDecoration(
        color: LgColors.attentionBg,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: LgColors.warning),
      ),
      child: Row(
        children: [
          Icon(Icons.science_outlined, size: 18, color: LgColors.warning),
          const SizedBox(width: LgSpacing.s300),
          Expanded(
            child: Text(
              'Sample app — these numbers are example data, not your revenue. '
              'Turn demo mode off in Settings to remove it.',
              style: TextStyle(fontSize: 13, color: LgColors.warning),
            ),
          ),
        ],
      ),
    );
  }
}
