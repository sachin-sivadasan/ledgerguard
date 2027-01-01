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

  /// Already redact.Error-redacted server-side (entity.WebhookDelivery's
  /// only writer, recordWebhookDelivery in webhook.go) — never the raw
  /// error. Null on a success, and null is not the same as an empty string:
  /// this must never render as "no error" when it is merely absent.
  final String? errorMessage;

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
    this.errorMessage,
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
    final errorMessage = json['errorMessage'] as String?;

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
      errorMessage: (errorMessage == null || errorMessage.isEmpty) ? null : errorMessage,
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

  /// config.WebhookConfig.Enabled() on the host that served this report — a
  /// fact, never inferred from [totalInRange] being zero. Tri-state on
  /// purpose: `true`/`false` are the server's own answer; `null` means the
  /// key was missing from the payload entirely (an older server build) and
  /// must be treated as genuinely UNKNOWN, never silently as "off".
  final bool? receivingEnabled;

  const WebhookDeliveriesReport({
    required this.totalInRange,
    required this.failedInRange,
    required this.successRate,
    required this.deliveries,
    required this.deliveriesTotal,
    this.receivingEnabled,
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
      // containsKey, not `json['receivingEnabled'] as bool?` followed by a
      // fallback — a payload that omits the key entirely (an older server)
      // must decode to null (unknown), not to false (off). `as bool?`
      // alone already does this correctly for a present-but-wrong-typed
      // value too, but containsKey makes "key absent" explicit rather than
      // relying on JSON null and a missing key decoding the same way.
      receivingEnabled: json.containsKey('receivingEnabled')
          ? json['receivingEnabled'] as bool?
          : null,
    );
  }

  /// A placeholder/initial report with no server-confirmed facts —
  /// [receivingEnabled] is deliberately null (unknown), matching a real
  /// decode of a payload that omitted the key.
  static WebhookDeliveriesReport empty() => const WebhookDeliveriesReport(
        totalInRange: 0,
        failedInRange: 0,
        successRate: 0,
        deliveries: [],
        deliveriesTotal: 0,
        receivingEnabled: null,
      );
}
