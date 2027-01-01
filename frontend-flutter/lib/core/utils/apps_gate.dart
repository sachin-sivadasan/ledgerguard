import 'package:flutter/material.dart';

import '../../providers/apps_provider.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_service_unavailable.dart';

/// Resolves what an empty [AppsProvider.apps] list means right now, so a
/// screen does not have to guess.
///
/// An empty list is ambiguous on its own: it is the correct shape for "this
/// account has never connected an app" (render onboarding) AND for "the
/// apps fetch failed, or is still in flight" (the provider already carries
/// an error / loading state for exactly that). Every screen that gated its
/// onboarding empty-state on `apps.isEmpty` alone, without checking
/// [AppsProvider.error] / [AppsProvider.isServiceUnavailable] /
/// [AppsProvider.isLoading] first, collapsed those into the friendliest
/// reading — which is how a backend outage rendered as the onboarding
/// screen (F57, ordering half).
///
/// Returns the widget to show for an outage or an in-flight fetch, or
/// `null` when the caller should fall through to its own `apps.isEmpty`
/// check — which, by the time this returns null, is safe to read as "truly
/// no apps yet", because the error/loading cases have already been ruled
/// out.
///
/// This does not invent a value: it never fabricates an error or a zero —
/// it only reorders checks that already exist on [AppsProvider], so a
/// screen consults them before deciding an empty list means "onboarding".
Widget? appsOutageOrLoadingGate(
  AppsProvider apps, {
  required VoidCallback onRetry,
}) {
  if (apps.apps.isNotEmpty) return null;
  if (apps.isServiceUnavailable) {
    return LgServiceUnavailable(onRetry: onRetry);
  }
  if (apps.error != null) {
    return LgErrorState(message: apps.error!, onRetry: onRetry);
  }
  if (apps.isLoading) {
    return const Center(child: CircularProgressIndicator());
  }
  return null;
}
