import '../models/earning_model.dart';

/// Shopify's published revenue-share schedule.
///
/// Real public facts, not mock data — 0% under \$1M lifetime, 15% to \$10M, 20%
/// above — so they belong in the app rather than behind a demo flag. They lived
/// in mock_data/ and were returned whenever the server sent no tiers, which made
/// a silent fallback look like an answer.
///
/// `isCurrentTier` is deliberately absent. It is a claim about the READER, and
/// it was hardcoded true on the 0% tier, so the Earnings screen showed every
/// developer a green "CURRENT" badge on Small Developer regardless of their
/// actual lifetime revenue (F143). Only the server knows which tier an account
/// is on.
final shopifyRevenueShareTiers = <RevenueShareTier>[
  const RevenueShareTier(
    name: 'Small Developer',
    description: 'First \$1M lifetime revenue — Shopify takes 0%',
    thresholdCents: 100000000,
    ratePct: 0,
  ),
  const RevenueShareTier(
    name: 'Reduced',
    description: '\$1M–\$10M lifetime revenue — 15% rev share',
    thresholdCents: 1000000000,
    ratePct: 15,
  ),
  const RevenueShareTier(
    name: 'Standard',
    description: '\$10M+ lifetime revenue — 20% rev share',
    thresholdCents: null,
    ratePct: 20,
  ),
  const RevenueShareTier(
    name: 'Large Developer',
    description: 'Custom negotiated rate for high-volume partners',
    thresholdCents: null,
    ratePct: 0,
  ),
];
