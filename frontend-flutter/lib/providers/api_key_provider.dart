import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../models/api_key_model.dart';
import '../services/api_key_service.dart';

/// Backs the API Keys page with the real server.
///
/// It used to hold an in-memory list seeded from mock_api_keys and mint an
/// `lg_live_` prefix locally. A developer could create a key, watch it appear,
/// copy a string, and have no way to learn that none of it existed — the key
/// authenticated nothing and the backend never heard about it. The CRUD it now
/// calls was built and tested the whole time; nothing called it (F18).
///
/// This is not demo mode and never was: there was no gate, so every user saw it.
class ApiKeyProvider extends ChangeNotifier {
  final ApiKeyService _service;

  ApiKeyProvider(this._service);

  List<ApiKey> _keys = const [];
  bool _isLoading = false;
  String? _error;

  /// The secret for the key just created. Available once, then cleared —
  /// the server cannot return it again, so the UI has to show it now or never.
  String? _newlyCreatedSecret;

  CancelToken? _cancelToken;

  List<ApiKey> get keys => List.unmodifiable(_keys);
  bool get isLoading => _isLoading;
  String? get error => _error;
  String? get newlyCreatedSecret => _newlyCreatedSecret;

  Future<void> load() async {
    _isLoading = true;
    _error = null;
    notifyListeners();

    _cancelToken?.cancel();
    _cancelToken = CancelToken();

    try {
      _keys = await _service.list(cancelToken: _cancelToken);
    } on DioException catch (e) {
      if (CancelToken.isCancel(e)) return;
      // Say what failed. The page previously could not fail, which is why
      // nobody noticed it was not talking to anything.
      _error = _messageFor(e, 'Could not load your API keys.');
    } catch (e) {
      _error = 'Could not load your API keys.';
    } finally {
      _isLoading = false;
      notifyListeners();
    }
  }

  /// Creates a key and holds its one-time secret in [newlyCreatedSecret].
  /// Returns true when the server created it.
  Future<bool> createKey(String name, {int? rateLimitPerMinute}) async {
    _error = null;
    _newlyCreatedSecret = null;
    notifyListeners();

    try {
      final created = await _service.create(
        name: name,
        rateLimitPerMinute: rateLimitPerMinute,
      );
      _newlyCreatedSecret = created.fullKey;
      _keys = [created.key, ..._keys];
      notifyListeners();
      return true;
    } on DioException catch (e) {
      _error = _messageFor(e, 'Could not create the API key.');
      notifyListeners();
      return false;
    } catch (e) {
      _error = 'Could not create the API key.';
      notifyListeners();
      return false;
    }
  }

  /// Clears the one-time secret once the user has dismissed it.
  void clearNewlyCreatedSecret() {
    if (_newlyCreatedSecret == null) return;
    _newlyCreatedSecret = null;
    notifyListeners();
  }

  /// Revokes a key. The server deletes it, so it leaves the list rather than
  /// changing status.
  Future<bool> revokeKey(String id) async {
    _error = null;
    final previous = _keys;
    // Optimistic, then reverted on failure — a key that silently stays alive
    // after the user revoked it is the dangerous direction to be wrong in.
    _keys = _keys.where((k) => k.id != id).toList(growable: false);
    notifyListeners();

    try {
      await _service.revoke(id);
      return true;
    } on DioException catch (e) {
      _keys = previous;
      _error = _messageFor(e, 'Could not revoke the API key. It is still active.');
      notifyListeners();
      return false;
    } catch (e) {
      _keys = previous;
      _error = 'Could not revoke the API key. It is still active.';
      notifyListeners();
      return false;
    }
  }

  /// 403 is a real answer here — only the account owner may manage keys — and
  /// it deserves its own sentence rather than a generic failure.
  String _messageFor(DioException e, String fallback) {
    if (e.response?.statusCode == 403) {
      return 'Only the account owner can manage API keys.';
    }
    return fallback;
  }

  @override
  void dispose() {
    _cancelToken?.cancel();
    super.dispose();
  }
}
