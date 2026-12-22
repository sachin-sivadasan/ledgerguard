import '../widgets/lg_risk_badge.dart';
import 'subscription_model.dart';

class RiskTimelineEntry {
  final String id;
  final RiskState fromRiskState;
  final RiskState toRiskState;
  final String fromStatus;
  final String toStatus;
  final String eventType;
  final String reason;
  final DateTime occurredAt;

  const RiskTimelineEntry({
    required this.id,
    required this.fromRiskState,
    required this.toRiskState,
    required this.fromStatus,
    required this.toStatus,
    required this.eventType,
    required this.reason,
    required this.occurredAt,
  });

  /// GET /api/v1/apps/{appId}/subscriptions/{id}/risk-timeline → `events[]`,
  /// shaped by service.RiskTimelineEntry on the backend. `reason` is
  /// `omitempty` there, so it can be absent.
  factory RiskTimelineEntry.fromJson(Map<String, dynamic> json) {
    return RiskTimelineEntry(
      id: json['id']?.toString() ?? '',
      fromRiskState:
          Subscription.parseRiskState(json['from_risk_state'] as String? ?? ''),
      toRiskState:
          Subscription.parseRiskState(json['to_risk_state'] as String? ?? ''),
      fromStatus: json['from_status'] as String? ?? '',
      toStatus: json['to_status'] as String? ?? '',
      eventType: json['event_type'] as String? ?? '',
      reason: json['reason'] as String? ?? '',
      occurredAt:
          DateTime.tryParse(json['occurred_at'] as String? ?? '') ??
              DateTime.fromMillisecondsSinceEpoch(0),
    );
  }

  String get eventTypeLabel => switch (eventType) {
        'sync' => 'Sync',
        'webhook' => 'Webhook',
        'billing_failure' => 'Billing Failure',
        'app_uninstalled' => 'App Uninstalled',
        'manual' => 'Manual',
        _ => eventType,
      };

  bool get isEscalation =>
      toRiskState.index > fromRiskState.index;

  bool get isRecovery =>
      toRiskState.index < fromRiskState.index;
}
