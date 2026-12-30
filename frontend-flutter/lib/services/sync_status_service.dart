import '../core/network/api_client.dart';

class SyncJob {
  final String id;
  final String appId;
  final String status;
  final String? jobType;
  final int completedItems;
  final int totalItems;
  final String? message;
  final DateTime createdAt;
  final DateTime? completedAt;

  const SyncJob({
    required this.id,
    required this.appId,
    required this.status,
    this.jobType,
    this.completedItems = 0,
    this.totalItems = 0,
    this.message,
    required this.createdAt,
    this.completedAt,
  });

  factory SyncJob.fromJson(Map<String, dynamic> json) {
    return SyncJob(
      id: json['id'].toString(),
      appId: json['app_id'].toString(),
      status: json['status'] as String? ?? 'unknown',
      jobType: json['job_type'] as String?,
      completedItems: (json['completed_items'] as num?)?.toInt() ?? 0,
      totalItems: (json['total_items'] as num?)?.toInt() ?? 0,
      message: json['message'] as String?,
      createdAt: DateTime.tryParse(json['created_at']?.toString() ?? '') ??
          DateTime.now(),
      completedAt: json['completed_at'] != null
          ? DateTime.tryParse(json['completed_at'].toString())
          : null,
    );
  }

  /// Fraction complete (0–1), derived from completed_items/total_items — the
  /// only progress signal the API actually sends per job. It used to fall
  /// back to a `progress_pct` field that no endpoint has ever emitted
  /// (`jobToJSON` never wrote it); that fallback could never fire and only
  /// made the 0/0 case (a parent job with no item counts of its own) look
  /// like a real, checked computation instead of what it is: no signal,
  /// report 0 (F36 — decided to stop the client pretending to read a field
  /// that never arrives, rather than inventing a backend writer for it).
  double get progress {
    if (totalItems > 0) {
      return (completedItems / totalItems).clamp(0.0, 1.0);
    }
    return 0.0;
  }

  bool get isFullSync => jobType == 'full_sync';

  bool get isActive =>
      status == 'pending' || status == 'processing' || status == 'queued';

  /// A finished-but-not-successful outcome worth surfacing distinctly from
  /// "completed" (F37) — failed / cancelled / partial_failure.
  bool get isUnsuccessfulOutcome =>
      status == 'failed' || status == 'cancelled' || status == 'partial_failure';

  bool get isTerminal => !isActive;
}

/// Which job drives the progress bar vs. which one Cancel targets.
class SyncProgressSelection {
  /// The job whose [SyncJob.progress] represents the sync — the furthest-along
  /// child with real item counts (the parent full_sync reports 0/0).
  final SyncJob lead;

  /// The job to cancel — the parent full_sync when present (cancel cascades to
  /// children), otherwise the lead.
  final SyncJob cancelTarget;

  const SyncProgressSelection(this.lead, this.cancelTarget);

  /// Resolves the lead + cancel target from the active jobs, or null if empty.
  static SyncProgressSelection? from(List<SyncJob> jobs) {
    if (jobs.isEmpty) return null;
    final withItems = jobs.where((j) => j.totalItems > 0).toList();
    final lead = withItems.isNotEmpty
        ? withItems.reduce((a, b) => a.progress >= b.progress ? a : b)
        : jobs.first;
    final cancelTarget =
        jobs.firstWhere((j) => j.isFullSync, orElse: () => lead);
    return SyncProgressSelection(lead, cancelTarget);
  }
}

class SyncStatusService {
  final ApiClient _client;

  SyncStatusService(this._client);

  /// Fetch the most recent sync jobs for a specific app (appUuid = internal
  /// UUID), regardless of status.
  ///
  /// This used to filter `status: 'processing'` server-side, which is exactly
  /// why a finished sync was invisible to the poller (F37): the instant a job
  /// left "processing" it stopped matching the query, so completed / failed /
  /// cancelled / partial_failure were all the same "nothing here" as far as
  /// this call was concerned. Fetching recent jobs unfiltered and letting
  /// [SyncJob.isActive] / [SyncJob.isTerminal] classify them client-side is
  /// what lets the caller tell a successful finish from a failed one.
  Future<List<SyncJob>> getRecentSyncJobs(String appUuid) async {
    final response = await _client.get(
      '/api/v1/sync/jobs',
      queryParameters: {
        'app_id': appUuid,
        'limit': '5',
      },
    );
    final data = response.data;
    if (data is Map && data['jobs'] is List) {
      return (data['jobs'] as List)
          .map((j) => SyncJob.fromJson(j as Map<String, dynamic>))
          .toList();
    }
    return [];
  }

  /// Trigger a full sync for an app (appUuid = internal UUID).
  Future<SyncJob> enqueueSync(String appUuid) async {
    final response = await _client.post(
      '/api/v1/sync/enqueue/$appUuid',
      queryParameters: {'type': 'full'},
    );
    final data = response.data;
    if (data is Map<String, dynamic>) {
      return SyncJob.fromJson(data);
    }
    throw Exception('Unexpected response from sync enqueue');
  }

  /// Cancel a running sync job.
  Future<void> cancelJob(String jobId) async {
    await _client.post('/api/v1/sync/jobs/$jobId/cancel');
  }
}
