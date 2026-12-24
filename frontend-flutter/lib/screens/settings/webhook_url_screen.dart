import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';

import '../../core/network/api_client.dart';
import '../../providers/apps_provider.dart';
import '../../services/webhook_token_service.dart';
import '../../theme/app_spacing.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_page.dart';

/// Settings › Webhook URL — generate the address Shopify delivers to.
///
/// A Shopify webhook names the SHOP and never the APP, so the delivery URL has
/// to carry the app (F74). That makes this URL both an address and a secret,
/// and the screen is shaped around the two consequences:
///
///   * It is shown ONCE. The server keeps a SHA-256, so navigating away loses
///     it and the only remedy is minting a new one.
///   * Minting a new one REVOKES the old. For an app already receiving
///     deliveries that is an outage until Shopify is updated, so the button
///     says so and asks first.
///
/// We cannot register this with Shopify on the developer's behalf: webhook
/// registration is an Admin API mutation needing a shop token we do not hold,
/// and the Partner API has no equivalent. Hence copy-and-paste.
class WebhookUrlScreen extends StatefulWidget {
  const WebhookUrlScreen({super.key});

  @override
  State<WebhookUrlScreen> createState() => _WebhookUrlScreenState();
}

class _WebhookUrlScreenState extends State<WebhookUrlScreen> {
  late final WebhookTokenService _service =
      WebhookTokenService(context.read<ApiClient>());

  WebhookTokenMint? _mint;
  bool _busy = false;
  String? _error;

  Future<void> _mintToken(String appId, {required bool replacing}) async {
    if (replacing && !await _confirmReplace()) return;

    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final mint = await _service.mint(appId);
      if (!mounted) return;
      setState(() => _mint = mint);
    } catch (e) {
      if (!mounted) return;
      // Surfaced, not swallowed: a failed mint that looked like success would
      // leave a URL pasted into Shopify that resolves to nothing.
      setState(() => _error = 'Could not generate a URL. $e');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<bool> _confirmReplace() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Replace the current URL?'),
        content: const Text(
          'The URL you are using now will stop working immediately. If Shopify '
          'is already sending to it, deliveries will fail until you paste the '
          'new URL into your Partner Dashboard.',
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.of(ctx).pop(false),
              child: const Text('Cancel')),
          FilledButton(
              onPressed: () => Navigator.of(ctx).pop(true),
              child: const Text('Replace it')),
        ],
      ),
    );
    return ok ?? false;
  }

  @override
  Widget build(BuildContext context) {
    final app = context.watch<AppsProvider>().selectedApp;
    final theme = Theme.of(context);

    return LgPage(
      title: 'Webhook URL',
      subtitle: 'Let Shopify tell us about changes as they happen',
      child: app == null
          ? const LgEmptyState(
              icon: Icons.webhook,
              heading: 'No app selected',
              description:
                  'Choose an app first — a webhook URL belongs to one app, '
                  'because identifying the app is the whole point of it.',
            )
          : SingleChildScrollView(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  LgCard(
                    title: 'How this works',
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          'Shopify tells us a store changed, but not which of your apps '
                          'it concerns. Generating a URL below solves that: the address '
                          'itself identifies ${app.name}, and only you know it.',
                          style: theme.textTheme.bodyMedium,
                        ),
                        const SizedBox(height: LgSpacing.s300),
                        Text(
                          'Paste it into your Shopify Partner Dashboard. We cannot do '
                          'that step for you — Shopify only lets the app\'s own owner '
                          'configure it.',
                          style: theme.textTheme.bodyMedium,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: LgSpacing.s400),
                  if (_error != null) ...[
                    LgCard(
                      title: 'Something went wrong',
                      child: Text(_error!, style: theme.textTheme.bodyMedium),
                    ),
                    const SizedBox(height: LgSpacing.s400),
                  ],
                  if (_mint == null)
                    LgCard(
                      title: 'Generate a URL',
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            'Shown once. We store only a fingerprint of it, so it '
                            'cannot be looked up later — if you lose it, generate '
                            'another.',
                            style: theme.textTheme.bodyMedium,
                          ),
                          const SizedBox(height: LgSpacing.s300),
                          FilledButton(
                            onPressed: _busy
                                ? null
                                : () => _mintToken(app.id, replacing: false),
                            child: Text(_busy ? 'Generating…' : 'Generate URL'),
                          ),
                        ],
                      ),
                    )
                  else
                    _MintedUrlCard(
                      mint: _mint!,
                      busy: _busy,
                      onReplace: () => _mintToken(app.id, replacing: true),
                    ),
                ],
              ),
            ),
    );
  }
}

class _MintedUrlCard extends StatelessWidget {
  final WebhookTokenMint mint;
  final bool busy;
  final VoidCallback onReplace;

  const _MintedUrlCard({
    required this.mint,
    required this.busy,
    required this.onReplace,
  });

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return LgCard(
      title: 'Your webhook URL',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SelectableText(
            mint.webhookUrl,
            style: theme.textTheme.bodyMedium?.copyWith(
              fontFamily: 'monospace',
            ),
          ),
          const SizedBox(height: LgSpacing.s300),
          Row(
            children: [
              FilledButton.icon(
                onPressed: () async {
                  await Clipboard.setData(ClipboardData(text: mint.webhookUrl));
                  if (!context.mounted) return;
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(content: Text('URL copied')),
                  );
                },
                icon: const Icon(Icons.copy, size: 16),
                label: const Text('Copy'),
              ),
              const SizedBox(width: LgSpacing.s300),
              TextButton(
                onPressed: busy ? null : onReplace,
                child: const Text('Generate a new one'),
              ),
            ],
          ),
          const SizedBox(height: LgSpacing.s300),
          // The server's own wording, not a paraphrase: it is the authority on
          // what it did, and a client-side restatement is one more thing to
          // drift (the lesson of F143 and F147).
          Text(mint.note, style: theme.textTheme.bodySmall),
        ],
      ),
    );
  }
}
