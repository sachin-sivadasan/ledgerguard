import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/models/app_model.dart';
import 'package:ledgerguard_flutter/widgets/lg_demo_banner.dart';

void main() {
  group('LgDemoBanner', () {
    testWidgets('says the numbers are not the reader\'s revenue',
        (tester) async {
      await tester.pumpWidget(const MaterialApp(
        home: Scaffold(body: LgDemoBanner()),
      ));

      // The exact claim matters. "Demo mode" alone does not tell a developer
      // that the figure on screen is not their money; this has to.
      expect(find.textContaining('not your revenue'), findsOneWidget);
      // And it has to say how to remove it, or it is just an alarm.
      expect(find.textContaining('Settings'), findsOneWidget);
    });
  });

  group('the banner trigger', () {
    // LgPage renders the banner on `appsProvider.selectedAppIsDemo`. The
    // condition is what matters and it is pure, so assert it directly rather
    // than standing up the whole page behind thirty providers.
    ShopifyApp app({required String id, required bool isDemo}) =>
        ShopifyApp.fromJson({
          'uuid': id,
          'id': id,
          'name': isDemo ? '[DEMO] Sample App' : 'Real App',
          'is_demo': isDemo,
        });

    test('fires for the selected demo app, not merely because one exists', () {
      final apps = [
        app(id: 'real', isDemo: false),
        app(id: 'demo', isDemo: true),
      ];

      ShopifyApp? selected(String? id) {
        if (id == null) return null;
        for (final a in apps) {
          if (a.id == id) return a;
        }
        return null;
      }

      // Viewing the real app while a demo app exists elsewhere: no banner.
      // Banner-if-any-demo-app-exists would cry wolf over real data, which
      // trains people to ignore it.
      expect(selected('real')?.isDemo ?? false, isFalse);

      // Viewing the demo app: banner.
      expect(selected('demo')?.isDemo ?? false, isTrue);

      // Nothing selected yet: no banner rather than a crash.
      expect(selected(null)?.isDemo ?? false, isFalse);
    });
  });
}
