import 'package:flutter_test/flutter_test.dart';
import 'package:intl/intl.dart';
import 'package:ledgerguard_flutter/core/utils/nullable_dates.dart';
import 'package:ledgerguard_flutter/models/organization_model.dart';

/// Record timestamps are nullable now. That forces three decisions the old
/// `?? DateTime.now()` default made silently, and made wrong:
///
///   * where an undated row sorts,
///   * whether it falls inside a date range,
///   * what it renders as.
///
/// Each is taken once in `nullable_dates.dart` so every list answers the same
/// way, and each is pinned here — a default that is wrong consistently is
/// still easier to reason about than one that varies per screen.
void main() {
  group('sort placement', () {
    final jan = DateTime(2026, 1, 1);
    final dec = DateTime(2026, 12, 1);

    test('undated rows sink to the bottom, newest-first', () {
      final rows = <DateTime?>[jan, null, dec]
        ..sort((a, b) => compareDatesUndatedLast(a, b));
      expect(rows, [dec, jan, null],
          reason: 'an undated row used to render as TODAY and therefore sort '
              'to the TOP as the most recent thing in the list');
    });

    test('undated rows sink to the bottom OLDEST-first too', () {
      final rows = <DateTime?>[dec, null, jan]
        ..sort((a, b) => compareDatesUndatedLast(a, b, descending: false));
      expect(rows, [jan, dec, null],
          reason: '"oldest first" must not mean "unknown is oldest". An '
              'absent date is not an extreme value, it is the absence of one — '
              'putting it at either end asserts something about it. Last is '
              'where a reader expects leftovers, in both directions.');
    });

    test('two undated rows are equal, so the sort stays stable', () {
      expect(compareDatesUndatedLast(null, null), 0);
    });
  });

  group('date-range membership', () {
    test('an undated record is excluded from a range', () {
      final cutoff = DateTime(2026, 6, 1);
      expect(isAfterOrFalse(null, cutoff), isFalse,
          reason: 'these ranges feed "events in the last 7 days" counts. '
              'Including an unknown claims it happened in the window — which '
              'is exactly what is unknown — and inflates a number someone '
              'reads as a measurement.');
      expect(isAfterOrFalse(DateTime(2026, 7, 1), cutoff), isTrue);
      expect(isAfterOrFalse(DateTime(2026, 5, 1), cutoff), isFalse);
    });
  });

  group('display', () {
    test('an undated value renders as a dash, not as today', () {
      final f = DateFormat('yyyy-MM-dd');
      expect(formatOrDash(null, f), '—');
      expect(formatOrDash(DateTime(2026, 3, 4), f), '2026-03-04');
    });
  });

  group('invitation expiry is a credential check', () {
    test('an invitation with no readable expiry counts as expired', () {
      final inv = OrgInvitation.fromJson({
        'id': 'i1',
        'email': 'someone@example.com',
        // no expires_at
      });

      expect(inv.isExpired, isTrue,
          reason: 'accepting an invitation adds someone to an organization. '
              'The field is always server-supplied, so null means a malformed '
              'payload — and the safe reading of "we cannot tell when this '
              'stops being valid" is that it already has. Failing the other '
              'way keeps an invitation alive exactly when we have lost track '
              'of its lifetime.');
    });

    test('a future expiry is still not expired', () {
      final inv = OrgInvitation.fromJson({
        'id': 'i1',
        'email': 'someone@example.com',
        'expires_at': DateTime.now().add(const Duration(days: 3)).toIso8601String(),
      });
      expect(inv.isExpired, isFalse,
          reason: 'failing closed on null must not also fail a valid invite');
    });
  });
}
