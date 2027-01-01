import 'package:dio/dio.dart';
import 'package:fl_chart/fl_chart.dart';
import 'package:flutter/material.dart';
import '../../core/utils/apps_gate.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';
import '../../core/mixins/data_loading_mixin.dart';
import '../../core/utils/file_download.dart';
import '../../core/utils/nullable_money.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../providers/churn_provider.dart';
import '../../services/churn_service.dart';
import '../../theme/app_breakpoints.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_page.dart';
import '../../widgets/lg_service_unavailable.dart';
import '../../widgets/lg_table.dart';
import '../../widgets/mrr_lost_text.dart';

class ChurnScreen extends StatefulWidget {
  const ChurnScreen({super.key});

  @override
  State<ChurnScreen> createState() => _ChurnScreenState();
}

class _ChurnScreenState extends State<ChurnScreen> with DataLoadingMixin {
  @override
  void loadData(String appId) {
    context.read<ChurnProvider>().setSelectedApp(appId);
  }

  Future<void> _exportCsv() async {
    final messenger = ScaffoldMessenger.of(context);
    final provider = context.read<ChurnProvider>();
    final appId = provider.selectedAppId;
    if (appId == null) return;

    try {
      final bytes = await provider.fetchCsvBytes();
      if (bytes == null || bytes.isEmpty) {
        if (!mounted) return;
        messenger.showSnackBar(
          const SnackBar(content: Text('CSV export returned no data.')),
        );
        return;
      }
      final filename =
          'churn-${DateTime.now().toIso8601String().split('T').first}.csv';
      final ok = downloadBytes(bytes, filename, 'text/csv');
      if (!mounted) return;
      if (!ok) {
        messenger.showSnackBar(
          const SnackBar(
            content: Text('CSV export is only available on the web app.'),
          ),
        );
      }
    } catch (e) {
      // Don't swallow the cause — surface a 503 with the same "service
      // unavailable" copy the report body uses, and log everything else so
      // export failures stay diagnosable.
      debugPrint('churn: CSV export failed: $e');
      if (!mounted) return;
      final isUnavailable = e is DioException && e.response?.statusCode == 503;
      messenger.showSnackBar(
        SnackBar(
          content: Text(
            isUnavailable
                ? 'Service temporarily unavailable. Please try again shortly.'
                : 'Could not export CSV. Please try again.',
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final hasApps = appsProvider.apps.isNotEmpty;
    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate = appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) {
      return LgPage(
        title: 'Churn',
        breadcrumb: 'Reports › Retention & Risk',
        backAction: () => context.go('/reports'),
        child: appsGate,
      );
    }


    if (!hasApps) {
      return LgPage(
        title: 'Churn',
        breadcrumb: 'Reports › Retention & Risk',
        backAction: () => context.go('/reports'),
        child: LgEmptyState(
          icon: Icons.trending_down_outlined,
          heading: 'No data yet',
          description: 'Connect your Shopify app to see churn.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<ChurnProvider>();

    if (provider.isServiceUnavailable) {
      return LgPage(
        title: 'Churn',
        breadcrumb: 'Reports › Retention & Risk',
        backAction: () => context.go('/reports'),
        child: LgServiceUnavailable(onRetry: retryLoad),
      );
    }

    if (provider.error != null) {
      return LgPage(
        title: 'Churn',
        breadcrumb: 'Reports › Retention & Risk',
        backAction: () => context.go('/reports'),
        child: LgErrorState(message: provider.error!, onRetry: retryLoad),
      );
    }

    if (provider.isLoading && provider.report == null) {
      return LgPage(
        title: 'Churn',
        breadcrumb: 'Reports › Retention & Risk',
        backAction: () => context.go('/reports'),
        child: const Center(child: CircularProgressIndicator()),
      );
    }

    final report = provider.report ?? ChurnReport.empty();
    final appsList = appsProvider.apps;
    final showAppFilter = appsList.isNotEmpty;
    final currency = report.currency;
    final hasChurn =
        report.stores.isNotEmpty ||
        report.churnedCount > 0 ||
        report.churnedMrrLostCents > 0;

    return LgPage(
      title: 'Churn',
      subtitle:
          'Stores currently churned — MRR lost, count, and ranking; churn-rate trend over the selected range',
      breadcrumb: 'Reports › Retention & Risk',
      backAction: () => context.go('/reports'),
      onRefresh: refreshData,
      dateRange: provider.dateRange,
      onDateRangeChanged: provider.setDateRange,
      secondaryActions: [
        LgPageAction(label: 'Export CSV', onPressed: _exportCsv),
      ],
      // Normal page scroll: the report is a short summary (KPIs + trend + an
      // 8-row churned-stores preview + "View all" → the dedicated, paged stores
      // page). No pinned porthole.
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (showAppFilter) ...[
            PopupMenuButton<String>(
              onSelected: provider.setSelectedApp,
              itemBuilder: (_) => appsList
                  .map(
                    (app) =>
                        PopupMenuItem(value: app.id, child: Text(app.name)),
                  )
                  .toList(),
              child: Chip(
                label: Text(
                  appsList
                      .firstWhere(
                        (a) => a.id == provider.selectedAppId,
                        orElse: () => appsList.first,
                      )
                      .name,
                ),
              ),
            ),
            const SizedBox(height: LgSpacing.s300),
          ],
          if (!hasChurn)
            const LgEmptyState(
              icon: Icons.check_circle_outline,
              heading: 'No churned stores 🎉',
              description:
                  'No subscriptions are currently in the CHURNED state. Retention is holding steady.',
            )
          else ...[
            _HeroRow(report: report, currency: currency),
            const SizedBox(height: LgSpacing.s600),
            _TrendCard(report: report),
            const SizedBox(height: LgSpacing.s600),
            _StoresTable(report: report, currency: currency),
          ],
        ],
      ),
    );
  }
}

// ─── Hero KPI cards ─────────────────────────────────────────────────
class _HeroRow extends StatelessWidget {
  final ChurnReport report;
  final String currency;
  const _HeroRow({required this.report, required this.currency});

  @override
  Widget build(BuildContext context) {
    final cards = [
      _KpiCard(
        label: 'Churn Rate',
        value: _percent(report.churnRate),
        color: LgColors.critical,
        footnote: 'churned ÷ total subscriptions (current)',
      ),
      _KpiCard(
        label: 'Churned MRR Lost',
        value: '-${_money(report.churnedMrrLostCents, currency)}',
        color: LgColors.critical,
        footnote: 'recurring revenue removed from ledger',
      ),
      _KpiCard(
        label: 'Churned Customers',
        value: '${report.churnedCount}',
        color: LgColors.textPrimary,
        footnote: 'stores reaching risk state CHURNED',
      ),
    ];

    if (LgBreakpoints.isMobile(context)) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (var i = 0; i < cards.length; i++) ...[
            if (i > 0) const SizedBox(height: LgSpacing.s300),
            cards[i],
          ],
        ],
      );
    }
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (var i = 0; i < cards.length; i++) ...[
            if (i > 0) const SizedBox(width: LgSpacing.s300),
            Expanded(child: cards[i]),
          ],
        ],
      ),
    );
  }
}

class _KpiCard extends StatelessWidget {
  final String label;
  final String value;
  final Color color;
  final String? footnote;
  const _KpiCard({
    required this.label,
    required this.value,
    required this.color,
    this.footnote,
  });

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return LgCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: theme.textTheme.bodySmall?.copyWith(
              color: LgColors.textSecondary,
            ),
          ),
          const SizedBox(height: LgSpacing.s200),
          Text(
            value,
            style: theme.textTheme.headlineMedium?.copyWith(
              color: color,
              fontWeight: FontWeight.w700,
            ),
          ),
          if (footnote != null) ...[
            const SizedBox(height: LgSpacing.s100),
            Text(
              footnote!,
              style: theme.textTheme.bodySmall?.copyWith(
                color: LgColors.textSecondary,
              ),
            ),
          ],
        ],
      ),
    );
  }
}

// ─── Trend card ─────────────────────────────────────────────────────
class _TrendCard extends StatelessWidget {
  final ChurnReport report;
  const _TrendCard({required this.report});

  @override
  Widget build(BuildContext context) {
    final trend = report.trend;
    if (trend.isEmpty) {
      return LgCard(
        title: 'Churn Rate — trend',
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: LgSpacing.s600),
          child: Center(
            child: Text(
              'Trend data not yet available for this range.',
              style: Theme.of(
                context,
              ).textTheme.bodySmall?.copyWith(color: LgColors.textSecondary),
            ),
          ),
        ),
      );
    }

    // Plot churn rate as a percentage (0..100) for readable axis labels.
    final spots = <FlSpot>[
      for (var i = 0; i < trend.length; i++)
        FlSpot(i.toDouble(), trend[i].churnRate * 100),
    ];
    final maxY = spots.map((s) => s.y).fold<double>(0, (a, b) => a > b ? a : b);

    return LgCard(
      title: 'Churn Rate — trend',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              _LegendDot(color: LgColors.critical, label: 'Churn rate'),
            ],
          ),
          const SizedBox(height: LgSpacing.s200),
          SizedBox(
            height: 200,
            child: LineChart(
              LineChartData(
                minY: 0,
                maxY: maxY == 0 ? 1 : maxY * 1.2,
                gridData: const FlGridData(show: false),
                borderData: FlBorderData(show: false),
                titlesData: FlTitlesData(
                  topTitles: const AxisTitles(
                    sideTitles: SideTitles(showTitles: false),
                  ),
                  rightTitles: const AxisTitles(
                    sideTitles: SideTitles(showTitles: false),
                  ),
                  leftTitles: AxisTitles(
                    sideTitles: SideTitles(
                      showTitles: true,
                      reservedSize: 44,
                      getTitlesWidget: (value, meta) {
                        if (value == meta.min || value == meta.max) {
                          return const SizedBox.shrink();
                        }
                        return Text(
                          '${value.toStringAsFixed(1)}%',
                          style: const TextStyle(fontSize: 10),
                        );
                      },
                    ),
                  ),
                  bottomTitles: AxisTitles(
                    sideTitles: SideTitles(
                      showTitles: true,
                      interval: (trend.length / 4)
                          .clamp(1, trend.length)
                          .toDouble(),
                      getTitlesWidget: (value, meta) {
                        final i = value.toInt();
                        if (i < 0 || i >= trend.length) {
                          return const SizedBox.shrink();
                        }
                        return Padding(
                          padding: const EdgeInsets.only(top: 6),
                          child: Text(
                            DateFormat('MMM d').format(trend[i].date),
                            style: const TextStyle(fontSize: 10),
                          ),
                        );
                      },
                    ),
                  ),
                ),
                lineBarsData: [
                  LineChartBarData(
                    spots: spots,
                    isCurved: true,
                    color: LgColors.critical,
                    barWidth: 2,
                    dotData: const FlDotData(show: false),
                    belowBarData: BarAreaData(
                      show: true,
                      color: LgColors.critical.withValues(alpha: 0.10),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _LegendDot extends StatelessWidget {
  final Color color;
  final String label;
  const _LegendDot({required this.color, required this.label});

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(width: 10, height: 10, color: color),
        const SizedBox(width: LgSpacing.s100),
        Text(
          label,
          style: Theme.of(
            context,
          ).textTheme.bodySmall?.copyWith(color: LgColors.textSecondary),
        ),
      ],
    );
  }
}

// ─── Ranked churned-stores table ────────────────────────────────────
class _StoresTable extends StatelessWidget {
  final ChurnReport report;
  final String currency;
  const _StoresTable({required this.report, required this.currency});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    // Unknown-figure rows (F16b) sort last regardless of direction — see
    // compareCentsUnknownLast: an unknown loss is not the smallest real
    // loss, it is the absence of one, and the old `b.mrrLostCents.compareTo(
    // a.mrrLostCents)` (both non-nullable ints, with the server sending 0 for
    // unknown) already sank them to the bottom by accident. This makes that
    // placement deliberate and keeps it correct now that unknown is its own
    // state rather than a 0 that happens to be small.
    final stores = [...report.stores]
      ..sort((a, b) => compareCentsUnknownLast(a.mrrLostCents, b.mrrLostCents));

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          'Churned Stores (ranked by MRR lost)',
          style: theme.textTheme.titleMedium,
        ),
        const SizedBox(height: LgSpacing.s300),
        LgTable(
          columns: const [
            LgTableColumn('STORE', flex: 4),
            LgTableColumn('MRR LOST', flex: 2, numeric: true),
            LgTableColumn('CHURNED DATE', flex: 2, numeric: true),
            LgTableColumn('TENURE', flex: 2, numeric: true),
          ],
          rows: [
            for (final s in stores)
              [
                _StoreCell(store: s),
                MrrLostText(
                  cents: s.mrrLostCents,
                  currency: currency,
                  style: theme.textTheme.titleSmall?.copyWith(
                    color: LgColors.critical,
                  ),
                ),
                Text(
                  s.churnedDate != null
                      ? DateFormat('MMM d').format(s.churnedDate!)
                      : '—',
                  style: theme.textTheme.bodySmall,
                ),
                Text(
                  _tenure(s.tenureDays),
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: LgColors.textSecondary,
                  ),
                ),
              ],
          ],
        ),
        if (report.storesTotal > report.stores.length) ...[
          const SizedBox(height: LgSpacing.s300),
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton(
              onPressed: () => context.go('/reports/churn/stores'),
              child: Text('View all ${report.storesTotal} churned stores  →'),
            ),
          ),
        ],
      ],
    );
  }
}

/// Two-line store cell: shop name over plan (or domain) — links to store detail.
class _StoreCell extends StatelessWidget {
  final ChurnStore store;
  const _StoreCell({required this.store});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final name = store.shopName.isNotEmpty
        ? store.shopName
        : store.domain.replaceAll('.myshopify.com', '');

    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: InkWell(
        onTap: () => context.go('/stores/${store.domain}'),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(name, style: theme.textTheme.titleSmall),
            const SizedBox(height: LgSpacing.s100),
            Text(
              store.planName.isNotEmpty ? store.planName : store.domain,
              style: theme.textTheme.bodySmall?.copyWith(
                color: LgColors.textSecondary,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

String _money(int cents, String currency) {
  final format = NumberFormat.simpleCurrency(name: currency);
  return format.format(cents / 100);
}

String _percent(double rate) => '${(rate * 100).toStringAsFixed(1)}%';

String _tenure(int days) {
  if (days <= 0) return '—';
  final months = days / 30.0;
  return '${months.toStringAsFixed(1)} mo';
}
