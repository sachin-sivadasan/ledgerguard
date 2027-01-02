import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';
import '../../core/mixins/data_loading_mixin.dart';
import '../../core/utils/apps_gate.dart';
import '../../models/webhook_model.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../providers/events_provider.dart' show TimeRange;
import '../../providers/webhook_provider.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../widgets/lg_badge.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_metric_card.dart';
import '../../widgets/lg_metric_grid.dart';
import '../../widgets/lg_page.dart';
import '../../widgets/lg_service_unavailable.dart';

class WebhooksScreen extends StatefulWidget {
  const WebhooksScreen({super.key});

  @override
  State<WebhooksScreen> createState() => _WebhooksScreenState();
}

class _WebhooksScreenState extends State<WebhooksScreen> with DataLoadingMixin {
  @override
  void loadData(String appId) {
    context.read<WebhookProvider>().setSelectedApp(appId);
  }

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final hasApps = appsProvider.apps.isNotEmpty;

    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate =
        appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) {
      return LgPage(title: 'Webhooks', child: appsGate);
    }

    if (!hasApps) {
      return LgPage(
        title: 'Webhooks',
        child: LgEmptyState(
          icon: Icons.webhook,
          heading: 'No webhooks yet',
          description:
              'Connect your Shopify app to see webhook events.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<WebhookProvider>();

    if (provider.isServiceUnavailable) {
      return LgPage(title: 'Webhooks', child: LgServiceUnavailable(onRetry: retryLoad));
    }

    if (provider.error != null) {
      return LgPage(
        title: 'Webhooks',
        child: LgErrorState(message: provider.error!, onRetry: retryLoad),
      );
    }

    if (provider.isLoading && provider.report == null) {
      return const LgPage(
        title: 'Webhooks',
        child: Center(child: CircularProgressIndicator()),
      );
    }

    // Off is a fact the server states (config.WebhookConfig.Enabled()),
    // never inferred from a zero row count — `receivingEnabled == false`
    // specifically, so `null` (unknown: no report yet, or an older server
    // payload that omitted the key) falls through to the ordinary
    // empty/loaded rendering below instead of being guessed at as "off".
    if (provider.receivingEnabled == false) {
      return LgPage(
        title: 'Webhooks',
        child: LgEmptyState(
          icon: Icons.webhook_outlined,
          heading: 'Webhook receiving is off',
          description: 'This host has not enabled webhook verification, so '
              'no deliveries have ever been recorded — this is not the same '
              'as zero failures. An operator needs to turn on webhook '
              'verification and register the webhook endpoints with '
              'Shopify before deliveries will appear here.',
        ),
      );
    }

    final webhooks = provider.deliveries;
    final dateFmt = DateFormat('MMM d, y – h:mm a');
    final theme = Theme.of(context);

    return LgPage(
      title: 'Webhooks',
      subtitle: '${provider.totalInRange} webhook events',
      onRefresh: refreshData,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          // Time range toggle
          SegmentedButton<TimeRange>(
            segments: const [
              ButtonSegment(value: TimeRange.today, label: Text('Today')),
              ButtonSegment(value: TimeRange.thisWeek, label: Text('This Week')),
              ButtonSegment(value: TimeRange.thisMonth, label: Text('This Month')),
            ],
            selected: {provider.timeRange},
            onSelectionChanged: (s) => provider.setTimeRange(s.first),
          ),
          const SizedBox(height: LgSpacing.s400),

          // KPI cards
          LgMetricGrid(
            children: [
              LgMetricCard(label: 'Webhooks ${_rangeLabel(provider.timeRange)}', value: '${provider.totalInRange}', icon: Icons.webhook),
              LgMetricCard(label: 'Failed ${_rangeLabel(provider.timeRange)}', value: '${provider.failedInRange}', icon: Icons.error_outline),
              LgMetricCard(label: 'Success Rate', value: provider.successRate, icon: Icons.check_circle_outline),
            ],
          ),
          const SizedBox(height: LgSpacing.s600),

          // Filters
          Wrap(
            spacing: LgSpacing.s300,
            runSpacing: LgSpacing.s200,
            children: [
              _SourceFilter(
                value: provider.sourceFilter,
                onChanged: provider.setSourceFilter,
              ),
              _StatusFilter(
                value: provider.statusFilter,
                onChanged: provider.setStatusFilter,
              ),
              if (provider.sourceFilter != null ||
                  provider.statusFilter != null)
                TextButton(
                    onPressed: provider.clearFilters,
                    child: const Text('Clear')),
            ],
          ),
          const SizedBox(height: LgSpacing.s300),

          // Pagination label — reflects the server's full filtered count,
          // not merely how many rows this request happened to return.
          if (provider.deliveriesTotal > webhooks.length)
            Padding(
              padding: const EdgeInsets.only(bottom: LgSpacing.s200),
              child: Text(
                  'Showing ${webhooks.length} of ${provider.deliveriesTotal} webhook events',
                  style: TextStyle(fontSize: 12, color: LgColors.textSecondary)),
            ),

          // Empty state once a report has loaded — the "receiving is off"
          // case is handled above by provider.receivingEnabled == false
          // before reaching this point, so everything here means receiving
          // is on (or unconfirmed) and simply has nothing to show: either a
          // filter narrowed it to nothing, or — an equally honest, non-error
          // answer — the selected range genuinely has no deliveries yet.
          if (webhooks.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: LgSpacing.s800),
              child: Center(
                child: Column(
                  children: [
                    Icon(
                        provider.sourceFilter != null || provider.statusFilter != null
                            ? Icons.filter_list_off
                            : Icons.webhook_outlined,
                        size: 40,
                        color: LgColors.textDisabled),
                    const SizedBox(height: LgSpacing.s300),
                    Text(
                        provider.sourceFilter != null || provider.statusFilter != null
                            ? 'No webhooks match your filters'
                            : 'No deliveries in this range',
                        style: theme.textTheme.bodyMedium?.copyWith(color: LgColors.textSecondary)),
                  ],
                ),
              ),
            ),

          // Webhook list
          ...webhooks.map((wh) {
            final isFailed = wh.status == WebhookStatus.failed;
            return Padding(
              padding: const EdgeInsets.only(bottom: LgSpacing.s300),
              child: LgCard(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    // WebhookSource only ever has one value on this
                    // app-scoped page (I2 — see WebhookSource's doc), so
                    // there is no second icon to branch to.
                    Icon(
                      Icons.shopping_cart,
                      size: 20,
                      color: isFailed ? LgColors.critical : LgColors.info,
                    ),
                    const SizedBox(width: LgSpacing.s300),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Expanded(
                                child: Text(wh.topic,
                                    style: theme.textTheme.titleSmall),
                              ),
                              LgBadge(
                                label: wh.status == WebhookStatus.success
                                    ? 'SUCCESS'
                                    : 'FAILED',
                                tone: wh.status == WebhookStatus.success
                                    ? BadgeTone.success
                                    : BadgeTone.critical,
                              ),
                            ],
                          ),
                          const SizedBox(height: LgSpacing.s100),
                          Text(wh.payloadSummary,
                              style: theme.textTheme.bodyMedium),
                          if (isFailed && wh.errorMessage != null) ...[
                            const SizedBox(height: LgSpacing.s100),
                            Text(wh.errorMessage!,
                                style: theme.textTheme.bodySmall?.copyWith(
                                    color: LgColors.critical)),
                          ],
                          const SizedBox(height: LgSpacing.s100),
                          Row(
                            children: [
                              LgBadge(
                                  label: wh.sourceLabel,
                                  tone: BadgeTone.defaultTone),
                              const SizedBox(width: LgSpacing.s300),
                              if (wh.storeDomain != null) ...[
                                Text(
                                  wh.storeDomain!
                                      .replaceAll('.myshopify.com', ''),
                                  style: TextStyle(
                                      fontSize: 12,
                                      color: LgColors.textSecondary),
                                ),
                                const SizedBox(width: LgSpacing.s300),
                              ],
                              Text(
                                dateFmt.format(wh.receivedAt),
                                style: TextStyle(
                                    fontSize: 12,
                                    color: LgColors.textSecondary),
                              ),
                              if (wh.httpStatus != 200) ...[
                                const SizedBox(width: LgSpacing.s300),
                                LgBadge(
                                    label: 'HTTP ${wh.httpStatus}',
                                    tone: BadgeTone.critical),
                              ],
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            );
          }),
        ],
      ),
    );
  }
}

String _rangeLabel(TimeRange range) => switch (range) {
      TimeRange.today => 'Today',
      TimeRange.thisWeek => 'This Week',
      TimeRange.thisMonth => 'This Month',
    };

// _SourceFilter offers "All Sources" / "Shopify" only (I2, review
// 2027-01-02): Razorpay was removed — this app-scoped endpoint can never
// return a Razorpay row (see WebhookSource's doc) — rather than kept as a
// filter option that could never match anything.
class _SourceFilter extends StatelessWidget {
  final WebhookSource? value;
  final ValueChanged<WebhookSource?> onChanged;
  const _SourceFilter({this.value, required this.onChanged});

  @override
  Widget build(BuildContext context) {
    return PopupMenuButton<WebhookSource?>(
      onSelected: onChanged,
      itemBuilder: (ctx) => [
        const PopupMenuItem(value: null, child: Text('All Sources')),
        const PopupMenuItem(
            value: WebhookSource.shopify, child: Text('Shopify')),
      ],
      child: Chip(
        label: Text(value != null ? 'Shopify' : 'Source'),
        deleteIcon: value != null ? const Icon(Icons.close, size: 14) : null,
        onDeleted: value != null ? () => onChanged(null) : null,
      ),
    );
  }
}

class _StatusFilter extends StatelessWidget {
  final WebhookStatus? value;
  final ValueChanged<WebhookStatus?> onChanged;
  const _StatusFilter({this.value, required this.onChanged});

  @override
  Widget build(BuildContext context) {
    return PopupMenuButton<WebhookStatus?>(
      onSelected: onChanged,
      itemBuilder: (ctx) => [
        const PopupMenuItem(value: null, child: Text('All Statuses')),
        const PopupMenuItem(
            value: WebhookStatus.success, child: Text('Success')),
        const PopupMenuItem(
            value: WebhookStatus.failed, child: Text('Failed')),
      ],
      child: Chip(
        label: Text(value != null
            ? (value == WebhookStatus.success ? 'Success' : 'Failed')
            : 'Status'),
        deleteIcon: value != null ? const Icon(Icons.close, size: 14) : null,
        onDeleted: value != null ? () => onChanged(null) : null,
      ),
    );
  }
}

