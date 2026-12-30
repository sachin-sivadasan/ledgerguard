import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// F63 (part 2): every provider's CSV export must carry the SAME cancel token
/// used to supersede its report loads.
///
/// `downloadBytes` returning false on non-web with a named SnackBar message
/// was already correct and is not touched here. The real remaining defect
/// (audit 2026-12-30): `fetchCsvBytes` on every `*Service` already accepts a
/// `cancelToken` parameter, but no provider ever passed its `_cancelToken`
/// field to it. An export in flight when the user switches the selected app
/// (which cancels `_cancelToken` and reassigns it for the new app's load) was
/// never told to stop, so it resolves after the switch and is attributed to
/// whichever app is selected by then — the wrong app's CSV, silently.
///
/// Discovering rather than listing: this scans every provider file for a
/// `fetchCsvBytes(` call-site rather than naming the 21 known providers, so a
/// new report provider that forgets the token fails here with no edit to
/// this test required.
void main() {
  test('every provider fetchCsvBytes call-site passes cancelToken', () {
    final offenders = <String>[];
    var callSitesFound = 0;

    for (final f in Directory('lib/providers')
        .listSync(recursive: true)
        .whereType<File>()
        .where((f) => f.path.endsWith('.dart'))) {
      final contents = f.readAsStringSync();
      // Match `_service.fetchCsvBytes( ... );` across newlines up to the
      // closing `);` of the call (none of these call-sites nest parens in
      // their arguments, so this is unambiguous).
      final callPattern = RegExp(
        r'_service\.fetchCsvBytes\(([\s\S]*?)\);',
      );
      for (final m in callPattern.allMatches(contents)) {
        callSitesFound++;
        final args = m.group(1) ?? '';
        if (!args.contains('cancelToken')) {
          offenders.add('${f.path}: ${m.group(0)}');
        }
      }
    }

    expect(callSitesFound, greaterThan(15),
        reason: 'only $callSitesFound fetchCsvBytes call-sites found under '
            'lib/providers; the scan is not reaching the provider files and '
            'this guard would pass vacuously');

    expect(offenders, isEmpty,
        reason: 'A fetchCsvBytes call with no cancelToken cannot be '
            'cancelled when the selected app changes, so an export in '
            'flight during an app switch gets attributed to the wrong '
            'app.\n\nFound: $offenders');
  });
}
