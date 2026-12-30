import 'package:flutter/material.dart';
import '../theme/app_spacing.dart';
import 'lg_card.dart';

/// Shown when the backend returns 503 (e.g. database down).
class LgServiceUnavailable extends StatelessWidget {
  final VoidCallback? onRetry;

  /// True only when a REAL timer behind this screen is already retrying on
  /// its own (e.g. DashboardProvider's `_retryTimer`). Default false.
  ///
  /// F57: this widget used to claim "Retrying automatically..." unconditionally
  /// on all 25 call sites, but only DashboardProvider ever wired an actual
  /// `Timer` — the other 24 screens' providers call `retryLoad` only from the
  /// manual "Retry Now" button, with nothing auto-firing it. A developer on
  /// any report screen was told a retry was already in flight when none was.
  /// Rather than build 24 real timers to match the claim, the claim is now
  /// honest about which screens actually have one: false is the default, and
  /// only the one caller with a real timer sets it true.
  final bool autoRetrying;

  const LgServiceUnavailable({
    super.key,
    this.onRetry,
    this.autoRetrying = false,
  });

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final message = autoRetrying
        ? 'The backend service is unreachable. Retrying automatically...'
        : 'The backend service is unreachable. Tap Retry to try again.';
    return Center(
      child: LgCard(
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: LgSpacing.s1200),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Icon(Icons.cloud_off, size: 48, color: Colors.orange),
              const SizedBox(height: LgSpacing.s400),
              Text('Service Temporarily Unavailable',
                  style: theme.textTheme.titleMedium),
              const SizedBox(height: LgSpacing.s200),
              Text(
                message,
                style: theme.textTheme.bodySmall,
                textAlign: TextAlign.center,
              ),
              if (onRetry != null) ...[
                const SizedBox(height: LgSpacing.s400),
                FilledButton.icon(
                  onPressed: onRetry,
                  icon: const Icon(Icons.refresh, size: 18),
                  label: const Text('Retry Now'),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
