import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// Guards the "ordering half" of F57: a screen must not read an empty
/// [AppsProvider.apps] list as "this account has never connected an app"
/// before it has ruled out the other reason that list can be empty — the
/// apps fetch itself failed, or is still in flight. Checking emptiness
/// first collapses an outage into the friendliest of the three readings,
/// which is how a backend outage rendered as the onboarding screen.
///
/// This is a SOURCE SCAN, not a widget test, and it DISCOVERS its own
/// subjects rather than listing them: it walks every file under
/// `lib/screens/`, and for each one finds every place the build method
/// treats an `AppsProvider`-backed apps list being empty as "render
/// onboarding" (an `LgEmptyState` or the `LgOnboardingChecklist`, found by
/// scanning forward from the emptiness check). A screen enumerated by name
/// here would go quiet the next time a screen is added or renamed — see
/// `docs/designs/` and the F57 history for exactly that failure mode in a
/// different guard. Walking the directory instead means the 43rd screen is
/// covered the same as the 1st.
///
/// A subject passes only if, earlier in the same file, it calls the shared
/// `appsOutageOrLoadingGate` helper (`lib/core/utils/apps_gate.dart`) —
/// the one place `AppsProvider.error` / `isServiceUnavailable` / `isLoading`
/// are consulted before the emptiness check is allowed to mean "onboarding".
void main() {
  test(
    'every screen gating an onboarding empty-state on AppsProvider.apps '
    'checks the apps outage/loading gate first',
    () {
      final screensDir = Directory('lib/screens');
      expect(screensDir.existsSync(), isTrue,
          reason: 'lib/screens/ does not exist — the walk below would '
              'vacuously pass over zero files, which is worse than failing '
              'loudly.');

      // Matches "apps.isNotEmpty", "apps.isEmpty", "appsList.isNotEmpty",
      // "appsList.isEmpty", etc. — any identifier ending in a word built on
      // "apps" immediately followed by the empty/non-empty check. This is
      // deliberately loose: the point is to find every shape the codebase
      // uses for "does AppsProvider have any apps", not one hardcoded
      // spelling.
      final gateCondition = RegExp(r'[Aa]pps\w*\.(isNotEmpty|isEmpty)\b');
      const lookaheadLines = 25;

      // Evidence that the line renders the onboarding treatment for "no
      // apps", as opposed to using the apps list for something else (a
      // filter, a count, a sync-watch trigger). Returns the absolute index
      // of the render line, or null if this isn't one of those sites.
      //
      // What has to come before the gate is the RENDER, not the condition
      // text: the emptiness check and the render are usually a few lines
      // apart (`final hasApps = …; … if (!hasApps) return …LgEmptyState…`),
      // and the gate is correctly inserted between them. Comparing the gate
      // against the condition line instead of the render line would reject
      // that — and every correct fix in this codebase — as still broken.
      int? onboardingRenderLine(List<String> lines, int fromIndex) {
        final end = (fromIndex + lookaheadLines).clamp(0, lines.length);
        for (var j = fromIndex; j < end; j++) {
          if (lines[j].contains('LgEmptyState(') ||
              lines[j].contains('LgOnboardingChecklist(')) {
            return j;
          }
        }
        return null;
      }

      final subjects = <String, List<int>>{}; // path -> 1-based line numbers
      final offenders = <String>[];

      // A build method's own lifecycle helpers (initState, a loader fired
      // from it, etc.) routinely touch AppsProvider.apps for unrelated
      // reasons (deciding whether to start a sync watch, for instance) and
      // can sit textually earlier in the file than the widget's actual
      // build method. Scanning from file-start would let an unrelated
      // early match "borrow" a real gate call that appears later, inside
      // build — so the walk only looks at the part of the file that is
      // actually building UI: from the first `Widget build(...)` or
      // `Widget _buildBody(...)` signature onward.
      final buildSignature =
          RegExp(r'Widget\s+(build\(BuildContext context\)|_buildBody\()');

      for (final entity in screensDir.listSync(recursive: true)) {
        if (entity is! File || !entity.path.endsWith('.dart')) continue;
        final lines = entity.readAsLinesSync();

        // Only files that actually read AppsProvider can have this defect
        // shape — this also keeps the scan from matching on an unrelated
        // "apps" identifier in a file that never touches the provider.
        if (!lines.any((l) => l.contains('apps_provider.dart'))) continue;

        var scanFrom = lines.indexWhere((l) => buildSignature.hasMatch(l));
        if (scanFrom < 0) scanFrom = 0;

        // Found ahead of the per-line loop below, deliberately: the gate
        // call and the emptiness check it must precede can land on either
        // side of each other textually depending on how a given screen is
        // shaped (the emptiness check is sometimes the very next line after
        // the gate). A single forward pass that only "remembers" a gate
        // call once the loop reaches its line would never credit a gate
        // that appears after the condition line but still before the
        // actual render — so this looks at the whole scanned region first.
        int? firstGateCallLine; // 0-based index of appsOutageOrLoadingGate(
        for (var i = scanFrom; i < lines.length; i++) {
          if (lines[i].contains('appsOutageOrLoadingGate(')) {
            firstGateCallLine = i;
            break;
          }
        }

        for (var i = scanFrom; i < lines.length; i++) {
          if (!gateCondition.hasMatch(lines[i])) continue;
          final renderLine = onboardingRenderLine(lines, i);
          if (renderLine == null) continue;

          subjects.putIfAbsent(entity.path, () => []).add(i + 1);

          final gateIsBefore =
              firstGateCallLine != null && firstGateCallLine < renderLine;
          if (!gateIsBefore) {
            offenders.add('${entity.path}:${i + 1}');
          }
        }
      }

      final totalSubjects =
          subjects.values.fold<int>(0, (sum, lines) => sum + lines.length);
      final totalFiles = subjects.length;

      if (totalFiles == 0) {
        fail('Discovered zero screens gating an onboarding empty-state on '
            'AppsProvider.apps. That is not a clean bill of health — it '
            'means the walk found nothing to check, which is exactly the '
            'silent-pass failure mode this guard exists to avoid. Check '
            'lib/screens/ exists and apps_provider.dart is still imported '
            'somewhere under it.');
      }

      expect(offenders, isEmpty,
          reason:
              'Found $totalSubjects onboarding-empty-state site(s) across '
              '$totalFiles screen file(s) gated on AppsProvider.apps being '
              'empty. Every one of them must call appsOutageOrLoadingGate '
              '(lib/core/utils/apps_gate.dart) earlier in the same file, so '
              'an outage or an in-flight fetch is ruled out before an empty '
              'list is read as "connect your first app". These did not:\n'
              '${offenders.join('\n')}');
    },
  );
}
