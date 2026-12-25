import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:ledgerguard_flutter/services/mrr_report_service.dart';

import '../helpers/fake_api_client.dart';

void main() {
  group('MrrReport.fromJson — currency basis', () {
    test('parses camelCase rateDate/source', () {
      final r = MrrReport.fromJson({
        'currency': 'INR',
        'mrrCents': 100,
        'rateDate': '2026-12-24',
        'source': 'ecb',
      });
      expect(r.rateDate, '2026-12-24');
      expect(r.source, 'ecb');
    });

    test('rateDate/source are "" on a native response', () {
      final r = MrrReport.fromJson({'currency': 'USD', 'mrrCents': 100});
      expect(r.rateDate, isEmpty);
      expect(r.source, isEmpty);
    });
  });

  group('MrrReportService.fetchReport — display_currency scoping', () {
    test('native sends NO display_currency parameter', () async {
      final api = FakeApiClient(jsonBody: {'currency': 'USD', 'mrrCents': 100});
      final service = MrrReportService(api);

      await service.fetchReport('app1', from: '2026-12-01', to: '2026-12-25');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/reports/mrr');
      expect(query!.containsKey('display_currency'), isFalse);
    });

    test('a requested displayCurrency sends the parameter and parses the basis', () async {
      final api = FakeApiClient(jsonBody: {
        'currency': 'INR',
        'mrrCents': 415000,
        'rateDate': '2026-12-24',
        'source': 'ecb',
      });
      final service = MrrReportService(api);

      final result =
          await service.fetchReport('app1', displayCurrency: 'INR');

      final (_, query) = api.lastGet!;
      expect(query!['display_currency'], 'INR');
      expect(result.rateDate, '2026-12-24');
      expect(result.source, 'ecb');
    });

    test('a 503 propagates as a DioException', () async {
      final api = FakeApiClient(statusCode: 503, jsonBody: {});
      final service = MrrReportService(api);

      await expectLater(
        service.fetchReport('app1', displayCurrency: 'INR'),
        throwsA(isA<DioException>()
            .having((e) => e.response?.statusCode, 'statusCode', 503)),
      );
    });
  });

  // Fix round 2, I2: the CSV export silently ignored the currency
  // preference, so a file downloaded from a screen showing ₹ figures came
  // back as an unlabelled, native-USD CSV.
  group('MrrReportService.fetchCsvBytes — display_currency scoping', () {
    test('native sends NO display_currency parameter', () async {
      final api = FakeApiClient(bytesBody: const [1, 2, 3]);
      final service = MrrReportService(api);

      await service.fetchCsvBytes('app1', from: '2026-12-01', to: '2026-12-25');

      final (path, query) = api.lastGet!;
      expect(path, '/api/v1/apps/app1/reports/mrr');
      expect(query!['format'], 'csv');
      expect(query.containsKey('display_currency'), isFalse);
    });

    test('a requested displayCurrency sends the parameter on the CSV path too', () async {
      final api = FakeApiClient(bytesBody: const [1, 2, 3]);
      final service = MrrReportService(api);

      await service.fetchCsvBytes('app1', displayCurrency: 'INR');

      final (_, query) = api.lastGet!;
      expect(query!['display_currency'], 'INR',
          reason: 'the backend only emits currency/rateDate CSV columns when this is '
              'present -- dropping it exports an unlabelled, native file from a screen '
              'showing converted figures');
    });
  });
}
