import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/revenue_share_tiers.dart';
import 'package:ledgerguard_flutter/models/earning_model.dart';
import 'package:ledgerguard_flutter/providers/earnings_provider.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/services/earnings_service.dart';

/// Neither method under test touches the network: both read only the tier
/// list already in memory. The service is here to satisfy the constructor.
EarningsProvider _provider() =>
    EarningsProvider(EarningsService(ApiClient(baseUrl: 'http://localhost')));

/// F143, twice.
///
/// The first fix removed a hardcoded `isCurrentTier: true` from the static
/// published schedule, so the tier LIST stopped claiming a tier. The screen
/// went on claiming one anyway, because the provider read
/// `firstWhere(isCurrentTier, orElse: () => tiers.first)` — and `tiers` falls
/// back to that same static schedule whenever the API returns empty, which
/// `EarningsService.fetchTiers` does on ANY DioException. So a failed request
/// still rendered "Small Developer / 0%" under the heading *Current Tier*,
/// with a green success badge. **The badge was fixed; the assertion moved one
/// line up into the `orElse`.**
///
/// A guard on the data was therefore not enough: the fabrication was in the
/// SELECTION, not in the rows. This one asserts the selection.
void main() {
  test('currentTier is null when no tier is marked current', () {
    final provider = _provider();

    // No live tiers loaded — exactly the state a failed /api/v1/tiers leaves,
    // since fetchTiers swallows the error and returns [].
    expect(provider.tiers, isNotEmpty,
        reason: 'the static schedule should still be available to DISPLAY; '
            'the bug was never that we show Shopify published rates');
    expect(provider.tiers.any((t) => t.isCurrentTier), isFalse,
        reason: 'the static schedule must not claim a tier for the reader');

    expect(provider.currentTier, isNull,
        reason: 'With nothing marked current, the reader\'s tier is UNKNOWN. '
            'Returning tiers.first here is F143: it asserts the reader is on '
            "Shopify's 0% small-developer rate on the strength of a failed "
            'network call. The tier is the one figure on this screen the '
            'reader cannot check by eye.');
  });

  test('a fee estimate is withheld rather than computed from a guessed tier',
      () {
    final provider = _provider();
    expect(provider.calculateFees(100000), isNull,
        reason: 'An estimate needs a rate. Falling back to a tier would make '
            'the figure look computed rather than assumed, which is the same '
            'defect wearing arithmetic.');
  });

  test('currentTier returns the tier the server marked, when there is one',
      () {
    // The honest path still has to work, or the guard above is satisfied by a
    // method that always returns null.
    final marked = shopifyRevenueShareTiers
        .map((t) => RevenueShareTier(
              name: t.name,
              ratePct: t.ratePct,
              description: t.description,
              isCurrentTier: t.name == shopifyRevenueShareTiers.last.name,
            ))
        .toList();

    final provider = _provider()..debugSetTiers(marked);

    expect(provider.currentTier, isNotNull);
    expect(provider.currentTier!.name, shopifyRevenueShareTiers.last.name);
    expect(provider.calculateFees(100000), isNotNull,
        reason: 'with a known tier the estimate must still be produced');
  });
}
