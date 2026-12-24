import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../core/revenue_share_tiers.dart';
import '../models/earning_model.dart';
import '../services/earnings_service.dart';
import '../core/utils/nullable_dates.dart';

class EarningsProvider extends ChangeNotifier {
  final EarningsService _earningsService;

  bool _isLoading = false;
  String? _error;
  String? _selectedAppId;
  CancelToken? _cancelToken;

  List<EarningPeriod> _liveEarnings = [];
  List<RevenueShareTier>? _liveTiers;
  FeeBreakdownResponse? _liveFeeBreakdown;
  FeeSummary? _liveFeeSummary;
  EarningsStatus? _liveEarningsStatus;

  EarningsProvider(this._earningsService);

  bool get isLoading => _isLoading;
  String? get error => _error;
  String? get selectedAppId => _selectedAppId;
  FeeSummary? get feeSummary => _liveFeeSummary;
  EarningsStatus? get earningsStatus =>
      _liveEarningsStatus;
  FeeBreakdownResponse? get feeBreakdownResponse =>
      _liveFeeBreakdown;


  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadEarnings(appId);
      loadTiers();
      loadFeeSummary(appId);
      loadEarningsStatus(appId);
    }
  }

  Future<void> loadEarnings(String appId) async {
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    notifyListeners();
    try {
      _liveEarnings = await _earningsService.fetchEarnings(appId,
          cancelToken: _cancelToken);
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) return;
      _error = e.message;
    } catch (e) {
      _error = e.toString();
    }
    _isLoading = false;
    notifyListeners();
  }

  Future<void> loadTiers() async {
    _liveTiers = await _earningsService.fetchTiers();
    notifyListeners();
  }

  Future<void> loadFeeSummary(String appId) async {
    _liveFeeSummary = await _earningsService.fetchFeeSummary(appId);
    notifyListeners();
  }

  Future<void> loadEarningsStatus(String appId) async {
    _liveEarningsStatus =
        await _earningsService.fetchEarningsStatus(appId);
    notifyListeners();
  }

  Future<void> loadFeeBreakdown(String appId, int amountCents) async {
    _liveFeeBreakdown =
        await _earningsService.fetchFeeBreakdown(appId, amountCents);
    notifyListeners();
  }

  List<EarningPeriod> get _allPeriods =>
      _liveEarnings;

  List<EarningPeriod> get periods =>
      List.of(_allPeriods)
        ..sort((a, b) => compareDatesUndatedLast(a.startDate, b.startDate));

  String get totalEarned {
    // Live: total earned = everything the developer has accrued across all
    // states (pending + available + paid out), sourced from the earnings-status
    // summary. The per-period list only carries net-per-date, so summing it by
    // status under-reports (paid-out is not yet populated → would read $0).
    if (_liveEarningsStatus != null) {
      final s = _liveEarningsStatus!;
      final cents = s.pendingCents + s.availableCents + s.paidOutCents;
      return '\$${(cents / 100).toStringAsFixed(2)}';
    }
    final cents = _allPeriods
        .where((p) => p.status == EarningStatus.paidOut)
        .fold<int>(0, (sum, p) => sum + p.netEarningsCents);
    return '\$${(cents / 100).toStringAsFixed(2)}';
  }

  String get pendingAmount {
    if (_liveEarningsStatus != null) {
      return _liveEarningsStatus!.pendingFormatted;
    }
    final cents = _allPeriods
        .where((p) => p.status == EarningStatus.pending)
        .fold<int>(0, (sum, p) => sum + p.netEarningsCents);
    return '\$${(cents / 100).toStringAsFixed(2)}';
  }

  String get availableAmount {
    if (_liveEarningsStatus != null) {
      return _liveEarningsStatus!.availableFormatted;
    }
    final cents = _allPeriods
        .where((p) => p.status == EarningStatus.available)
        .fold<int>(0, (sum, p) => sum + p.netEarningsCents);
    return '\$${(cents / 100).toStringAsFixed(2)}';
  }

  /// Null when the reader's tier is not known — see [currentTier]. A fee
  /// estimate needs a rate, and inventing one is the F143 bug in a second
  /// costume: the number would look computed rather than assumed.
  FeeBreakdown? calculateFees(int grossCents) {
    final tier = currentTier;
    if (tier == null) return null;
    final shopifyPct = tier.ratePct / 100;
    final shopifyFee = (grossCents * shopifyPct).round();

    // No payment-processing fee. A flat 2.9% was hardcoded here and rendered
    // as "Processing Fee" directly ABOVE the server's authoritative breakdown
    // — so an invented rate sat next to a real one, in the same list, looking
    // the same.
    //
    // We do not know the developer's processor or their rate, and Shopify does
    // not tell us: the Partner API reports Shopify's own cut, which is the
    // line above. Zero, with the row hidden, is what we actually know.
    return FeeBreakdown(
      grossCents: grossCents,
      shopifyFeePct: tier.ratePct,
      shopifyFeeCents: shopifyFee,
      processingFeePct: 0,
      processingFeeCents: 0,
      netCents: grossCents - shopifyFee,
    );
  }

  List<RevenueShareTier> get tiers {
    if (_liveTiers != null && _liveTiers!.isNotEmpty) {
      return _liveTiers!;
    }
    return shopifyRevenueShareTiers;
  }

  /// Test seam: inject the tier list the server would have supplied.
  /// Exists so the F143 guard can prove the honest path still works, rather
  /// than being satisfied by a currentTier that always answers null.
  @visibleForTesting
  void debugSetTiers(List<RevenueShareTier> tiers) => _liveTiers = tiers;

  /// The reader's own revenue-share tier, or **null when nobody has told us**.
  ///
  /// This used to be `firstWhere(isCurrentTier, orElse: () => tiers.first)`.
  /// [tiers] falls back to the static published schedule whenever the API
  /// returns empty — and `EarningsService.fetchTiers` returns empty on ANY
  /// DioException — so `tiers.first` meant a failed request rendered
  /// "Small Developer / 0%" in a card headed *Current Tier*, with a green
  /// success badge. That is F143: the hardcoded `isCurrentTier: true` was
  /// removed from the schedule, and the assertion simply moved one line up
  /// into the `orElse`.
  ///
  /// An `orElse` is a fabrication wearing the syntax of a default. The tier is
  /// the reader's own commercial position with Shopify — the one thing on this
  /// screen they cannot check by eye — so "we do not know" has to be
  /// representable. The server does report it (`current_tier` on the earnings
  /// payload); until something reads that, absence is the honest answer.
  RevenueShareTier? get currentTier {
    for (final t in tiers) {
      if (t.isCurrentTier) return t;
    }
    return null;
  }
}
