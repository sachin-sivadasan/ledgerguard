import 'package:intl/intl.dart';

/// Labels the app card's sync timestamp.
///
/// [syncAt] is the server's `last_sync_at`: the completion time of the most
/// recent sync job that actually COMPLETED (backend `appSyncStatus`,
/// `handler/app.go:341`). It is deliberately the last SUCCESS, not the last
/// attempt — the number exists to answer "how old is the data I am looking
/// at", and a failed attempt updates nothing, so dating the screen by it
/// would make stale data look fresh.
///
/// That choice puts two different facts side by side: the badge shows the
/// LATEST job's outcome, which may be a failure that happened after [syncAt].
/// A bare "Synced 2 hr ago" next to a "Sync failed" badge reads as though the
/// failure was two hours ago. So when [succeeded] is false — the latest job
/// failed, was cancelled, or only partly succeeded — the label describes the
/// DATA's age ("Data from 2 hr ago") rather than claiming a sync occurred
/// then. The badge says what happened; this says how old the numbers are.
///
/// [now] is injected so the wording is testable without a clock.
String syncTimeLabel(DateTime syncAt, DateTime now, {required bool succeeded}) {
  final prefix = succeeded ? 'Synced' : 'Data from';
  var diff = now.difference(syncAt);
  // Clock skew between the server's completion time and the device can put
  // syncAt in the future; report that as "just now" rather than a negative age.
  if (diff.isNegative) diff = Duration.zero;

  if (diff.inMinutes < 1) return '$prefix just now';
  if (diff.inMinutes < 60) return '$prefix ${diff.inMinutes} min ago';
  if (diff.inHours < 24) return '$prefix ${diff.inHours} hr ago';
  return '$prefix ${DateFormat('MMM d').format(syncAt)}';
}

/// Whether the LATEST sync attempt succeeded.
///
/// [outcome] is the most recent job's terminal status from
/// `SyncStatusProvider` (F37) — 'completed', 'failed', 'cancelled',
/// 'partial_failure', or null when the poller has not seen a job yet.
/// [syncStatus] is the server's `sync_status` for the app (F49).
///
/// A real failure, cancellation or partial failure takes priority over
/// [syncStatus], because [syncStatus] reports the last sync that COMPLETED
/// and would otherwise keep claiming success after a newer attempt failed.
/// This is the same precedence the app card's badge uses, so the badge and
/// the timestamp beneath it cannot disagree about what happened.
bool latestSyncSucceeded(String? outcome, String syncStatus) {
  switch (outcome) {
    case 'failed':
    case 'cancelled':
    case 'partial_failure':
      return false;
    default:
      return syncStatus == 'synced';
  }
}
