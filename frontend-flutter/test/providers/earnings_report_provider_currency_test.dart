import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/core/network/api_client.dart';
import 'package:ledgerguard_flutter/providers/earnings_report_provider.dart';
import 'package:ledgerguard_flutter/providers/settings_provider.dart';
import 'package:ledgerguard_flutter/services/earnings_report_service.dart';

class _FakeEarningsReportService extends EarningsReportService {
  _FakeEarningsReportService({this.result, this.failure})
      : super(ApiClient(baseUrl: 'http://localhost:1'));

  EarningsReport? result;
  Object? failure;
  final List<String> displayCurrenciesRequested = [];

  @override
  Future<EarningsReport> fetchReport(String appId,
      {String? from,
      String? to,
      int? limit,
      int? offset,
      String displayCurrency = '',
      CancelToken? cancelToken}) async {
    displayCurrenciesRequested.add(displayCurrency);
    if (failure != null) throw failure!;
    return result ?? EarningsReport.empty();
  }
}

void main() {
  group('EarningsReportProvider — currency preference scoping', () {
    test('native preference: fetchReport receives displayCurrency=""', () async {
      final service = _FakeEarningsReportService();
      final settings = SettingsProvider();
      final provider = EarningsReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(service.displayCurrenciesRequested.single, isEmpty);
    });

    test('INR preference: fetchReport receives displayCurrency="INR" and per-charge basis is parsed',
        () async {
      final service = _FakeEarningsReportService(
        result: EarningsReport(
          currency: 'INR',
          netEarningsCents: 100,
          pendingCents: 0,
          availableCents: 0,
          paidOutCents: 0,
          charges: [
            EarningsCharge(
              date: DateTime(2026, 12, 24),
              domain: 'x.myshopify.com',
              shopName: 'X',
              grossCents: 10,
              netCents: 8,
              status: 'available',
              availableDate: null,
              rateDate: '2026-12-24',
            ),
          ],
          chargesTotal: 1,
          source: 'ecb',
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = EarningsReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(service.displayCurrenciesRequested.single, 'INR');
      expect(provider.report!.source, 'ecb');
      expect(provider.report!.charges.single.rateDate, '2026-12-24');
    });

    test('changing the Settings currency reloads the report automatically', () async {
      final service = _FakeEarningsReportService();
      final settings = SettingsProvider();
      final provider = EarningsReportProvider(service, settings);
      provider.setSelectedApp('app1');
      await Future<void>.delayed(Duration.zero);

      final before = service.displayCurrenciesRequested.length;
      settings.setCurrency('USD');
      await Future<void>.delayed(Duration.zero);

      expect(service.displayCurrenciesRequested.length, greaterThan(before));
      expect(service.displayCurrenciesRequested.last, 'USD');
    });

    test('a 503 surfaces as isServiceUnavailable with no report retained', () async {
      final service = _FakeEarningsReportService(
        failure: DioException(
          requestOptions: RequestOptions(path: '/x'),
          response: Response(
              requestOptions: RequestOptions(path: '/x'), statusCode: 503),
          type: DioExceptionType.badResponse,
        ),
      );
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = EarningsReportProvider(service, settings);

      await provider.loadReport('app1');

      expect(provider.isServiceUnavailable, isTrue);
      expect(provider.report, isNull);
    });

    test('fetchChargesPage also carries the currency preference', () async {
      final service = _FakeEarningsReportService();
      final settings = SettingsProvider()..setCurrency('INR');
      final provider = EarningsReportProvider(service, settings);
      provider.setSelectedApp('app1');
      await Future<void>.delayed(Duration.zero);

      await provider.fetchChargesPage(limit: 10, offset: 0);

      expect(service.displayCurrenciesRequested.last, 'INR');
    });
  });
}
