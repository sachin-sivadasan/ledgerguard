import 'package:flutter/material.dart';
import '../../core/utils/apps_gate.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';
import '../../core/mixins/data_loading_mixin.dart';
import '../../models/transaction_model.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../providers/transaction_provider.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../theme/app_breakpoints.dart';
import '../../widgets/lg_badge.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_data_table.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_page.dart';
import '../../core/utils/nullable_dates.dart';

class TransactionsScreen extends StatefulWidget {
  const TransactionsScreen({super.key});

  @override
  State<TransactionsScreen> createState() => _TransactionsScreenState();
}

class _TransactionsScreenState extends State<TransactionsScreen>
    with DataLoadingMixin {
  @override
  void loadData(String appId) {
    context.read<TransactionProvider>().setSelectedApp(appId);
  }

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final hasApps = appsProvider.apps.isNotEmpty;
    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate = appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) {
      return LgPage(title: 'Transactions', child: appsGate);
    }


    if (!hasApps) {
      return LgPage(
        title: 'Transactions',
        child: LgEmptyState(
          icon: Icons.swap_horiz,
          heading: 'No transactions yet',
          description:
              'Connect your Shopify app to see transaction history.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<TransactionProvider>();

    if (provider.error != null) {
      return LgPage(
        title: 'Transactions',
        child: LgErrorState(message: provider.error!, onRetry: retryLoad),
      );
    }

    if (provider.isLoading && provider.transactions.isEmpty) {
      return LgPage(
        title: 'Transactions',
        child: const Center(child: CircularProgressIndicator()),
      );
    }

    final txns = provider.transactions;
    final dateFmt = DateFormat('MMM d, y');
    final theme = Theme.of(context);
    final totalLabel = '${provider.totalCount} transactions';

    return LgPage(
      title: 'Transactions',
      subtitle: totalLabel,
      onRefresh: refreshData,
      secondaryActions: [
        LgPageAction(label: 'Export CSV', onPressed: () {}),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          // Filters
          Wrap(
            spacing: LgSpacing.s300,
            runSpacing: LgSpacing.s200,
            children: [
              _TypeFilter(
                value: provider.typeFilter,
                onChanged: provider.setTypeFilter,
              ),
              if (context.watch<AppsProvider>().apps.length > 1)
                _AppFilter(
                  value: provider.selectedAppId,
                  onChanged: provider.setSelectedApp,
                ),
              if (provider.typeFilter != null)
                TextButton(onPressed: provider.clearFilters, child: const Text('Clear')),
            ],
          ),
          const SizedBox(height: LgSpacing.s300),

          // Summary
          LgCard(
            child: LgBreakpoints.isMobile(context)
                ? Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      _SummaryRow('Gross Total', '\$${(provider.totalGrossCents / 100).toStringAsFixed(2)}', theme),
                      const SizedBox(height: LgSpacing.s200),
                      _SummaryRow('Net Total', '\$${(provider.totalNetCents / 100).toStringAsFixed(2)}', theme),
                      const SizedBox(height: LgSpacing.s200),
                      _SummaryRow('Shopify Cut', '\$${(provider.shopifyCutCents / 100).toStringAsFixed(2)}', theme, valueColor: LgColors.warning),
                    ],
                  )
                : Row(
                    children: [
                      Text('Gross Total: ', style: theme.textTheme.bodySmall),
                      Text('\$${(provider.totalGrossCents / 100).toStringAsFixed(2)}', style: theme.textTheme.titleSmall),
                      const SizedBox(width: LgSpacing.s600),
                      Text('Net Total: ', style: theme.textTheme.bodySmall),
                      Text('\$${(provider.totalNetCents / 100).toStringAsFixed(2)}', style: theme.textTheme.titleSmall),
                      const SizedBox(width: LgSpacing.s600),
                      Text('Shopify Cut: ', style: theme.textTheme.bodySmall),
                      Text(
                        '\$${(provider.shopifyCutCents / 100).toStringAsFixed(2)}',
                        style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: LgColors.warning),
                      ),
                    ],
                  ),
          ),
          const SizedBox(height: LgSpacing.s300),

          // Empty filter state
          if (txns.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: LgSpacing.s800),
              child: Center(
                child: Column(
                  children: [
                    Icon(Icons.filter_list_off, size: 40, color: LgColors.textDisabled),
                    const SizedBox(height: LgSpacing.s300),
                    Text('No transactions match your filters',
                        style: theme.textTheme.bodyMedium?.copyWith(color: LgColors.textSecondary)),
                  ],
                ),
              ),
            ),

          // Table
          if (txns.isNotEmpty)
          Card(
            child: LgDataTable(
              columns: const [
                LgColumn(title: 'Date'),
                LgColumn(title: 'Store'),
                LgColumn(title: 'Type'),
                LgColumn(title: 'App'),
                LgColumn(title: 'Gross', numeric: true),
                LgColumn(title: 'Net', numeric: true),
              ],
              rows: txns.map((txn) {
                return DataRow(cells: [
                  DataCell(Text(formatOrDash(txn.date, dateFmt))),
                  DataCell(Text(txn.shopDomain.replaceAll('.myshopify.com', ''))),
                  DataCell(LgBadge(label: txn.chargeTypeLabel, tone: _typeTone(txn.chargeType))),
                  DataCell(Text(_appName(txn.appId))),
                  DataCell(Text(txn.grossFormatted)),
                  DataCell(Text(txn.netFormatted)),
                ]);
              }).toList(),
            ),
          ),

          // Load More
          if (provider.hasMore)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: LgSpacing.s400),
              child: Center(
                child: provider.isLoadingMore
                    ? const CircularProgressIndicator()
                    : OutlinedButton(
                        onPressed: provider.loadMore,
                        child: const Text('Load More'),
                      ),
              ),
            ),
        ],
      ),
    );
  }

  BadgeTone _typeTone(ChargeType type) => switch (type) {
        ChargeType.recurring => BadgeTone.success,
        ChargeType.usage => BadgeTone.info,
        ChargeType.oneTime => BadgeTone.attention,
        ChargeType.refund => BadgeTone.critical,
      };

  String _appName(String appId) {
    try {
      final apps = context.read<AppsProvider>().apps;
      return apps.firstWhere((a) => a.id == appId).name;
    } catch (_) {
      return appId;
    }
  }
}

class _SummaryRow extends StatelessWidget {
  final String label;
  final String value;
  final ThemeData theme;
  final Color? valueColor;
  const _SummaryRow(this.label, this.value, this.theme, {this.valueColor});

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisAlignment: MainAxisAlignment.spaceBetween,
      children: [
        Text('$label:', style: theme.textTheme.bodySmall),
        Text(value, style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: valueColor ?? LgColors.textPrimary)),
      ],
    );
  }
}

class _TypeFilter extends StatelessWidget {
  final ChargeType? value;
  final ValueChanged<ChargeType?> onChanged;
  const _TypeFilter({this.value, required this.onChanged});

  @override
  Widget build(BuildContext context) {
    return PopupMenuButton<ChargeType?>(
      onSelected: onChanged,
      itemBuilder: (ctx) => [
        const PopupMenuItem(value: null, child: Text('All Types')),
        ...ChargeType.values.map((t) => PopupMenuItem(value: t, child: Text(t.name.toUpperCase()))),
      ],
      child: Chip(
        label: Text(value?.name.toUpperCase() ?? 'Type'),
        deleteIcon: value != null ? const Icon(Icons.close, size: 14) : null,
        onDeleted: value != null ? () => onChanged(null) : null,
      ),
    );
  }
}

class _AppFilter extends StatelessWidget {
  final String? value;
  final ValueChanged<String> onChanged;
  const _AppFilter({this.value, required this.onChanged});

  @override
  Widget build(BuildContext context) {
    final apps = context.watch<AppsProvider>().apps;
    return PopupMenuButton<String>(
      onSelected: onChanged,
      itemBuilder: (ctx) => [
        ...apps.map((app) => PopupMenuItem(value: app.id, child: Text(app.name))),
      ],
      child: Chip(
        label: Text(apps.firstWhere((a) => a.id == value, orElse: () => apps.first).name),
      ),
    );
  }
}
