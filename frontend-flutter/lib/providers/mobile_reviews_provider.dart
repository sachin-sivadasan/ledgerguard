import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../services/mobile_reviews_service.dart';

class MobileReviewsProvider extends ChangeNotifier {
  final MobileReviewsService _service;

  MobileReviewsProvider(this._service);

  bool _isLoading = false;
  bool _isSaving = false;
  String? _error;
  bool _isServiceUnavailable = false;
  String? _selectedAppId;
  CancelToken? _cancelToken;
  MobileReviewsData? _data;

  bool get isLoading => _isLoading;
  bool get isSaving => _isSaving;
  String? get error => _error;
  bool get isServiceUnavailable => _isServiceUnavailable;
  String? get selectedAppId => _selectedAppId;
  MobileReviewsData? get data => _data;


  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) load(appId);
  }

  Future<void> load(String appId) async {
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    _isServiceUnavailable = false;
    notifyListeners();
    final token = _cancelToken;
    try {
      _data = await _service.fetch(appId, cancelToken: token);
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) {
        if (token != _cancelToken) return;
      } else if (e.response?.statusCode == 503) {
        _isServiceUnavailable = true;
        _error = 'Service temporarily unavailable.';
      } else {
        _error = e.message ?? e.toString();
      }
    } catch (e) {
      _error = e.toString();
    }
    if (token == _cancelToken) {
      _isLoading = false;
      notifyListeners();
    }
  }

  Future<bool> saveLinks(String appStore, String googlePlay) async {
    final appId = _selectedAppId;
    if (appId == null) return false;
    _isSaving = true;
    _error = null;
    notifyListeners();
    var ok = false;
    try {
      await _service.saveLinks(appId, appStore: appStore, googlePlay: googlePlay);
      ok = true;
    } on DioException catch (e) {
      // Backend error envelope is {"error": {"message": ...}}.
      final data = e.response?.data;
      _error = data is Map && data['error'] is Map
          ? (data['error']['message']?.toString() ?? e.message)
          : e.message;
    } catch (e) {
      _error = e.toString();
    }
    _isSaving = false;
    notifyListeners();
    if (ok) await load(appId);
    return ok;
  }

}
