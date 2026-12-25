import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/format/money.dart';

void main() {
  group('formatMoneyCents', () {
    test('uses the currency the API reported', () {
      // A partner paid in EUR read their earnings with a '$' in front until
      // 2026-12-25. In a revenue product that misstates the money.
      expect(formatMoneyCents(129900, 'EUR'), contains('€'));
      expect(formatMoneyCents(129900, 'EUR'), isNot(contains(r'$')));
      expect(formatMoneyCents(129900, 'INR'), isNot(contains(r'$')));
    });

    test('renders NO symbol when the currency is unknown', () {
      // The API now says "" rather than defaulting to USD. Falling back to '$'
      // here would reintroduce, one layer up, the defect just removed from the
      // backend: a number with no unit is visibly incomplete, a number with the
      // wrong unit reads as a fact.
      final out = formatMoneyCents(129900, '');
      expect(out, isNot(contains(r'$')));
      expect(out, isNot(contains('€')));
      expect(out, contains('1,299'), reason: 'the amount must still be grouped');
    });

    test('uses simpleCurrency, so a symbol is a glyph not an ISO code', () {
      // NumberFormat.currency(name: 'EUR') renders "EUR29.00";
      // simpleCurrency renders "€29.00". Twenty report screens already chose
      // correctly and unifying them the other way would be a regression.
      expect(formatMoneyCents(2900, 'EUR'), isNot(contains('EUR')));
    });

    test('whole-amount variant drops the decimals but keeps the symbol', () {
      final out = formatMoneyCentsWhole(129900, 'USD');
      expect(out, isNot(contains('.00')));
      expect(out, contains(r'$'));
    });

    test('formats zero and negatives', () {
      expect(formatMoneyCents(0, 'USD'), contains('0'));
      expect(formatMoneyCents(-5000, 'USD'), contains('-'));
    });
  });

  group('formatRateDateLabel', () {
    test('renders the basis date when a conversion happened', () {
      final out = formatRateDateLabel('2026-12-24');
      expect(out, contains('24 Dec 2026'));
      expect(out, startsWith('Converted at the rate of'));
    });

    test('renders nothing for a native (unconverted) response', () {
      // "" means no conversion happened — showing a "Converted at..." line
      // with no date behind it would claim a conversion that didn't occur.
      expect(formatRateDateLabel(''), isEmpty);
    });
  });
}
