import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/utils/sync_time_label.dart';

/// `last_sync_at` is the completion time of the most recent sync that
/// actually COMPLETED (backend `appSyncStatus`, handler/app.go:341). It is
/// deliberately not the last attempt: it answers "how old is the data on this
/// screen", which is the only question the number is useful for.
///
/// That makes the wording load-bearing. The badge beside it shows the LATEST
/// job's outcome, which can be a failure that happened after the timestamp.
/// "Synced 2 hr ago" next to "Sync failed" reads as though the failed sync was
/// two hours ago; it actually means the data is two hours old and a newer
/// attempt failed. These tests pin the two wordings apart.
void main() {
  final at = DateTime(2027, 1, 1, 12, 0);

  group('clean success — the timestamp describes the sync itself', () {
    test('just now', () {
      expect(syncTimeLabel(at, at.add(const Duration(seconds: 20)),
          succeeded: true), 'Synced just now');
    });
    test('minutes', () {
      expect(syncTimeLabel(at, at.add(const Duration(minutes: 5)),
          succeeded: true), 'Synced 5 min ago');
    });
    test('hours', () {
      expect(syncTimeLabel(at, at.add(const Duration(hours: 3)),
          succeeded: true), 'Synced 3 hr ago');
    });
    test('beyond a day falls back to a date', () {
      expect(syncTimeLabel(at, at.add(const Duration(days: 4)),
          succeeded: true), 'Synced Jan 1');
    });
  });

  group('latest attempt did NOT succeed — the timestamp describes the DATA', () {
    test('never claims a sync happened at that time', () {
      final label = syncTimeLabel(at, at.add(const Duration(hours: 2)),
          succeeded: false);
      expect(label, 'Data from 2 hr ago');
      expect(label.contains('Synced'), isFalse,
          reason: 'a failed latest attempt must not be labelled as a sync');
    });

    test('"just now" becomes a data age, not a success claim', () {
      final label = syncTimeLabel(at, at.add(const Duration(seconds: 20)),
          succeeded: false);
      expect(label, 'Data from just now');
      expect(label.contains('Synced'), isFalse);
    });

    test('minutes', () {
      expect(syncTimeLabel(at, at.add(const Duration(minutes: 5)),
          succeeded: false), 'Data from 5 min ago');
    });

    test('beyond a day falls back to a date', () {
      expect(syncTimeLabel(at, at.add(const Duration(days: 4)),
          succeeded: false), 'Data from Jan 1');
    });
  });

  test('a clock skew that puts the sync in the future does not go negative', () {
    expect(syncTimeLabel(at, at.subtract(const Duration(minutes: 30)),
        succeeded: true), 'Synced just now');
  });

  _predicateTests();
}

/// The predicate that decides which of the two wordings above applies. It
/// mirrors the app card's badge precedence exactly (`_syncOutcomeBadge`), so
/// a badge saying "Sync failed" can never sit above a line saying "Synced".
void _predicateTests() {
  group('latestSyncSucceeded', () {
    test('a failed latest job overrides a stale successful sync_status', () {
      expect(latestSyncSucceeded('failed', 'synced'), isFalse);
    });
    test('cancelled overrides it too', () {
      expect(latestSyncSucceeded('cancelled', 'synced'), isFalse);
    });
    test('partial_failure is not a success', () {
      expect(latestSyncSucceeded('partial_failure', 'synced'), isFalse);
    });
    test('completed + synced is the only success', () {
      expect(latestSyncSucceeded('completed', 'synced'), isTrue);
    });
    test('no observed job yet falls back to the server sync_status', () {
      expect(latestSyncSucceeded(null, 'synced'), isTrue);
      expect(latestSyncSucceeded(null, 'never'), isFalse);
      expect(latestSyncSucceeded(null, 'processing'), isFalse);
    });
    test('an unrecognised outcome is not assumed healthy', () {
      expect(latestSyncSucceeded('something_new', 'never'), isFalse);
    });
  });
}
