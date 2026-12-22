import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// Guards against the shape of F17 and F18 coming back.
///
/// Both were ungated fabrication — not demo mode. The AI chat answered every
/// question with hardcoded figures about the reader's own revenue, and the API
/// Keys page minted `lg_live_` strings locally that authenticated nothing. There
/// was no flag on either, so every user saw them.
///
/// A source scan rather than a behaviour test, deliberately: the defect is
/// "a literal that looks like data exists in the shipping app", and that is a
/// property of the text. It catches the next paste, which is how both of these
/// arrived.
void main() {
  test('no hardcoded financial figures or fake key prefixes in lib/', () {
    final offenders = <String>[];

    // Each pattern is a literal that was actually shipped, not a guess.
    final banned = <String, String>{
      r'$5,800': 'the chat\'s hardcoded MRR claim (F17)',
      r'$5,980': 'the chat\'s hardcoded forecast (F17)',
      '12 subscriptions at risk': 'the chat\'s hardcoded risk count (F17)',
      'trending upward at approximately': 'the chat\'s fabricated revenue phrasing (F17)',
    };

    for (final entity in Directory('lib').listSync(recursive: true)) {
      if (entity is! File || !entity.path.endsWith('.dart')) continue;
      final lines = entity.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        final line = lines[i];
        // Comments explaining what was removed must not trip the guard.
        final trimmed = line.trimLeft();
        if (trimmed.startsWith('//') || trimmed.startsWith('///') ||
            trimmed.startsWith('*')) {
          continue;
        }
        banned.forEach((needle, why) {
          if (line.contains(needle)) {
            offenders.add('${entity.path}:${i + 1} — $why');
          }
        });
      }
    }

    expect(offenders, isEmpty,
        reason: 'a figure presented as the user\'s own data is hardcoded here:\n'
            '${offenders.join('\n')}');
  });

  test('api keys are not minted client-side', () {
    final offenders = <String>[];

    for (final entity in Directory('lib').listSync(recursive: true)) {
      if (entity is! File || !entity.path.endsWith('.dart')) continue;

      final lines = entity.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        final trimmed = lines[i].trimLeft();
        if (trimmed.startsWith('//') || trimmed.startsWith('///')) continue;
        // The live-key prefix must only ever arrive from the server.
        if (lines[i].contains("'lg_live_") || lines[i].contains('"lg_live_')) {
          offenders.add('${entity.path}:${i + 1}');
        }
      }
    }

    expect(offenders, isEmpty,
        reason: 'an API key prefix is built in the client, so it authenticates '
            'nothing (F18):\n${offenders.join('\n')}');
  });

  test('there is no mock_data directory, and nothing imports one', () {
    expect(Directory('lib/mock_data').existsSync(), isFalse,
        reason: 'Stage B3 deleted it; demo data is a seeded app on the server '
            '(ADR-055), so the client has nothing to fake');

    final offenders = <String>[];
    for (final entity in Directory('lib').listSync(recursive: true)) {
      if (entity is! File || !entity.path.endsWith('.dart')) continue;
      for (final line in entity.readAsLinesSync()) {
        // Comments explaining where something USED to live are not imports.
        final trimmed = line.trimLeft();
        if (trimmed.startsWith('//') || trimmed.startsWith('///')) continue;
        if (line.contains("mock_data/")) offenders.add(entity.path);
      }
    }
    expect(offenders, isEmpty, reason: offenders.join('\n'));
  });

  test('no provider carries a client-side demo flag', () {
    // Demo mode is the presence of a seeded app on the server. A local bool is
    // a second, disagreeing source of truth — it is what made "am I in demo
    // mode" a client opinion, with the sample data living on one device.
    final offenders = <String>[];
    for (final entity in Directory('lib/providers').listSync(recursive: true)) {
      if (entity is! File || !entity.path.endsWith('.dart')) continue;
      final lines = entity.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        final trimmed = lines[i].trimLeft();
        if (trimmed.startsWith('//') || trimmed.startsWith('///')) continue;
        if (lines[i].contains('_demoMode') ||
            (lines[i].contains('setDemoMode') &&
                !lines[i].contains('setDemoModeOnServer'))) {
          offenders.add('${entity.path}:${i + 1}');
        }
      }
    }
    expect(offenders, isEmpty,
        reason: 'a client-side demo flag is back:\n${offenders.join('\n')}');
  });
}
