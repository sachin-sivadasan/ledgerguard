import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/earnings_report_service.dart';

import '../helpers/fake_api_client.dart';

void main() {
  group('EarningsReport.fromJson — currency basis', () {
    test('parses top-level source and per-charge rateDate (no top-level rateDate)', () {
      final r = EarningsReport.fromJson({
        'currency': 'INR',
        'netEarningsCents': 100,
        'source': 'ecb',
        'charges': [
          {'date': '2026-12-20', 'grossCents': 10, 'netCents': 8, 'rateDate': '2026-12-20'},
          {'date': '2026-12-22', 'grossCents': 10, 'netCents': 8, 'rateDate': '2026-12-22'},
        ],
      });
      expect(r.source, 'ecb');
      expect(r.charges[0].rateDate, '2026-12-20');
      expect(r.charges[1].rateDate, '2026-12-22');
      // Rows CAN carry different rate dates — ConvertFlow prices each at its
      // own transaction date, unlike the MRR/metrics one-rate-per-response
      // policy.
      expect(r.charges[0].rateDate, isNot(r.charges[1].rateDate));
    });

    test('source and every charge rateDate are "" on a native response', () {
      final r = EarningsReport.fromJson({
        'currency': 'USD',
        'charges': [
          {'date': '2026-12-20', 'grossCents': 10, 'netCents': 8},
        ],
      });
      expect(r.source, isEmpty);
      expect(r.charges.single.rateDate, isEmpty);
    });
  });

  group('EarningsReportService.fetchReport — display_currency scoping', () {
    test('native sends NO display_currency parameter', () async {
      final api = FakeApiClient(jsonBody: {'currency': 'USD'});
      final service = EarningsReportService(api);

      await service.fetchReport('app1', from: '2026-12-01', to: '2026-12-25');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/reports/earnings');
      expect(query!.containsKey('display_currency'), isFalse);
    });

    test('a requested displayCurrency sends the parameter and parses the basis', () async {
      final api = FakeApiClient(jsonBody: {
        'currency': 'INR',
        'source': 'ecb',
        'charges': [
          {'date': '2026-12-24', 'grossCents': 10, 'netCents': 8, 'rateDate': '2026-12-24'},
        ],
      });
      final service = EarningsReportService(api);

      final result =
          await service.fetchReport('app1', displayCurrency: 'INR');

      final (_, query) = api.lastGet!;
      expect(query!['display_currency'], 'INR');
      expect(result.source, 'ecb');
      expect(result.charges.single.rateDate, '2026-12-24');
    });

    test('a 503 propagates as a DioException', () async {
      final api = FakeApiClient(statusCode: 503, jsonBody: {});
      final service = EarningsReportService(api);

      await expectLater(
        service.fetchReport('app1', displayCurrency: 'INR'),
        throwsA(isA<DioException>()
            .having((e) => e.response?.statusCode, 'statusCode', 503)),
      );
    });
  });

  // Fix round 2, I2: the CSV export silently ignored the currency
  // preference.
  group('EarningsReportService.fetchCsvBytes — display_currency scoping', () {
    test('native sends NO display_currency parameter', () async {
      final api = FakeApiClient(bytesBody: const [1, 2, 3]);
      final service = EarningsReportService(api);

      await service.fetchCsvBytes('app1', from: '2026-12-01', to: '2026-12-25');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/reports/earnings');
      expect(query!['format'], 'csv');
      expect(query.containsKey('display_currency'), isFalse);
    });

    test('a requested displayCurrency sends the parameter on the CSV path too', () async {
      final api = FakeApiClient(bytesBody: const [1, 2, 3]);
      final service = EarningsReportService(api);

      await service.fetchCsvBytes('app1', displayCurrency: 'INR');

      final (_, query) = api.lastGet!;
      expect(query!['display_currency'], 'INR');
    });
  });
}
