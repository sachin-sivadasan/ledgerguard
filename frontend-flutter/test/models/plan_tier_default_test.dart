import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/organization_model.dart';

void main() {
  // A user on no plan must not be told they are on a paid one (F110).
  group('Organization.planTier defaults', () {
    test('an absent plan_tier is FREE', () {
      final org = Organization.fromJson(const {'id': 'o1', 'name': 'Acme'});
      expect(org.planTier, 'FREE');
    });

    test('a null plan_tier is FREE', () {
      final org = Organization.fromJson(const {'id': 'o1', 'name': 'Acme', 'plan_tier': null});
      expect(org.planTier, 'FREE');
    });

    // `?? 'FREE'` catches null but not "". An empty string then falls through
    // every switch to its default — which for maxApps is 1, correct, but for
    // any copy that prints the tier is a blank claim.
    test('an empty plan_tier is FREE, not blank', () {
      final org = Organization.fromJson(const {'id': 'o1', 'name': 'Acme', 'plan_tier': ''});
      expect(org.planTier, 'FREE',
          reason: 'an empty string is absence, and it reaches user-facing copy');
    });

    test('a real tier is preserved', () {
      expect(Organization.fromJson(const {'id': 'o1', 'name': 'A', 'plan_tier': 'PRO'}).planTier, 'PRO');
      expect(Organization.fromJson(const {'id': 'o1', 'name': 'A', 'plan_tier': 'STARTER'}).planTier, 'STARTER');
    });

    // FREE and STARTER both allow one app, so the LIMIT was never wrong —
    // only the tier name printed beside it.
    test('FREE and STARTER both allow one app', () {
      expect(Organization.fromJson(const {'id': 'o1', 'name': 'A', 'plan_tier': 'FREE'}).maxApps, 1);
      expect(Organization.fromJson(const {'id': 'o1', 'name': 'A', 'plan_tier': 'STARTER'}).maxApps, 1);
      expect(Organization.fromJson(const {'id': 'o1', 'name': 'A', 'plan_tier': 'PRO'}).maxApps, 0);
    });
  });
}
