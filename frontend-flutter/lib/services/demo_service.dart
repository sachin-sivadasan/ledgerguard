import 'package:dio/dio.dart';

import '../core/network/api_client.dart';

/// Turns demo mode on and off server-side.
///
/// Demo mode is a seeded app, not a client flag (ADR-055). Enabling creates an
/// ordinary `apps` row flagged `is_demo`, holding real subscriptions,
/// transactions and snapshots derived by the production ledger rebuild from a
/// fixture; disabling deletes it. Every screen then reads it through the normal
/// API path, so the client needs no mock data and no per-provider branch.
///
/// Before this, the toggle was a client-side boolean that persisted nowhere — a
/// reload lost it — and it swapped 33 providers onto hardcoded fixtures.
class DemoService {
  final ApiClient _client;

  DemoService(this._client);

  /// POST /api/v1/demo — seeds the demo app, replacing any existing one.
  ///
  /// Deliberately idempotent and deliberately re-seeding: the fixture's dates
  /// are offsets from the moment of seeding, so an old demo app would show every
  /// store months past due and read as a dead account.
  Future<void> enable({CancelToken? cancelToken}) async {
    await _client.post<Map<String, dynamic>>(
      '/api/v1/demo',
      cancelToken: cancelToken,
    );
  }

  /// DELETE /api/v1/demo — removes the demo app and everything derived from it.
  ///
  /// Disabling when it is already off is not an error; the end state is the same.
  Future<void> disable({CancelToken? cancelToken}) async {
    await _client.delete<void>('/api/v1/demo', cancelToken: cancelToken);
  }
}
