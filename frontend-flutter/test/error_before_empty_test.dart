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
/// `lib/screens/`, and for each one finds every place a method treats an
/// `AppsProvider`-backed apps list being empty as "render onboarding" (an
/// `LgEmptyState` or the `LgOnboardingChecklist`, found by scanning forward
/// from the emptiness check). A screen enumerated by name here would go
/// quiet the next time a screen is added or renamed — see `docs/designs/`
/// and the F57 history for exactly that failure mode in a different guard.
/// Walking the directory instead means the 43rd screen is covered the same
/// as the 1st.
///
/// A subject passes only if the gate call and the render are in the SAME
/// enclosing method, with the gate appearing first. Comparing by raw line
/// number instead of by enclosing method — an earlier version of this
/// guard did exactly that — credits a gate call that lives in a
/// completely different method (e.g. a `_buildBody()` defined textually
/// above an unrelated, ungated `build()`) just because it sits on an
/// earlier line. That is control-flow-blind: nothing guarantees the gated
/// method runs before the ungated one renders, and a later refactor that
/// moves a render from one method into the other would silently
/// reintroduce F57 with this guard still green.
void main() {
  test(
    'every screen gating an onboarding empty-state on AppsProvider.apps '
    'checks the apps outage/loading gate first, in the same method',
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

      // A class-member method/function signature: two-space indent (this
      // codebase's consistent class-body indent), ending in `{` on the same
      // line. Deliberately not a list of known method names (`build`,
      // `_buildBody`, …) — the walk has to keep working on a method nobody
      // has written yet, the same way the directory walk keeps working on a
      // screen nobody has written yet. An arrow-bodied member (`=> … ;`)
      // never matches, which is fine: none of the onboarding-render or
      // gate-call text this guard looks for can live inside one of those in
      // this codebase (they return other widgets, not the empty-state).
      final methodSignature = RegExp(r'^  \S.*\)\s*\{$');

      /// The [start, end] line-index region (inclusive) of every top-level
      /// method in the file, found by balanced-brace matching from each
      /// signature line. This is what makes the guard control-flow-aware
      /// instead of line-number-aware: two lines only "see" each other's
      /// gate/render relationship if they fall in the same region.
      List<({int start, int end})> methodRegions(List<String> lines) {
        final regions = <({int start, int end})>[];
        for (var i = 0; i < lines.length; i++) {
          if (!methodSignature.hasMatch(lines[i])) continue;
          var depth = 0;
          var end = i;
          for (var j = i; j < lines.length; j++) {
            depth += '{'.allMatches(lines[j]).length;
            depth -= '}'.allMatches(lines[j]).length;
            if (depth <= 0) {
              end = j;
              break;
            }
          }
          regions.add((start: i, end: end));
        }
        return regions;
      }

      ({int start, int end})? enclosingRegion(
          List<({int start, int end})> regions, int line) {
        for (final r in regions) {
          if (line >= r.start && line <= r.end) return r;
        }
        return null;
      }

      // Evidence that the line renders the onboarding treatment for "no
      // apps", as opposed to using the apps list for something else (a
      // filter, a count, a sync-watch trigger). Returns the absolute index
      // of the render line, or null if this isn't one of those sites.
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

      for (final entity in screensDir.listSync(recursive: true)) {
        if (entity is! File || !entity.path.endsWith('.dart')) continue;
        final lines = entity.readAsLinesSync();

        // Only files that actually read AppsProvider can have this defect
        // shape — this also keeps the scan from matching on an unrelated
        // "apps" identifier in a file that never touches the provider.
        if (!lines.any((l) => l.contains('apps_provider.dart'))) continue;

        final regions = methodRegions(lines);

        for (var i = 0; i < lines.length; i++) {
          if (!gateCondition.hasMatch(lines[i])) continue;
          final renderLine = onboardingRenderLine(lines, i);
          if (renderLine == null) continue;

          subjects.putIfAbsent(entity.path, () => []).add(i + 1);

          final renderRegion = enclosingRegion(regions, renderLine);
          // No recognisable enclosing method for the render -> cannot prove
          // a gate runs before it. Fail closed rather than skip it.
          //
          // The gate call must be WITHIN THE SAME REGION as the render
          // (not merely somewhere earlier in the file — that was the hole:
          // a gated helper defined above an unrelated, ungated `build()`
          // used to pass just by sitting on an earlier line) AND must
          // textually precede the render within that shared region.
          final gateCoversRender = renderRegion != null &&
              lines
                  .asMap()
                  .entries
                  .where((e) =>
                      e.key >= renderRegion.start &&
                      e.key <= renderRegion.end &&
                      e.value.contains('appsOutageOrLoadingGate('))
                  .any((e) => e.key < renderLine);

          if (!gateCoversRender) {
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
              '(lib/core/utils/apps_gate.dart) earlier in the SAME METHOD, '
              'so an outage or an in-flight fetch is ruled out before an '
              'empty list is read as "connect your first app". A gate '
              'living in a different method (even one defined earlier in '
              'the file) does not count — nothing guarantees it runs '
              'before the method that renders. These did not:\n'
              '${offenders.join('\n')}');
    },
  );
}
