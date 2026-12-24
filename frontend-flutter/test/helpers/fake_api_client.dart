import 'package:dio/dio.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';

/// Records every GET call (path + queryParameters) and answers with a canned
/// status/body, so a test can assert on the request actually sent — e.g.
/// that `display_currency` was NOT included at all — without a mocking
/// package or a real Firebase-backed [ApiClient] (its `_AuthInterceptor`
/// touches `FirebaseAuth.instance`, which isn't initialized in `flutter
/// test`). Mirrors the `FakeApiClient` pattern in
/// push_notification_service_test.dart.
class FakeApiClient implements ApiClient {
  FakeApiClient({this.statusCode = 200, this.jsonBody = const {}});

  /// The status code every GET receives.
  int statusCode;

  /// The JSON body every GET receives.
  Map<String, dynamic> jsonBody;

  /// Every GET this client has seen, as (path, queryParameters).
  final List<(String, Map<String, dynamic>?)> getCalls = [];

  (String, Map<String, dynamic>?)? get lastGet =>
      getCalls.isEmpty ? null : getCalls.last;

  @override
  Future<Response<T>> get<T>(
    String path, {
    Map<String, dynamic>? queryParameters,
    Options? options,
    CancelToken? cancelToken,
  }) async {
    getCalls.add((path, queryParameters));
    final requestOptions = RequestOptions(path: path);
    if (statusCode >= 200 && statusCode < 300) {
      return Response<T>(
        requestOptions: requestOptions,
        statusCode: statusCode,
        data: jsonBody as T,
      );
    }
    throw DioException(
      requestOptions: requestOptions,
      response: Response<T>(
        requestOptions: requestOptions,
        statusCode: statusCode,
        data: jsonBody as T,
      ),
      type: DioExceptionType.badResponse,
    );
  }

  @override
  dynamic noSuchMethod(Invocation invocation) =>
      throw UnimplementedError('${invocation.memberName} not used in tests');
}
