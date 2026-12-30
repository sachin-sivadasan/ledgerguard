import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/providers/sync_status_provider.dart';
import 'package:ledgerguard_flutter/services/sync_status_service.dart';

// F37: "finished" used to be a bare absence — the service queried
// status=processing, so the instant a job left that status it vanished from
// the response. A screen watching a sync could not tell success from
// failure, cancellation or partial failure; it only ever saw "no active job"
// in every one of those cases. This pins that the terminal outcome now
// reaches AppSyncState.outcome, distinct from a plain idle state.
class _FakeSyncStatusService extends SyncStatusService {
  _FakeSyncStatusService(this._jobsByApp)
      : super(ApiClient(baseUrl: 'http://localhost'));

  final Map<String, List<SyncJob>> _jobsByApp;

  @override
  Future<List<SyncJob>> getRecentSyncJobs(String appUuid) async {
    return _jobsByApp[appUuid] ?? const [];
  }
}

SyncJob _job({
  required String id,
  required String status,
  String jobType = 'full_sync',
  DateTime? createdAt,
  DateTime? completedAt,
}) =>
    SyncJob.fromJson({
      'id': id,
      'app_id': 'app1',
      'status': status,
      'job_type': jobType,
      'created_at': (createdAt ?? DateTime(2026, 1, 1)).toIso8601String(),
      if (completedAt != null) 'completed_at': completedAt.toIso8601String(),
    });

void main() {
  test('a failed job with nothing active surfaces outcome=failed, not idle', () async {
    final service = _FakeSyncStatusService({
      'app1': [_job(id: 'j1', status: 'failed')],
    });
    final provider = SyncStatusProvider(service);
    addTearDown(provider.stopWatching);

    provider.startWatching(['app1']);
    await Future.delayed(const Duration(milliseconds: 20));

    final state = provider.getState('app1');
    expect(state.isSyncing, isFalse);
    expect(state.outcome, 'failed');
  });

  test('a cancelled job surfaces outcome=cancelled', () async {
    final service = _FakeSyncStatusService({
      'app1': [_job(id: 'j1', status: 'cancelled')],
    });
    final provider = SyncStatusProvider(service);
    addTearDown(provider.stopWatching);

    provider.startWatching(['app1']);
    await Future.delayed(const Duration(milliseconds: 20));

    expect(provider.getState('app1').outcome, 'cancelled');
  });

  test('a completed job surfaces outcome=completed and sets lastSyncAt', () async {
    final completedAt = DateTime(2026, 6, 1, 12);
    final service = _FakeSyncStatusService({
      'app1': [_job(id: 'j1', status: 'completed', completedAt: completedAt)],
    });
    final provider = SyncStatusProvider(service);
    addTearDown(provider.stopWatching);

    provider.startWatching(['app1']);
    await Future.delayed(const Duration(milliseconds: 20));

    final state = provider.getState('app1');
    expect(state.outcome, 'completed');
    expect(state.lastSyncAt, completedAt);
  });

  test('an active job reports isSyncing and no outcome, even alongside an older finished one', () async {
    final service = _FakeSyncStatusService({
      'app1': [
        _job(id: 'old', status: 'failed', createdAt: DateTime(2026, 1, 1)),
        _job(id: 'new', status: 'processing', createdAt: DateTime(2026, 1, 2)),
      ],
    });
    final provider = SyncStatusProvider(service);
    addTearDown(provider.stopWatching);

    provider.startWatching(['app1']);
    await Future.delayed(const Duration(milliseconds: 20));

    final state = provider.getState('app1');
    expect(state.isSyncing, isTrue);
    expect(state.outcome, isNull);
  });

  test('no jobs at all for a watched app stays idle with no outcome', () async {
    final service = _FakeSyncStatusService({'app1': const []});
    final provider = SyncStatusProvider(service);
    addTearDown(provider.stopWatching);

    provider.startWatching(['app1']);
    await Future.delayed(const Duration(milliseconds: 20));

    final state = provider.getState('app1');
    expect(state.isSyncing, isFalse);
    expect(state.outcome, isNull);
  });
}
