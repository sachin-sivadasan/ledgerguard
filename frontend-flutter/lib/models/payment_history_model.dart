import 'transaction_model.dart';

enum EarningsStatus { pending, available, paidOut }

class PaymentHistoryEntry {
  final String id;
  final DateTime transactionDate;
  final ChargeType chargeType;
  final int grossAmountCents;
  final int netAmountCents;
  final EarningsStatus earningsStatus;

  /// ISO code as the server sent it. Carried so a non-USD amount is not
  /// silently rendered with a dollar sign.
  final String currency;

  const PaymentHistoryEntry({
    required this.id,
    required this.transactionDate,
    required this.chargeType,
    required this.grossAmountCents,
    required this.netAmountCents,
    required this.earningsStatus,
    this.currency = 'USD',
  });

  /// GET /api/v1/apps/{appId}/subscriptions/{id}/history → `payments[]`,
  /// shaped by service.PaymentHistoryEntry on the backend.
  factory PaymentHistoryEntry.fromJson(Map<String, dynamic> json) {
    return PaymentHistoryEntry(
      id: json['id']?.toString() ?? '',
      transactionDate: DateTime.tryParse(
              json['transaction_date'] as String? ?? '') ??
          DateTime.fromMillisecondsSinceEpoch(0),
      chargeType: _parseChargeTypeApi(json['charge_type'] as String? ?? ''),
      grossAmountCents: (json['gross_amount_cents'] as num?)?.toInt() ?? 0,
      netAmountCents: (json['net_amount_cents'] as num?)?.toInt() ?? 0,
      earningsStatus:
          _parseEarningsStatus(json['earnings_status'] as String? ?? ''),
      currency: json['currency'] as String? ?? 'USD',
    );
  }

  static ChargeType _parseChargeTypeApi(String s) => switch (s.toUpperCase()) {
        'RECURRING' => ChargeType.recurring,
        'USAGE' => ChargeType.usage,
        'ONE_TIME' => ChargeType.oneTime,
        'REFUND' => ChargeType.refund,
        _ => ChargeType.recurring,
      };

  static EarningsStatus _parseEarningsStatus(String s) =>
      switch (s.toUpperCase()) {
        'AVAILABLE' => EarningsStatus.available,
        'PAID_OUT' => EarningsStatus.paidOut,
        _ => EarningsStatus.pending,
      };

  String get grossFormatted => _money(grossAmountCents);
  String get netFormatted => _money(netAmountCents);

  String _money(int cents) {
    final amount = (cents / 100).toStringAsFixed(2);
    return currency == 'USD' ? '\$$amount' : '$amount $currency';
  }

  String get chargeTypeLabel => switch (chargeType) {
        ChargeType.recurring => 'RECURRING',
        ChargeType.usage => 'USAGE',
        ChargeType.oneTime => 'ONE_TIME',
        ChargeType.refund => 'REFUND',
      };

  String get earningsStatusLabel => switch (earningsStatus) {
        EarningsStatus.pending => 'Pending',
        EarningsStatus.available => 'Available',
        EarningsStatus.paidOut => 'Paid Out',
      };
}
