import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// `?? DateTime.now()` as a PARSE fallback is a fabrication (F143's class).
///
/// A date is a business fact on these screens. Defaulting an absent one to
/// today did three wrong things at once, and each had to be decided separately
/// to undo: the record rendered as having happened today, it sorted as the
/// most recent thing in its list, and it counted inside "last 7 days" ranges.
///
/// Eighteen of these were removed on 2026-12-24. This guard exists because the
/// nineteenth is legitimate, so a blanket ban would be wrong and a reviewer
/// seeing one instance in the tree has no way to tell which kind it is.
///
/// Discovering rather than listing: a new one in a new file fails here with no
/// edit required. That is the lesson of the F73 guards, which were written per
/// known finder and so could not catch the finder nobody named.
void main() {
  test('no new DateTime.now() parse fallbacks in lib/', () {
    // Creating a value NOW is not a fallback for a value that is absent.
    // ChatMessage stamps a message at the moment it is constructed.
    const allowed = {
      'lib/providers/insights_provider.dart': 1,
    };

    final offenders = <String>[];
    var scanned = 0;

    for (final f in Directory('lib')
        .listSync(recursive: true)
        .whereType<File>()
        .where((f) => f.path.endsWith('.dart'))) {
      scanned++;
      final hits = '?? DateTime.now()'.allMatches(f.readAsStringSync()).length;
      if (hits == 0) continue;

      final permitted = allowed[f.path.replaceAll(r'\', '/')] ?? 0;
      if (hits > permitted) {
        offenders.add('${f.path}: $hits (allowed $permitted)');
      }
    }

    expect(scanned, greaterThan(50),
        reason: 'only $scanned files scanned; the walk is not reaching lib/ '
            'and this guard would pass vacuously');

    expect(offenders, isEmpty,
        reason: 'A `?? DateTime.now()` parsing an absent date renders it as '
            'today, sorts it as the newest row, and counts it inside recent '
            'date ranges.\n\n'
            'Use nullable_dates.dart: compareDatesUndatedLast for sorts, '
            'isAfterOrFalse for ranges, formatOrDash for display.\n\n'
            'If the value is genuinely being created NOW rather than parsed, '
            'add the file to `allowed` above with a one-line reason.\n\n'
            'Found: $offenders');
  });
}
