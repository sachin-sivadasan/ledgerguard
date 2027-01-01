import 'package:flutter/material.dart';

import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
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
/// **[org] is not optional context — it is load-bearing.** `app.dart`'s
/// `_onOrgChanged` only ever calls `AppsProvider.loadApps()` once
/// `OrganizationProvider.currentOrg != null && error == null`. When the
/// organization load itself fails (a whole-backend outage, not merely an
/// apps-specific one), `AppsProvider.loadApps()` is **never called at
/// all** — `apps` sits forever at `[]`, `error` at `null`, `isLoading` at
/// `false`, a triple this function cannot tell apart from "brand-new
/// account, genuinely nothing to load" by looking at [apps] alone. That
/// was F57's headline scenario surviving the first fix: every screen
/// except `AppsScreen` (which happens to kick off its own `loadApps()`
/// independently) still showed onboarding copy throughout a total outage,
/// because nothing here had ever been told the REAL failure was one level
/// up, at the organization. Checking [org] first is what surfaces that.
///
/// Returns the widget to show for an outage or an in-flight fetch at
/// EITHER layer, or `null` when the caller should fall through to its own
/// `apps.isEmpty` check — which, by the time this returns null, is safe to
/// read as "truly no apps yet", because every error/loading case at both
/// the organization and the apps layer has already been ruled out.
///
/// Deliberately NOT treated as "still resolving": `org.currentOrg == null`
/// with no error and not loading. As of this fix that triple is reached
/// ONLY on genuine success — `OrganizationProvider.loadOrganizations`
/// completing with zero memberships — because `OrganizationService`'s two
/// calls on this path (`listOrganizations`, then `getOrganization` if a
/// membership needs auto-selecting) no longer swallow a failure into it
/// (I1): both used to catch any non-503 `DioException` and return an
/// empty list / `null`, which read as this exact "zero orgs" triple
/// whether the cause was a genuinely org-less account or a failed
/// request. Fixed the same way in both places — no catch of their own,
/// matching `AppService.fetchApps()`, so the failure reaches
/// `OrganizationProvider`'s own try/catch and sets `error` instead.
///
/// Given that, a real, load-bearing "zero organizations" success state
/// falling through to the caller's ordinary "no apps" handling is the
/// correct behaviour, not a gap: treating it as a perpetual spinner would
/// trade one wrong screen for a worse one that can never resolve. The
/// organization layer having its own onboarding treatment for "zero orgs"
/// is a separate concern from the one this function closes.
///
/// This does not invent a value: it never fabricates an error or a zero —
/// it only reorders checks that already exist on [AppsProvider] and
/// [OrganizationProvider], so a screen consults them before deciding an
/// empty list means "onboarding".
Widget? appsOutageOrLoadingGate(
  AppsProvider apps,
  OrganizationProvider org, {
  required VoidCallback onRetry,
}) {
  if (apps.apps.isNotEmpty) return null;

  if (org.isServiceUnavailable) {
    return LgServiceUnavailable(onRetry: org.loadOrganizations);
  }
  if (org.error != null) {
    return LgErrorState(message: org.error!, onRetry: org.loadOrganizations);
  }
  if (org.isLoading) {
    return const Center(child: CircularProgressIndicator());
  }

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
