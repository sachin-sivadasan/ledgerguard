import 'package:flutter/material.dart';

import '../core/utils/nullable_money.dart';

/// Renders a "MRR lost" table cell.
///
/// A known figure renders as "-$X.XX" (the caller styles it, typically
/// critical/red). An unknown one (F16b — the backend found no believable
/// "MRR lost" figure for a churned store whose entire recurring transaction
/// history is refunds/adjustments) renders an em dash, never "-$0.00" — that
/// would present the absence of a measurement as a measured zero loss.
///
/// Shared by the Churn report preview and the full Churn Stores screen so
/// the two cannot drift into handling `cents == null` differently.
class MrrLostText extends StatelessWidget {
  final int? cents;
  final String currency;
  final TextStyle? style;

  const MrrLostText({
    super.key,
    required this.cents,
    required this.currency,
    this.style,
  });

  @override
  Widget build(BuildContext context) {
    final text = cents == null
        ? formatCentsOrDash(null, currency)
        : '-${formatCentsOrDash(cents, currency)}';
    return Text(text, style: style);
  }
}
