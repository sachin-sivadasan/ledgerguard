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
/// enclosing method, with the gate appearing first.
///
/// Getting "same enclosing method" right took two passes:
///
/// 1. Comparing by raw line number instead of by enclosing method — the
///    first version of this guard did exactly that — credits a gate call
///    that lives in a completely different method (e.g. a `_buildBody()`
///    defined textually above an unrelated, ungated `build()`) just
///    because it sits on an earlier line. Fixed by computing each method's
///    line range via brace matching and requiring both the gate call and
///    the render to fall in the same range.
/// 2. Counting braces with a naive `'{'.allMatches(line).length` over raw
///    text is blind to Dart string and comment syntax: a single `'{'` in a
///    log message (`final extra = '{';`) looks like a real, unmatched
///    opening brace, so the "method" containing it never closes and
///    quietly swallows every method after it — including a real,
///    ungated `build()` — which then gets credited by a gate call that
///    isn't even in it. [structuralBraceCounts] fixes this by lexing the
///    file (strings, raw strings, triple-quoted strings, line and nested
///    block comments, escaped quotes) and only counting `{`/`}` that are
///    genuine code punctuation.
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
      // codebase's consistent class-body indent), ending in `{` — with an
      // optional `async` / `async*` / `sync*` modifier between the
      // parameter list and the brace. Deliberately not a list of known
      // method names (`build`, `_buildBody`, …) — the walk has to keep
      // working on a method nobody has written yet, the same way the
      // directory walk keeps working on a screen nobody has written yet.
      // An arrow-bodied member (`=> … ;`) never matches, which is fine:
      // none of the onboarding-render or gate-call text this guard looks
      // for can live inside one of those in this codebase (they return
      // other widgets, not the empty-state) — and a render that genuinely
      // lived only inside one would correctly fail closed below (no
      // enclosing region found), not be silently skipped.
      final methodSignature =
          RegExp(r'^  \S.*\)\s*(async\*?|sync\*)?\s*\{$');

      /// The [start, end] line-index region (inclusive) of every top-level
      /// method in the file, found by balanced-brace matching from each
      /// signature line using STRUCTURAL brace counts (see
      /// [structuralBraceCounts] — braces inside strings/comments never
      /// contribute). This is what makes the guard control-flow-aware
      /// instead of line-number-aware: two lines only "see" each other's
      /// gate/render relationship if they fall in the same region.
      ///
      /// Returns null if any region looks unsound: one that never closes
      /// before EOF, or one that runs into a second top-level method
      /// signature before closing (methods are siblings in this codebase,
      /// never nested in each other — seeing a second signature while
      /// still "inside" the first means the brace count merged two
      /// methods, exactly the failure mode this guard exists to catch in
      /// itself). Either is treated as "this file could not be read
      /// reliably", not as "skip it and hope" — a guard that goes quiet on
      /// the hardest-to-parse file is how this class of defect survives.
      ({List<({int start, int end})> regions, String? unparseableReason})
          methodRegions(List<String> lines, List<int> opens, List<int> closes) {
        final regions = <({int start, int end})>[];
        for (var i = 0; i < lines.length; i++) {
          if (!methodSignature.hasMatch(lines[i])) continue;
          var depth = 0;
          var end = -1;
          for (var j = i; j < lines.length; j++) {
            depth += opens[j] - closes[j];
            if (depth <= 0) {
              end = j;
              break;
            }
            if (j > i && methodSignature.hasMatch(lines[j])) {
              return (
                regions: regions,
                unparseableReason: 'a method region starting at line '
                    '${i + 1} runs into another method signature at line '
                    '${j + 1} before closing — the brace count likely '
                    'merged two methods (commonly caused by an unmatched '
                    '{ or } inside a string/comment this scan failed to '
                    'strip correctly)',
              );
            }
          }
          if (end < 0) {
            return (
              regions: regions,
              unparseableReason: 'a method region starting at line '
                  '${i + 1} never closes before end of file',
            );
          }
          regions.add((start: i, end: end));
        }
        return (regions: regions, unparseableReason: null);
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
      //
      // Runs against MASKED lines (see [structuralBraceCounts]) like every
      // other text search below — a render call spelled out in a comment
      // or a string is not a render.
      int? onboardingRenderLine(List<String> maskedLines, int fromIndex) {
        final end = (fromIndex + lookaheadLines).clamp(0, maskedLines.length);
        for (var j = fromIndex; j < end; j++) {
          if (maskedLines[j].contains('LgEmptyState(') ||
              maskedLines[j].contains('LgOnboardingChecklist(')) {
            return j;
          }
        }
        return null;
      }

      // A gate call at [callLine] "counts" only if its RESULT is actually
      // used on the path that matters — returned directly, or assigned to
      // a local that is then null-checked and returned. An assignment
      // nobody reads is not a guard: `appsOutageOrLoadingGate(...);` as a
      // bare statement, or `final x = appsOutageOrLoadingGate(...);`
      // followed by nothing, changes nothing about what the method
      // renders. This is the second half of the fix for the guard being
      // fooled by a commented-out call — that half is the masked-line
      // search above; this half is for a call that is textually real but
      // whose result is thrown away.
      bool gateResultIsUsed(
          List<String> maskedLines, int callLine, int regionEnd) {
        final returnKeyword = RegExp(r'\breturn\b');
        final callText = 'appsOutageOrLoadingGate(';

        // Case A: `return appsOutageOrLoadingGate(...)` or
        // `return _shell(appsOutageOrLoadingGate(...))` — the call is
        // itself part of the returned expression, on the same line.
        final line = maskedLines[callLine];
        final returnMatch = returnKeyword.firstMatch(line);
        final callIdx = line.indexOf(callText);
        if (returnMatch != null && returnMatch.start < callIdx) return true;

        // Case B: assigned to a local, which must then be null-checked
        // and returned — not merely assigned and left unused. The
        // assignment's `<ident> =` can land on the line BEFORE the call
        // itself (`final appsGate =\n    appsOutageOrLoadingGate(...)`,
        // this codebase's own formatter wraps long calls exactly that
        // way) — so the search joins the previous line onto this one
        // rather than looking at [line] alone, which would otherwise miss
        // every wrapped call and report each one as unused.
        final joined =
            (callLine > 0 ? '${maskedLines[callLine - 1]} ' : '') + line;
        final assign =
            RegExp(r'\b([A-Za-z_]\w*)\s*=\s*' + RegExp.escape(callText))
                .firstMatch(joined);
        if (assign == null) return false;
        final ident = assign.group(1)!;

        int? nullCheckLine;
        final nullCheckPattern =
            RegExp('\\b${RegExp.escape(ident)}\\s*!=\\s*null\\b');
        for (var j = callLine; j <= regionEnd; j++) {
          if (nullCheckPattern.hasMatch(maskedLines[j])) {
            nullCheckLine = j;
            break;
          }
        }
        if (nullCheckLine == null) return false;

        for (var j = nullCheckLine;
            j <= regionEnd && j <= nullCheckLine + 5;
            j++) {
          if (returnKeyword.hasMatch(maskedLines[j])) return true;
        }
        return false;
      }

      final subjects = <String, List<int>>{}; // path -> 1-based line numbers
      final offenders = <String>[];
      final unparseable = <String>[];

      for (final entity in screensDir.listSync(recursive: true)) {
        if (entity is! File || !entity.path.endsWith('.dart')) continue;
        final source = entity.readAsStringSync();

        // Cheap pre-filter on the raw file (an import line is never inside
        // a string or comment in practice, and this only decides whether
        // to bother lexing the file at all).
        if (!source.contains('apps_provider.dart')) continue;

        final braces = structuralBraceCounts(source);
        if (braces == null) {
          unparseable.add('${entity.path}: could not lex this file\'s '
              'strings/comments reliably (an unterminated string, raw '
              'string, or comment) — refusing to trust any brace count '
              'computed over it');
          continue;
        }
        final maskedLines = braces.maskedLines;

        final regionResult =
            methodRegions(maskedLines, braces.opens, braces.closes);
        if (regionResult.unparseableReason != null) {
          unparseable.add('${entity.path}: ${regionResult.unparseableReason}');
          continue;
        }
        final regions = regionResult.regions;

        for (var i = 0; i < maskedLines.length; i++) {
          if (!gateCondition.hasMatch(maskedLines[i])) continue;
          final renderLine = onboardingRenderLine(maskedLines, i);
          if (renderLine == null) continue;

          subjects.putIfAbsent(entity.path, () => []).add(i + 1);

          final renderRegion = enclosingRegion(regions, renderLine);
          // No recognisable enclosing method for the render -> cannot prove
          // a gate runs before it. Fail closed rather than skip it.
          //
          // The gate call must be WITHIN THE SAME REGION as the render
          // (not merely somewhere earlier in the file — the line-number
          // hole fixed in the previous round), must textually precede the
          // render within that shared region, and its RESULT must be used
          // (returned, or checked and returned) — not merely present as
          // text, which a commented-out or assigned-and-ignored call
          // still is.
          final gateCoversRender = renderRegion != null &&
              [
                for (var k = renderRegion.start; k <= renderRegion.end; k++)
                  k
              ]
                  .where((k) =>
                      maskedLines[k].contains('appsOutageOrLoadingGate('))
                  .where((k) => k < renderLine)
                  .any((k) =>
                      gateResultIsUsed(maskedLines, k, renderRegion.end));

          if (!gateCoversRender) {
            offenders.add('${entity.path}:${i + 1}');
          }
        }
      }

      // An unparseable file fails the guard outright, independent of
      // whether any offender was found — going quiet on a file this scan
      // couldn't read reliably is exactly how a broken brace count would
      // hide a real defect.
      expect(unparseable, isEmpty,
          reason: 'the following screen file(s) could not be read '
              'reliably enough to trust a brace count over them; this '
              'guard refuses to silently pass (or silently fail) on a '
              'guess:\n${unparseable.join('\n')}');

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

/// Lexes [source] as Dart well enough to say, for every line, how many `{`
/// and `}` characters on it are genuine code punctuation — i.e. with the
/// contents of string literals and comments excluded, so a brace typed
/// into a log message or a doc comment can never be mistaken for a method
/// boundary.
///
/// Handles: `'…'`, `"…"`, `'''…'''`, `"""…"""`, raw strings (`r'…'`,
/// `r"…"`, including raw triple-quoted), backslash-escaped quotes inside
/// non-raw strings, `//` line comments, and `/* … */` block comments
/// (Dart nests these, so `/*` / `*/` pairs are counted, not just matched
/// once).
///
/// `${…}` string interpolation is deliberately treated as real code: the
/// brace right after `$` opens a genuine Dart expression (the string
/// cannot parse without it), so this re-enters the same state machine in
/// "code" mode for the interpolation's contents — which means a string,
/// comment, or further interpolation nested inside `${…}` is handled
/// exactly as if it were top-level code, recursively. Because every
/// interpolation's own `{`/`}` pair is guaranteed balanced by Dart's own
/// grammar, counting them can never merge two unrelated method regions —
/// it only ever nets to zero within whichever region it lives in.
///
/// Also returns [maskedLines]: the same file, line for line, with every
/// string-literal and comment character — including their delimiters —
/// replaced by a space, and every genuine code character (including an
/// interpolation's own `{`/`}`) left as itself. Every text-based check this
/// guard runs (the gate-call search, the onboarding-render search, the
/// empty/non-empty condition search, the method-signature search) runs
/// against [maskedLines] rather than the raw source, for the same reason
/// the brace count does: a gate call spelled out inside a `//` comment is
/// not a gate call, and raw-text search cannot tell the difference.
///
/// Returns null if the file ends with any string/comment/interpolation
/// still open (an unterminated string, typically) — the caller must treat
/// that as "this file could not be read reliably", not trust whatever
/// partial counts were produced.
({List<int> opens, List<int> closes, List<String> maskedLines})?
    structuralBraceCounts(String source) {
  final newlineCount = '\n'.allMatches(source).length;
  final opens = List<int>.filled(newlineCount + 1, 0);
  final closes = List<int>.filled(newlineCount + 1, 0);
  final maskBuffers =
      List<StringBuffer>.generate(newlineCount + 1, (_) => StringBuffer());

  bool isIdentChar(String c) => RegExp(r'[A-Za-z0-9_]').hasMatch(c);

  // Parallel stacks describing nested lexical context. Index 0 is always
  // the file's base 'code' frame and is never popped. Every OTHER 'code'
  // frame exists only because of a `${` interpolation, and is popped when
  // its own local brace depth (started at 1, for the `{` that opened it)
  // returns to 0.
  final kinds = <String>['code'];
  final depths = <int>[0];
  final commentNests = <int>[0];
  final raws = <bool>[false];

  void push(String kind, {int depth = 0, int commentNest = 0, bool raw = false}) {
    kinds.add(kind);
    depths.add(depth);
    commentNests.add(commentNest);
    raws.add(raw);
  }

  void pop() {
    kinds.removeLast();
    depths.removeLast();
    commentNests.removeLast();
    raws.removeLast();
  }

  var line = 0;
  final n = source.length;
  var i = 0;

  // Appends [count] spaces to the current line's masked buffer — used for
  // every character that is part of a string or comment (including their
  // delimiters), never for genuine code.
  void maskChars(int count) => maskBuffers[line].write(' ' * count);

  while (i < n) {
    final c = source[i];
    final kind = kinds.last;

    if (c == '\n') {
      // A line comment ends at the newline itself — popping has to happen
      // HERE, on the '\n' character, not by peeking ahead for it from the
      // comment body: an empty `//` comment (the very next character after
      // the slashes already being the newline) never reaches any
      // lookahead-based check, and would otherwise leave the lexer stuck
      // in "linecomment" mode for the rest of the file.
      if (kind == 'linecomment') pop();
      line++;
      i++;
      continue;
    }

    if (kind == 'code') {
      if (c == '/' && i + 1 < n && source[i + 1] == '/') {
        push('linecomment');
        maskChars(2);
        i += 2;
        continue;
      }
      if (c == '/' && i + 1 < n && source[i + 1] == '*') {
        push('blockcomment', commentNest: 1);
        maskChars(2);
        i += 2;
        continue;
      }
      final prevIsIdent = i > 0 && isIdentChar(source[i - 1]);
      final isRawPrefix = !prevIsIdent &&
          (c == 'r' || c == 'R') &&
          i + 1 < n &&
          (source[i + 1] == "'" || source[i + 1] == '"');
      if (isRawPrefix) {
        final q = source[i + 1];
        final triple =
            i + 3 < n && source[i + 2] == q && source[i + 3] == q;
        push('$q${triple ? '3' : ''}', raw: true);
        final consumed = triple ? 4 : 2;
        maskChars(consumed);
        i += consumed;
        continue;
      }
      if (c == "'" || c == '"') {
        final triple = i + 2 < n && source[i + 1] == c && source[i + 2] == c;
        push('$c${triple ? '3' : ''}');
        final consumed = triple ? 3 : 1;
        maskChars(consumed);
        i += consumed;
        continue;
      }
      if (c == '{') {
        opens[line]++;
        depths[depths.length - 1]++;
        maskBuffers[line].write('{');
        i++;
        continue;
      }
      if (c == '}') {
        closes[line]++;
        depths[depths.length - 1]--;
        maskBuffers[line].write('}');
        if (depths.length > 1 && depths.last <= 0) {
          // An interpolation's own opening brace is now balanced — its
          // expression is over, return to the string beneath it.
          pop();
        }
        i++;
        continue;
      }
      maskBuffers[line].write(c);
      i++;
      continue;
    }

    if (kind == 'linecomment') {
      // The '\n' case is popped by the check at the top of the loop. The
      // only other way a line comment ends is true end-of-file (a file
      // whose last line is a `//` comment with no trailing newline) —
      // without this, kinds would never return to just ['code'] and a
      // perfectly ordinary file would be reported as unparseable.
      if (i + 1 >= n) pop();
      maskChars(1);
      i++;
      continue;
    }

    if (kind == 'blockcomment') {
      if (c == '/' && i + 1 < n && source[i + 1] == '*') {
        commentNests[commentNests.length - 1]++;
        maskChars(2);
        i += 2;
        continue;
      }
      if (c == '*' && i + 1 < n && source[i + 1] == '/') {
        commentNests[commentNests.length - 1]--;
        maskChars(2);
        i += 2;
        if (commentNests.last <= 0) pop();
        continue;
      }
      maskChars(1);
      i++;
      continue;
    }

    // String modes: kind is "'" , '"' , "'3" , or '"3'.
    final raw = raws.last;
    final isTriple = kind.endsWith('3');
    final delim = kind[0];

    if (!raw && c == r'\') {
      final consumed = (i + 1 < n) ? 2 : 1;
      maskChars(consumed);
      i += consumed;
      continue;
    }

    if (!raw && c == r'$') {
      if (i + 1 < n && source[i + 1] == '{') {
        opens[line]++;
        push('code', depth: 1);
        maskBuffers[line].write(' {'); // '$' masked, '{' is genuine code
        i += 2;
        continue;
      }
      // Bare `$identifier` interpolation: no braces to track.
      maskChars(1);
      i++;
      continue;
    }

    final atDelim = isTriple
        ? (c == delim &&
            i + 2 < n &&
            source[i + 1] == delim &&
            source[i + 2] == delim)
        : c == delim;
    if (atDelim) {
      pop();
      final consumed = isTriple ? 3 : 1;
      maskChars(consumed);
      i += consumed;
      continue;
    }

    maskChars(1);
    i++;
  }

  if (kinds.length != 1 || kinds.single != 'code') {
    // Something never closed: an unterminated string/raw string/comment/
    // interpolation. Do not trust partial counts.
    return null;
  }

  return (
    opens: opens,
    closes: closes,
    maskedLines: maskBuffers.map((b) => b.toString()).toList(),
  );
}
