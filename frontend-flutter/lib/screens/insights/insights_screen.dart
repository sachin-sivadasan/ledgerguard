import 'package:flutter/material.dart';
import '../../core/utils/apps_gate.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';
import '../../core/mixins/data_loading_mixin.dart';
import '../../models/insight_model.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../providers/insights_provider.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../theme/app_breakpoints.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_error_state.dart';
import '../../widgets/lg_page.dart';
import '../../core/utils/nullable_dates.dart';

class InsightsScreen extends StatefulWidget {
  const InsightsScreen({super.key});

  @override
  State<InsightsScreen> createState() => _InsightsScreenState();
}

class _InsightsScreenState extends State<InsightsScreen>
    with DataLoadingMixin {
  @override
  void loadData(String appId) {
    context.read<InsightsProvider>().setSelectedApp(appId);
  }

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final hasApps = appsProvider.apps.isNotEmpty;
    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate = appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) {
      return LgPage(title: 'AI Insights', child: appsGate);
    }


    if (!hasApps) {
      return LgPage(
        title: 'AI Insights',
        child: LgEmptyState(
          icon: Icons.lightbulb_outlined,
          heading: 'No insights yet',
          description:
              'Connect your Shopify app to get AI-powered insights.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<InsightsProvider>();

    if (provider.error != null) {
      return LgPage(
        title: 'AI Insights',
        child: LgErrorState(message: provider.error!, onRetry: retryLoad),
      );
    }

    if (provider.isLoading && provider.insights.isEmpty) {
      return LgPage(
        title: 'AI Insights',
        child: const Center(child: CircularProgressIndicator()),
      );
    }

    final theme = Theme.of(context);
    final dateFmt = DateFormat('MMM d, h:mm a');

    return LgPage(
      title: 'AI Insights',
      subtitle: 'Daily briefs and revenue chat',
      onRefresh: refreshData,
      child: LgResponsive(
        mobile: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            _BriefsSection(provider: provider, theme: theme, dateFmt: dateFmt, severityIcon: _severityIcon, severityColor: _severityColor),
            const SizedBox(height: LgSpacing.s600),
            _ChatSection(provider: provider),
          ],
        ),
        desktop: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: _BriefsSection(provider: provider, theme: theme, dateFmt: dateFmt, severityIcon: _severityIcon, severityColor: _severityColor),
            ),
            const SizedBox(width: LgSpacing.s600),
            SizedBox(
              width: 400,
              child: _ChatSection(provider: provider),
            ),
          ],
        ),
      ),
    );
  }

  IconData _severityIcon(InsightSeverity s) => switch (s) {
        InsightSeverity.info => Icons.info_outline,
        InsightSeverity.warning => Icons.warning_amber,
        InsightSeverity.critical => Icons.error_outline,
      };

  Color _severityColor(InsightSeverity s) => switch (s) {
        InsightSeverity.info => LgColors.info,
        InsightSeverity.warning => LgColors.warning,
        InsightSeverity.critical => LgColors.critical,
      };
}

class _BriefsSection extends StatelessWidget {
  final InsightsProvider provider;
  final ThemeData theme;
  final DateFormat dateFmt;
  final IconData Function(InsightSeverity) severityIcon;
  final Color Function(InsightSeverity) severityColor;

  const _BriefsSection({
    required this.provider,
    required this.theme,
    required this.dateFmt,
    required this.severityIcon,
    required this.severityColor,
  });

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text('Daily Briefs', style: theme.textTheme.titleMedium),
        const SizedBox(height: LgSpacing.s300),
        ...provider.insights.map((insight) {
          return Padding(
            padding: const EdgeInsets.only(bottom: LgSpacing.s300),
            child: LgCard(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Icon(severityIcon(insight.severity), size: 16, color: severityColor(insight.severity)),
                      const SizedBox(width: LgSpacing.s200),
                      Expanded(child: Text(insight.title, style: theme.textTheme.titleSmall)),
                      Text(formatOrDash(insight.date, dateFmt), style: theme.textTheme.bodySmall),
                    ],
                  ),
                  const SizedBox(height: LgSpacing.s200),
                  Text(insight.summary, style: theme.textTheme.bodyMedium),
                ],
              ),
            ),
          );
        }),
      ],
    );
  }
}

class _ChatSection extends StatelessWidget {
  final InsightsProvider provider;
  const _ChatSection({required this.provider});

  @override
  Widget build(BuildContext context) {
    // The chat backend exists (POST /api/v1/chat, SSE, six tool modules) and
    // nothing in this app calls it yet. Until something does, say that — the
    // previous version answered every question with hardcoded figures about the
    // reader's own revenue, ungated, to every user (F17).
    if (!provider.chatAvailable) {
      return LgCard(
        title: 'Ask about your revenue',
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: LgSpacing.s500),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Icon(Icons.chat_bubble_outline,
                      size: 18, color: LgColors.textSecondary),
                  const SizedBox(width: LgSpacing.s300),
                  Text(
                    'Not available yet',
                    style: Theme.of(context).textTheme.titleSmall,
                  ),
                ],
              ),
              const SizedBox(height: LgSpacing.s300),
              Text(
                'Asking questions about your revenue is still being built. '
                'The insights above are generated from your own synced data — '
                'use those in the meantime.',
                style: TextStyle(fontSize: 13, color: LgColors.textSecondary),
              ),
            ],
          ),
        ),
      );
    }

    return LgCard(
      title: 'Ask about your revenue',
      child: SizedBox(
        height: 400,
        child: Column(
          children: [
            Expanded(
              child: ListView(
                children: provider.messages.map((msg) {
                  return Align(
                    alignment: msg.isUser ? Alignment.centerRight : Alignment.centerLeft,
                    child: Container(
                      margin: const EdgeInsets.only(bottom: LgSpacing.s200),
                      padding: const EdgeInsets.all(LgSpacing.s300),
                      constraints: const BoxConstraints(maxWidth: 320),
                      decoration: BoxDecoration(
                        color: msg.isUser ? LgColors.primary : LgColors.surfaceSecondary,
                        borderRadius: BorderRadius.circular(12),
                      ),
                      child: Text(
                        msg.text,
                        style: TextStyle(
                          fontSize: 13,
                          color: msg.isUser ? Colors.white : LgColors.textPrimary,
                        ),
                      ),
                    ),
                  );
                }).toList(),
              ),
            ),
            const SizedBox(height: LgSpacing.s200),
            _ChatInput(onSend: (_) {}),
          ],
        ),
      ),
    );
  }
}

class _ChatInput extends StatefulWidget {
  final ValueChanged<String> onSend;
  const _ChatInput({required this.onSend});

  @override
  State<_ChatInput> createState() => _ChatInputState();
}

class _ChatInputState extends State<_ChatInput> {
  final _controller = TextEditingController();

  void _send() {
    final text = _controller.text.trim();
    if (text.isEmpty) return;
    widget.onSend(text);
    _controller.clear();
  }

  @override
  Widget build(BuildContext context) {
    return Row(
      children: [
        Expanded(
          child: TextField(
            controller: _controller,
            decoration: const InputDecoration(hintText: 'Ask about revenue...'),
            onSubmitted: (_) => _send(),
          ),
        ),
        const SizedBox(width: LgSpacing.s200),
        IconButton(
          onPressed: _send,
          icon: const Icon(Icons.send, color: LgColors.primary),
        ),
      ],
    );
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }
}
