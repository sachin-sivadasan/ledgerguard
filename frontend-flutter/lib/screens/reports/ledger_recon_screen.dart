import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import '../../core/utils/apps_gate.dart';

import '../../core/format/money.dart';
import 'package:go_router/go_router.dart';
import 'package:provider/provider.dart';
import '../../core/mixins/data_loading_mixin.dart';
import '../../core/utils/file_download.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../providers/ledger_recon_provider.dart';
import '../../services/ledger_recon_service.dart';
import '../../theme/app_breakpoints.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_page.dart';
import '../../widgets/lg_service_unavailable.dart';

/// Formats in the currency the report reported — "" renders unlabelled.
///
/// The '\$' that used to be hardcoded here rendered every partner's figures in
/// dollars regardless of what they were paid in.
String _money(int cents, String currency) =>
    formatMoneyCentsWhole(cents, currency);

class LedgerReconScreen extends StatefulWidget {
  const LedgerReconScreen({super.key});

  @override
  State<LedgerReconScreen> createState() => _LedgerReconScreenState();
}

class _LedgerReconScreenState extends State<LedgerReconScreen>
    with DataLoadingMixin {
  @override
  void loadData(String appId) {
    context.read<LedgerReconProvider>().setSelectedApp(appId);
  }

  Future<void> _exportCsv() async {
    final messenger = ScaffoldMessenger.of(context);
    final provider = context.read<LedgerReconProvider>();
    if (provider.selectedAppId == null) return;
    try {
      final bytes = await provider.fetchCsvBytes();
      if (bytes == null || bytes.isEmpty) {
        if (!mounted) return;
        messenger.showSnackBar(
          const SnackBar(content: Text('CSV export returned no data.')),
        );
        return;
      }
      final ok = downloadBytes(bytes, 'ledger-reconciliation.csv', 'text/csv');
      if (!mounted) return;
      if (!ok) {
        messenger.showSnackBar(
          const SnackBar(
            content: Text('CSV export is only available on the web app.'),
          ),
        );
      }
    } catch (e) {
      debugPrint('ledger-recon: CSV export failed: $e');
      if (!mounted) return;
      final unavailable = e is DioException && e.response?.statusCode == 503;
      messenger.showSnackBar(
        SnackBar(
          content: Text(
            unavailable
                ? 'Service temporarily unavailable. Please try again shortly.'
                : 'Could not export CSV. Please try again.',
          ),
        ),
      );
    }
  }

  LgPage _shell(Widget child) => LgPage(
    title: 'Ledger Reconciliation',
    breadcrumb: 'Reports › Guard',
    backAction: () => context.go('/reports'),
    child: child,
  );

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate = appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) return _shell(appsGate);

    if (appsProvider.apps.isEmpty) {
      return _shell(
        LgEmptyState(
          icon: Icons.balance_outlined,
          heading: 'No data yet',
          description: 'Connect your Shopify app to reconcile its ledger.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<LedgerReconProvider>();
    if (provider.isServiceUnavailable) {
      return _shell(LgServiceUnavailable(onRetry: retryLoad));
    }
    if (provider.error != null) {
      return _shell(LgErrorState(message: provider.error!, onRetry: retryLoad));
    }
    if (provider.isLoading && provider.report == null) {
      return _shell(const Center(child: CircularProgressIndicator()));
    }

    final report = provider.report ?? ReconReport.empty();
    final appsList = appsProvider.apps;
    final hasData = report.monthsAudited > 0;

    return LgPage(
      title: 'Ledger Reconciliation',
      breadcrumb: 'Reports › Guard',
      subtitle:
          'Does the money add up? Gross = net + revenue share + processing.',
      backAction: () => context.go('/reports'),
      onRefresh: refreshData,
      secondaryActions: [
        LgPageAction(label: 'Export CSV', onPressed: _exportCsv),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          PopupMenuButton<String>(
            onSelected: provider.setSelectedApp,
            itemBuilder: (_) => appsList
                .map((a) => PopupMenuItem(value: a.id, child: Text(a.name)))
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
          const SizedBox(height: LgSpacing.s400),
          if (!hasData)
            const LgEmptyState(
              icon: Icons.balance_outlined,
              heading: 'Nothing to reconcile yet',
              description:
                  'Once transactions are synced, the monthly reconciliation appears here.',
            )
          else ...[
            _Verdict(report: report),
            const SizedBox(height: LgSpacing.s400),
            _KpiRow(report: report),
            const SizedBox(height: LgSpacing.s600),
            _ReconTable(report: report),
            const SizedBox(height: LgSpacing.s400),
            Text(
              // F68 (audit 2026-12-30): processing is not reported by Shopify — it is
              // DERIVED as gross − revenue_share − net, so for a normal synced sale the
              // three buckets summing to gross is definitional, not an independent test.
              // The check that can actually fail is whether the derived processing rate
              // looks plausible (an implausibly high rate usually means revenue-share
              // data never synced and got folded into processing); it misses that gap
              // below roughly 15-20% of a month's gross. A query-failed month is shown
              // as a failure, not a zero.
              'Net + revenue share + processing accounts for gross (within 1%) by construction for a synced sale — processing isn\'t reported by Shopify, it\'s derived as the gap between the other two. The real check is whether that derived rate looks plausible; an implausible rate usually means revenue-share data didn\'t sync. A residual still shows up for refunds and other excluded rows.',
              style: Theme.of(
                context,
              ).textTheme.bodySmall?.copyWith(color: LgColors.textSecondary),
            ),
          ],
        ],
      ),
    );
  }
}

class _Verdict extends StatelessWidget {
  final ReconReport report;
  const _Verdict({required this.report});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final ok = report.reconciled;
    final color = ok ? LgColors.success : LgColors.warning;
    return LgCard(
      child: Row(
        children: [
          Icon(
            ok ? Icons.verified_outlined : Icons.warning_amber_rounded,
            color: color,
            size: 28,
          ),
          const SizedBox(width: LgSpacing.s400),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  ok
                      ? 'No fee-data gaps detected'
                      : '${report.monthsFlagged} of ${report.monthsAudited} months don\'t reconcile',
                  style: theme.textTheme.titleMedium?.copyWith(
                    fontWeight: FontWeight.w700,
                    color: color,
                  ),
                ),
                const SizedBox(height: LgSpacing.s100),
                Text(
                  ok
                      // F68 (audit 2026-12-30): "every dollar accounted for" overclaimed
                      // what this check can prove. Processing is DERIVED as the gap
                      // between gross and net+revenue-share, so for a synced sale the
                      // three buckets sum to gross by construction, not by independent
                      // agreement — a clean identity is expected, not evidence. The one
                      // check that can fail for a real reason is whether the processing
                      // rate itself looks plausible (it catches most, not all, missing
                      // revenue-share data — see the note below).
                      ? 'The three buckets close for every audited month, and no month\'s '
                          'derived processing rate looks implausible.'
                      : 'Some months leave a residual the buckets don\'t explain, an '
                          'implausible processing rate (likely unsynced revenue-share '
                          'data), or a failed query — review the table.',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: LgColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _KpiRow extends StatelessWidget {
  final ReconReport report;
  const _KpiRow({required this.report});

  @override
  Widget build(BuildContext context) {
    final cards = [
      _Kpi(
        label: 'Gross',
        value: _money(report.totalGrossCents, report.currency),
        color: LgColors.textPrimary,
        footnote: 'merchants paid',
      ),
      _Kpi(
        label: 'Net',
        value: _money(report.totalNetCents, report.currency),
        color: LgColors.success,
        footnote: 'your payout',
      ),
      _Kpi(
        label: 'Revenue share',
        value: _money(report.totalRevenueShareCents, report.currency),
        color: LgColors.warning,
        footnote: "Shopify's cut",
      ),
      _Kpi(
        label: 'Processing',
        value: _money(report.totalProcessingCents, report.currency),
        color: LgColors.warning,
        footnote: 'derived',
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

class _Kpi extends StatelessWidget {
  final String label;
  final String value;
  final Color color;
  final String footnote;
  const _Kpi({
    required this.label,
    required this.value,
    required this.color,
    required this.footnote,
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
          const SizedBox(height: LgSpacing.s100),
          Text(
            footnote,
            style: theme.textTheme.bodySmall?.copyWith(
              color: LgColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }
}

class _ReconTable extends StatelessWidget {
  final ReconReport report;
  const _ReconTable({required this.report});

  @override
  Widget build(BuildContext context) {
    return LgCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Monthly reconciliation',
            style: Theme.of(context).textTheme.titleSmall,
          ),
          const SizedBox(height: LgSpacing.s300),
          LgBreakpoints.isMobile(context)
              ? SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: _table(),
                )
              : _table(),
        ],
      ),
    );
  }

  Widget _table() {
    return Table(
      columnWidths: const {
        0: FlexColumnWidth(0.9),
        1: FlexColumnWidth(1.1),
        2: FlexColumnWidth(1.1),
        3: FlexColumnWidth(1.1),
        4: FlexColumnWidth(1.1),
        5: FlexColumnWidth(1),
      },
      children: [
        TableRow(
          decoration: BoxDecoration(color: LgColors.surfaceSecondary),
          children:
              ['Month', 'Gross', 'Net', 'Revenue share', 'Processing', 'Status']
                  .map(
                    (h) => Padding(
                      padding: const EdgeInsets.all(8),
                      child: Text(
                        h,
                        style: const TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                          color: LgColors.textSecondary,
                        ),
                      ),
                    ),
                  )
                  .toList(),
        ),
        ...report.months.map(
          (m) => TableRow(
            children: m.queryFailed
                ? [
                    _cell(m.month),
                    // F58: a failed month's figures are not zero — they are
                    // unknown. Rendering "$0.00" here would be the exact
                    // defect this fix removes: a blank/dash is honest, a
                    // number that looks measured is not.
                    _cell('—'),
                    _cell('—'),
                    _cell('—'),
                    _cell('—'),
                    _statusCell(m),
                  ]
                : [
                    _cell(m.month),
                    _cell(_money(m.grossCents, report.currency)),
                    _cell(_money(m.netCents, report.currency)),
                    _cell(_money(m.revenueShareCents, report.currency)),
                    _processingCell(m),
                    _statusCell(m),
                  ],
          ),
        ),
      ],
    );
  }

  // Processing shows the derived amount with its rate beneath — an off-norm rate (its own
  // colour when suspect) is the visible tell that revenue-share data didn't sync.
  Widget _processingCell(ReconMonth m) {
    final suspect = m.processingSuspect;
    return Padding(
      padding: const EdgeInsets.all(8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            _money(m.processingCents, report.currency),
            style: const TextStyle(fontSize: 13),
          ),
          Text(
            '${m.processingPct.toStringAsFixed(1)}%',
            style: TextStyle(
              fontSize: 11,
              fontWeight: suspect ? FontWeight.w700 : FontWeight.w400,
              color: suspect ? LgColors.warning : LgColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }

  // Status reflects WHY a month is flagged: a bucket gap (residual) vs an implausible
  // processing rate (absorbed revenue-share data) vs the transaction query itself
  // failing (queryFailed, F58) — these three never read the same, and a failed query
  // must never be mistaken for a clean or empty month.
  Widget _statusCell(ReconMonth m) {
    if (m.queryFailed) {
      return const Padding(
        padding: EdgeInsets.all(8),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.error_outline, size: 16, color: LgColors.critical),
            SizedBox(width: 4),
            Text(
              'query failed',
              style: TextStyle(fontSize: 12, color: LgColors.critical),
            ),
          ],
        ),
      );
    }
    if (m.reconciled) {
      return const Padding(
        padding: EdgeInsets.all(8),
        child: Icon(
          Icons.check_circle_outline,
          size: 16,
          color: LgColors.success,
        ),
      );
    }
    final label = m.processingSuspect
        ? 'fee unsynced'
        : _money(m.residualCents, report.currency);
    return Padding(
      padding: const EdgeInsets.all(8),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Icon(
            Icons.warning_amber_rounded,
            size: 16,
            color: LgColors.warning,
          ),
          const SizedBox(width: 4),
          Text(
            label,
            style: const TextStyle(fontSize: 12, color: LgColors.warning),
          ),
        ],
      ),
    );
  }

  Widget _cell(String text) => Padding(
    padding: const EdgeInsets.all(8),
    child: Text(text, style: const TextStyle(fontSize: 13)),
  );
}
