import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/models/paginated_result.dart';
import 'package:ledgerguard_flutter/models/payment_history_model.dart';
import 'package:ledgerguard_flutter/models/risk_timeline_model.dart';
import 'package:ledgerguard_flutter/models/subscription_model.dart';
import 'package:ledgerguard_flutter/models/transaction_model.dart';
import 'package:ledgerguard_flutter/providers/subscription_provider.dart';
import 'package:ledgerguard_flutter/services/subscription_service.dart';

class _FakeSubscriptionService extends SubscriptionService {
  _FakeSubscriptionService({
    this.history = const [],
    this.timeline = const [],
    this.failure,
  }) : super(ApiClient(baseUrl: 'http://localhost:1'));

  final List<PaymentHistoryEntry> history;
  final List<RiskTimelineEntry> timeline;
  final Object? failure;

  int historyCalls = 0;
  String? lastAppId;

  @override
  Future<List<PaymentHistoryEntry>> fetchPaymentHistory(
    String appId,
    String subscriptionId, {
    int limit = 50,
    CancelToken? cancelToken,
  }) async {
    historyCalls++;
    lastAppId = appId;
    if (failure != null) throw failure!;
    return history;
  }

  @override
  Future<List<RiskTimelineEntry>> fetchRiskTimeline(
    String appId,
    String subscriptionId, {
    CancelToken? cancelToken,
  }) async {
    if (failure != null) throw failure!;
    return timeline;
  }

  // Keep setSelectedApp's list refresh off the network.
  @override
  Future<PaginatedResult<Subscription>> fetchSubscriptions(
    String appId, {
    int page = 1,
    int pageSize = 25,
    String? search,
    String? riskState,
    String? status,
    String? plan,
    CancelToken? cancelToken,
  }) async =>
      const PaginatedResult(
          items: [], total: 0, page: 1, pageSize: 25, totalPages: 1);

  @override
  Future<SubscriptionSummary?> fetchSummary(String appId,
          {CancelToken? cancelToken}) async =>
      null;
}

const _subId = 'sub-1';

void main() {
  group('SubscriptionProvider detail state', () {
    // The whole point of the three flags: an empty list is only a statement
    // about the data once a load has actually succeeded. Before that it means
    // "not asked yet", and after a failure it means nothing at all. The detail
    // screen renders "No payment history" off these.
    test('unloaded is distinguishable from loaded-and-empty', () async {
      final service = _FakeSubscriptionService();
      final provider = SubscriptionProvider(service);
      provider.setSelectedApp('app-1');

      expect(provider.isDetailLoaded(_subId), isFalse,
          reason: 'nothing has been fetched yet');
      expect(provider.getPaymentHistory(_subId), isEmpty);

      await provider.loadSubscriptionDetail(_subId);

      expect(provider.isDetailLoaded(_subId), isTrue);
      expect(provider.getPaymentHistory(_subId), isEmpty);
      expect(provider.detailError(_subId), isNull);
    });

    test('a failed load records an error and stays unloaded', () async {
      final service = _FakeSubscriptionService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/history'),
          message: 'Connection refused',
        ),
      );
      final provider = SubscriptionProvider(service);
      provider.setSelectedApp('app-1');

      await provider.loadSubscriptionDetail(_subId);

      expect(provider.detailError(_subId), 'Connection refused');
      // Critically NOT loaded — otherwise the screen says "No payment history"
      // about a request that never answered.
      expect(provider.isDetailLoaded(_subId), isFalse);
      expect(provider.isDetailLoading(_subId), isFalse);
    });

    test('a successful load exposes both lists', () async {
      final service = _FakeSubscriptionService(
        history: [
          PaymentHistoryEntry(
            id: 'p1',
            transactionDate: DateTime.utc(2026, 11, 3),
            chargeType: ChargeType.recurring,
            grossAmountCents: 4900,
            netAmountCents: 3920,
            earningsStatus: EarningsStatus.paidOut,
          ),
        ],
        timeline: [
          RiskTimelineEntry.fromJson(const {
            'from_risk_state': 'SAFE',
            'to_risk_state': 'CHURNED',
            'event_type': 'app_uninstalled',
          }),
        ],
      );
      final provider = SubscriptionProvider(service);
      provider.setSelectedApp('app-1');

      await provider.loadSubscriptionDetail(_subId);

      expect(provider.getPaymentHistory(_subId).single.grossAmountCents, 4900);
      expect(provider.getRiskTimeline(_subId).single.isEscalation, isTrue);
      expect(service.lastAppId, 'app-1',
          reason: 'the endpoint is app-scoped and tenant-checked server-side');
    });

    // The detail screen triggers the load from a post-frame callback on every
    // mount; without the guards this would refetch on each rebuild.
    test('repeat calls are dropped unless forced', () async {
      final service = _FakeSubscriptionService();
      final provider = SubscriptionProvider(service);
      provider.setSelectedApp('app-1');

      await provider.loadSubscriptionDetail(_subId);
      await provider.loadSubscriptionDetail(_subId);
      expect(service.historyCalls, 1);

      await provider.loadSubscriptionDetail(_subId, force: true);
      expect(service.historyCalls, 2);
    });

    test('with no app selected nothing is fetched', () async {
      final service = _FakeSubscriptionService();
      final provider = SubscriptionProvider(service);

      await provider.loadSubscriptionDetail(_subId);

      expect(service.historyCalls, 0);
      expect(provider.isDetailLoaded(_subId), isFalse);
    });

    // Detail is app-scoped; a stale cache would attribute one app's payment
    // history to another app after a switch.
    test('switching apps clears cached detail', () async {
      final service = _FakeSubscriptionService();
      final provider = SubscriptionProvider(service);
      provider.setSelectedApp('app-1');
      await provider.loadSubscriptionDetail(_subId);
      expect(provider.isDetailLoaded(_subId), isTrue);

      provider.setSelectedApp('app-2');

      expect(provider.isDetailLoaded(_subId), isFalse);
    });
  });
}
