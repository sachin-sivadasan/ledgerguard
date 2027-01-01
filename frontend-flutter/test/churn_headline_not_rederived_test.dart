import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// F16b review item 4: the backend already excludes MRRLostUnknown rows from
/// the headline `churnedMrrLostCents` sum (unknown rows have no believable
/// contribution, not a zero one). If the client ever re-derived that total
/// client-side from `report.stores` — a `.fold`/`.reduce` over
/// `mrrLostCents` — it would either double-count, disagree with the server
/// figure, or (now that `mrrLostCents` is nullable) throw on an unknown row.
/// The headline must read `report.churnedMrrLostCents` directly, which is
/// what both screens do today — this guard is here so a future edit cannot
/// quietly reintroduce a client-side re-sum.
/// Looks for a `.fold(`/`.reduce(` call with `mrrLostCents` nearby (not just
/// present anywhere in the file — a bare whole-file substring check on both
/// would also flag an unrelated `.fold` used elsewhere, e.g. computing a
/// chart axis max, in a file that separately mentions `mrrLostCents` for the
/// headline or the per-row cell).
bool _rederivesMrrLost(String src) {
  for (final m in RegExp(r'\.(fold|reduce)(<[^>]*>)?\(').allMatches(src)) {
    final start = (m.start - 30).clamp(0, src.length);
    final end = (m.end + 150).clamp(0, src.length);
    if (src.substring(start, end).contains('mrrLostCents')) return true;
  }
  return false;
}

void main() {
  test('the Churn screens do not re-derive the headline MRR-lost total', () {
    for (final path in [
      'lib/screens/reports/churn_screen.dart',
      'lib/screens/reports/churn_stores_screen.dart',
    ]) {
      final src = File(path).readAsStringSync();
      expect(_rederivesMrrLost(src), isFalse,
          reason: '$path appears to sum mrrLostCents client-side via a '
              '.fold/.reduce near the call; the headline total must come '
              'from report.churnedMrrLostCents instead');
    }
  });

  test('the guard itself actually detects a re-derivation', () {
    // Proves the regex+window approach works, not just that it stayed quiet.
    const rederived = '''
final total = report.stores.fold<int>(0, (sum, s) => sum + s.mrrLostCents);
''';
    expect(_rederivesMrrLost(rederived), isTrue);

    final filler = 'x' * 200; // pushes the unrelated mention well past the window
    final unrelated = '''
final maxY = spots.map((s) => s.y).fold<double>(0, (a, b) => a > b ? a : b);
// $filler
// mrrLostCents is used elsewhere in this file, just not near this fold.
''';
    expect(_rederivesMrrLost(unrelated), isFalse);
  });
}
