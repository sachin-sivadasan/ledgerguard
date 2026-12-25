import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/providers/mrr_report_provider.dart';
import 'package:ledgerguard_flutter/providers/settings_provider.dart';
import 'package:ledgerguard_flutter/services/mrr_report_service.dart';

class _FakeMrrReportService extends MrrReportService {
  _FakeMrrReportService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));

  MrrReport? result;
  Object? failure;
  final List<String> displayCurrenciesRequested = [];

  @override
  Future<MrrReport> fetchReport(String appId,
      {String? from,
      String? to,
      String displayCurrency = '',
      CancelToken? cancelToken}) async {
    displayCurrenciesRequested.add(displayCurrency);
    if (failure != null) throw failure!;
    return result ?? MrrReport.empty();
  }
}

void main() {
  group('MrrReportProvider — currency preference scoping', () {
    test('native preference: fetchReport receives displayCurrency=""', () async {
      final service = _FakeMrrReportService();
      final settings = SettingsProvider();
      final provider = MrrReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(service.displayCurrenciesRequested.single, isEmpty);
    });

    test('INR preference: fetchReport receives displayCurrency="INR" and the basis is parsed',
        () async {
      final service = _FakeMrrReportService(
        result: MrrReport(
          currency: 'INR',
          mrrCents: 415000,
          momChangePct: 0,
          newMrrCents: 0,
          churnedMrrCents: 0,
          trend: const [],
          plans: const [],
          rateDate: '2026-12-24',
          source: 'ecb',
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = MrrReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(service.displayCurrenciesRequested.single, 'INR');
      expect(provider.report!.rateDate, '2026-12-24');
    });

    test('changing the Settings currency reloads the report automatically', () async {
      final service = _FakeMrrReportService();
      final settings = SettingsProvider();
      final provider = MrrReportProvider(service, settings);
      provider.setSelectedApp('app1');
      await Future<void>.delayed(Duration.zero);

      final before = service.displayCurrenciesRequested.length;
      settings.setCurrency('USD');
      await Future<void>.delayed(Duration.zero);

      expect(service.displayCurrenciesRequested.length, greaterThan(before));
      expect(service.displayCurrenciesRequested.last, 'USD');
    });

    test('a 503 surfaces as isServiceUnavailable with no report retained', () async {
      final service = _FakeMrrReportService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/x'),
          response: Response(
              requestOptions: RequestOptions(path: '/x'), statusCode: 503),
          type: DioExceptionType.badResponse,
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = MrrReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(provider.isServiceUnavailable, isTrue);
      expect(provider.report, isNull);
    });
  });
}
