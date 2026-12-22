import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../core/recovery_playbooks.dart';
import '../models/analytics_model.dart';
import '../models/playbook_model.dart';
import '../models/store_model.dart';
import '../services/risk_service.dart';

class RiskProvider extends ChangeNotifier {
  final RiskService _riskService;

  bool _isLoading = false;
  String? _error;
  String? _selectedAppId;
  CancelToken? _cancelToken;

  RiskSummary? _liveSummary;

  RiskProvider(this._riskService);

  bool get isLoading => _isLoading;
  String? get error => _error;
  String? get selectedAppId => _selectedAppId;


  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (appId != null) {
      loadRiskSummary(appId);
    }
  }

  Future<void> loadRiskSummary(String appId) async {
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    notifyListeners();
    try {
      _liveSummary = await _riskService.fetchRiskSummary(appId,
          cancelToken: _cancelToken);
    } on DioException catch (e) {
      if (e.type == DioExceptionType.cancel) return;
      _error = e.message;
    } catch (e) {
      _error = e.toString();
    }
    _isLoading = false;
    notifyListeners();
  }


  RiskDistribution get distribution {
    return _liveSummary?.distribution ??
        const RiskDistribution(
            safe: 0, oneCycle: 0, twoCycle: 0, churned: 0);
  
  }

  List<Store> get atRiskStores {
    return _liveSummary?.atRiskStores ?? [];
  }

  List<RecoveryPlaybook> get playbooks => recoveryPlaybooks;
}
