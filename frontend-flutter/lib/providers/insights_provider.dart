import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import '../mock_data/mock_insights.dart';
import '../models/insight_model.dart';
import '../services/insights_service.dart';

class ChatMessage {
  final String text;
  final bool isUser;
  final DateTime timestamp;

  ChatMessage({required this.text, required this.isUser, DateTime? timestamp})
      : timestamp = timestamp ?? DateTime.now();
}

class InsightsProvider extends ChangeNotifier {
  final InsightsService _insightsService;

  bool _demoMode = false;
  bool _isLoading = false;
  String? _error;
  String? _selectedAppId;
  CancelToken? _cancelToken;

  final List<ChatMessage> _messages = [];
  List<AiInsight> _liveInsights = [];

  InsightsProvider(this._insightsService);

  bool get demoMode => _demoMode;
  bool get isLoading => _isLoading;
  String? get error => _error;
  String? get selectedAppId => _selectedAppId;

  void setDemoMode(bool value) {
    _demoMode = value;
    notifyListeners();
  }

  void setSelectedApp(String? appId) {
    _selectedAppId = appId;
    notifyListeners();
    if (!_demoMode && appId != null) {
      loadInsights(appId);
    }
  }

  Future<void> loadInsights(String appId) async {
    if (_demoMode) return;
    _cancelToken?.cancel('Superseded');
    _cancelToken = CancelToken();
    _isLoading = true;
    _error = null;
    notifyListeners();
    try {
      _liveInsights = await _insightsService.fetchInsights(appId,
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

  List<AiInsight> get insights =>
      _demoMode ? mockInsights : _liveInsights;

  List<ChatMessage> get messages => _messages;

  /// Deliberately absent: sendMessage and _generateResponse.
  ///
  /// They returned hardcoded financial claims about the reader's own account,
  /// keyed on keywords in the question and delayed 800ms to look like thinking:
  /// "Your current MRR is trending upward at approximately $5,800", "You have 12
  /// subscriptions at risk: 8 with one missed cycle, 4 with two". There was NO
  /// demo gate — every user who typed "mrr" got that, whatever their real
  /// numbers were (F17).
  ///
  /// The real chat backend exists: POST /api/v1/chat streams tool calls and
  /// responses over SSE, with six registered modules behind an internal GraphQL
  /// schema. Nothing in this app has ever called it. Until something does, the
  /// input is disabled and says so, because a disabled box that explains itself
  /// is honest and a confident wrong number is not.
  bool get chatAvailable => false;

}
