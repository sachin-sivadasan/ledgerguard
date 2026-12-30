class ShopifyApp {
  /// Internal UUID — used as the primary identifier for all API calls.
  final String id;

  /// Numeric Shopify ID (e.g. "5001") — used only for display purposes.
  final String shopifyId;

  final String name;
  final String iconUrl;
  final int installCount;
  final double avgRating;
  final double revenueShareTier;
  final DateTime? lastSyncAt;
  final String syncStatus;

  /// True for the seeded sample app (ADR-055). Its subscriptions, transactions
  /// and snapshots are real rows derived by the production ledger rebuild from a
  /// fixture, so every screen renders it normally — this flag exists so the UI
  /// can LABEL it, and so a developer never mistakes sample revenue for theirs.
  ///
  /// It is the server's answer, not a client guess: the name prefix is cosmetic
  /// and a developer can rename the app.
  final bool isDemo;

  const ShopifyApp({
    required this.id,
    required this.shopifyId,
    required this.name,
    required this.iconUrl,
    required this.installCount,
    required this.avgRating,
    this.revenueShareTier = 0.80,
    this.lastSyncAt,
    this.syncStatus = 'never',
    this.isDemo = false,
  });

  factory ShopifyApp.fromJson(Map<String, dynamic> json) {
    return ShopifyApp(
      id: json['uuid'] as String? ?? json['id'].toString(),
      shopifyId: json['id'].toString(),
      name: json['name'] as String? ?? '',
      iconUrl: json['icon_url'] as String? ?? '',
      installCount: json['install_count'] as int? ?? 0,
      avgRating: (json['avg_rating'] as num?)?.toDouble() ?? 0.0,
      revenueShareTier: _parseRevenueShareTier(json['revenue_share_tier']),
      lastSyncAt: json['last_sync_at'] != null
          ? DateTime.tryParse(json['last_sync_at'].toString())
          : null,
      // ListApps now populates both keys from the latest full_sync job
      // (F49). 'never' — not 'synced' — is the honest default for the rare
      // case the key is absent (an older server, or the repo unwired): an
      // unknown sync state must not render as the green "all good" badge.
      syncStatus: json['sync_status'] as String? ?? 'never',
      // Absent means not a demo app. Defaulting to false is the safe direction:
      // an unlabelled real app is correct, an unlabelled DEMO app is the bug.
      isDemo: json['is_demo'] as bool? ?? false,
    );
  }

  static double _parseRevenueShareTier(dynamic value) {
    if (value == null) return 0.80;
    if (value is num) return value.toDouble();
    // Backend sends string like "STANDARD", "REDUCED_85", etc.
    final s = value.toString().toUpperCase();
    if (s.contains('85')) return 0.85;
    if (s.contains('80') || s == 'STANDARD') return 0.80;
    return 0.80;
  }
}
