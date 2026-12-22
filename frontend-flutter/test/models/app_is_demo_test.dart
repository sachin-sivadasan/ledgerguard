import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';

void main() {
  group('ShopifyApp.isDemo', () {
    test('comes from the server, not the name', () {
      final demo = ShopifyApp.fromJson({
        'uuid': 'u1',
        'id': '1',
        'name': '[DEMO] Sample App',
        'is_demo': true,
      });
      expect(demo.isDemo, isTrue);

      // A developer can rename the demo app, so the prefix cannot be the
      // signal — only the server's flag can.
      final renamed = ShopifyApp.fromJson({
        'uuid': 'u2',
        'id': '2',
        'name': 'My Totally Real App',
        'is_demo': true,
      });
      expect(renamed.isDemo, isTrue,
          reason: 'the flag decides, not the name prefix');
    });

    test('a real app is not a demo app, and an absent flag means real', () {
      final real = ShopifyApp.fromJson({
        'uuid': 'u3',
        'id': '3',
        'name': 'Real App',
        'is_demo': false,
      });
      expect(real.isDemo, isFalse);

      // Defaulting to false is the safe direction: an unlabelled real app is
      // correct, an unlabelled DEMO app is the bug this flag exists to prevent.
      final older = ShopifyApp.fromJson({
        'uuid': 'u4',
        'id': '4',
        'name': 'From an older server',
      });
      expect(older.isDemo, isFalse);
    });

    test('a name beginning [DEMO] does not by itself make it a demo app', () {
      // The inverse trap: someone naming their real app "[DEMO] staging" must
      // not get a banner saying their revenue is fake.
      final misleading = ShopifyApp.fromJson({
        'uuid': 'u5',
        'id': '5',
        'name': '[DEMO] staging copy',
        'is_demo': false,
      });
      expect(misleading.isDemo, isFalse);
    });
  });
}
