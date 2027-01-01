enum WebhookSource { shopify, razorpay }

enum WebhookStatus { success, failed }

/// Parses the server's lowercase `source` string. Returns null — never a
/// default provider — for anything unrecognized, so an unknown value is
/// dropped rather than rendered as a fabricated "Shopify" badge.
WebhookSource? webhookSourceFromString(String? value) {
  switch (value) {
    case 'shopify':
      return WebhookSource.shopify;
    case 'razorpay':
      return WebhookSource.razorpay;
    default:
      return null;
  }
}

/// Parses the server's lowercase `status` string. Returns null — never a
/// default of success or failed — for anything unrecognized or missing, so a
/// row with no real status can never render as a fabricated "SUCCESS" badge
/// (the same class of defect as `feeGuardOk` defaulting to true).
WebhookStatus? webhookStatusFromString(String? value) {
  switch (value) {
    case 'success':
      return WebhookStatus.success;
    case 'failed':
      return WebhookStatus.failed;
    default:
      return null;
  }
}

/// One webhook delivery row, per `GET /api/v1/apps/{appID}/webhook-deliveries`
/// (webhook-deliveries part 2/3, `webhookDeliveryRow` in
/// `webhook_delivery_list_handler.go`).
///
/// Deliberately has no `errorMessage` field: `entity.WebhookDelivery` carries
/// one (redacted, never the raw error), but `webhookDeliveryRow` does not
/// serialize it — the server never sends it today. Adding a field backed by
/// nothing the server returns would mean inventing the one thing this model
/// is not allowed to invent, so a failed delivery here is identifiable
/// (`status == failed`, `httpStatus`, `payloadSummary`) but not explainable.
/// See part 3's status report for this flagged as a backend gap, not guessed
/// around here.
class WebhookEvent {
  final String id;
  final DateTime receivedAt;
  final WebhookSource source;
  final String topic;
  final String? storeDomain;
  final String? appId;
  final WebhookStatus status;
  final String payloadSummary;
  final int httpStatus;

  const WebhookEvent({
    required this.id,
    required this.receivedAt,
    required this.source,
    required this.topic,
    this.storeDomain,
    this.appId,
    required this.status,
    required this.payloadSummary,
    required this.httpStatus,
  });

  String get sourceLabel => switch (source) {
        WebhookSource.shopify => 'Shopify',
        WebhookSource.razorpay => 'Razorpay',
      };

  /// Returns null — and the row must be dropped by the caller, never
  /// rendered with an invented source/status/date — when any field this
  /// type cannot leave unset is missing or unparseable. `id`/`topic`/
  /// `payloadSummary` default to `''` on a malformed value: a row lives or
  /// dies on whether it has a real source, status, and timestamp, not on
  /// cosmetic text fields.
  static WebhookEvent? fromJson(Map<String, dynamic> json) {
    final receivedAt = _parseDateTime(json['receivedAt'] as String?);
    final source = webhookSourceFromString(json['source'] as String?);
    final status = webhookStatusFromString(json['status'] as String?);
    if (receivedAt == null || source == null || status == null) return null;

    final appId = json['appId'] as String?;
    final storeDomain = json['storeDomain'] as String?;

    return WebhookEvent(
      id: json['id'] as String? ?? '',
      receivedAt: receivedAt,
      source: source,
      topic: json['topic'] as String? ?? '',
      // The server writes "" (not null) for an unattributed delivery's appId
      // (entity.WebhookDelivery.AppID nil) — "" is not a real app id, so it
      // is normalized to null here rather than compared against later.
      storeDomain: (storeDomain == null || storeDomain.isEmpty) ? null : storeDomain,
      appId: (appId == null || appId.isEmpty) ? null : appId,
      status: status,
      payloadSummary: json['payloadSummary'] as String? ?? '',
      httpStatus: (json['httpStatus'] as num?)?.toInt() ?? 0,
    );
  }
}

DateTime? _parseDateTime(String? value) {
  if (value == null || value.isEmpty) return null;
  try {
    return DateTime.parse(value);
  } catch (_) {
    return null;
  }
}

/// Full `GET /api/v1/apps/{appID}/webhook-deliveries` payload.
///
/// [totalInRange]/[failedInRange]/[successRate] are computed by the server
/// over the FULL filtered set, independent of `?limit/?offset` — never
/// recomputed here from [deliveries], which would be wrong the moment
/// paging kicks in (see `buildWebhookDeliveriesReport` server-side doc).
class WebhookDeliveriesReport {
  final int totalInRange;
  final int failedInRange;

  /// 0..1, as the server sends it (never a client-side re-derivation).
  final double successRate;

  final List<WebhookEvent> deliveries;

  /// Full filtered count before `?limit/?offset` paging — same convention
  /// as `ChurnReport.storesTotal`.
  final int deliveriesTotal;

  const WebhookDeliveriesReport({
    required this.totalInRange,
    required this.failedInRange,
    required this.successRate,
    required this.deliveries,
    required this.deliveriesTotal,
  });

  factory WebhookDeliveriesReport.fromJson(Map<String, dynamic> json) {
    final rows = (json['deliveries'] as List<dynamic>?)
            ?.map((e) => WebhookEvent.fromJson(e as Map<String, dynamic>))
            .whereType<WebhookEvent>()
            .toList() ??
        const <WebhookEvent>[];
    return WebhookDeliveriesReport(
      totalInRange: (json['totalInRange'] as num?)?.toInt() ?? 0,
      failedInRange: (json['failedInRange'] as num?)?.toInt() ?? 0,
      successRate: (json['successRate'] as num?)?.toDouble() ?? 0,
      deliveries: rows,
      deliveriesTotal:
          (json['deliveriesTotal'] as num?)?.toInt() ?? rows.length,
    );
  }

  static WebhookDeliveriesReport empty() => const WebhookDeliveriesReport(
        totalInRange: 0,
        failedInRange: 0,
        successRate: 0,
        deliveries: [],
        deliveriesTotal: 0,
      );
}
