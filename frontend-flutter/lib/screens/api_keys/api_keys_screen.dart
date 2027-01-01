import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';
import '../../core/utils/apps_gate.dart';
import '../../models/api_key_model.dart';
import '../../providers/api_key_provider.dart';
import '../../providers/apps_provider.dart';
import '../../providers/organization_provider.dart';
import '../../theme/app_colors.dart';
import '../../theme/app_spacing.dart';
import '../../widgets/lg_badge.dart';
import '../../widgets/lg_card.dart';
import '../../widgets/lg_confirmation_dialog.dart';
import '../../widgets/lg_empty_state.dart';
import '../../widgets/lg_page.dart';

/// The API Keys page, talking to the real server.
///
/// Three things this page used to render that were not real (F18): a
/// permissions picker the API has no concept of, a REVOKED badge for a state the
/// API never returns (revoking deletes the key), and a copy button that minted a
/// fresh string every time it was pressed. All three are gone — the secret is
/// shown once, at creation, because that is the only time the server sends it.
class ApiKeysScreen extends StatefulWidget {
  const ApiKeysScreen({super.key});

  @override
  State<ApiKeysScreen> createState() => _ApiKeysScreenState();
}

class _ApiKeysScreenState extends State<ApiKeysScreen> {
  @override
  void initState() {
    super.initState();
    // The list used to be a const seeded from mock data, so it needed no load.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) context.read<ApiKeyProvider>().load();
    });
  }

  @override
  Widget build(BuildContext context) {
    final appsProvider = context.watch<AppsProvider>();
    final hasApps = appsProvider.apps.isNotEmpty;

    final orgProvider = context.watch<OrganizationProvider>();
    final appsGate =
        appsOutageOrLoadingGate(appsProvider, orgProvider, onRetry: appsProvider.loadApps);
    if (appsGate != null) {
      return LgPage(title: 'API Keys', child: appsGate);
    }

    if (!hasApps) {
      return LgPage(
        title: 'API Keys',
        child: LgEmptyState(
          icon: Icons.key,
          heading: 'No API keys yet',
          description: 'Connect your Shopify app to manage API keys.',
          actionLabel: 'Go to Apps',
          onAction: () => context.go('/apps'),
        ),
      );
    }

    final provider = context.watch<ApiKeyProvider>();
    final keys = provider.keys;
    final dateFmt = DateFormat('MMM d, y');
    final theme = Theme.of(context);

    // Show the one-time secret as soon as it arrives, and only once.
    final secret = provider.newlyCreatedSecret;
    if (secret != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _showSecretOnce(context, provider, secret);
      });
    }

    return LgPage(
      title: 'API Keys',
      subtitle: provider.isLoading
          ? 'Loading…'
          : '${keys.length} active ${keys.length == 1 ? 'key' : 'keys'}',
      primaryAction: LgPageAction(
        label: 'Create API Key',
        onPressed: () => _showCreateDialog(context, provider),
        isPrimary: true,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (provider.error != null) ...[
            LgCard(
              child: Row(
                children: [
                  Icon(Icons.error_outline, color: LgColors.critical, size: 20),
                  const SizedBox(width: LgSpacing.s300),
                  Expanded(
                    child: Text(provider.error!,
                        style: TextStyle(color: LgColors.critical)),
                  ),
                  TextButton(
                    onPressed: provider.load,
                    child: const Text('Retry'),
                  ),
                ],
              ),
            ),
            const SizedBox(height: LgSpacing.s300),
          ],
          if (!provider.isLoading && provider.error == null && keys.isEmpty)
            LgEmptyState(
              icon: Icons.key,
              heading: 'No API keys',
              description:
                  'Create a key to read your revenue data from the LedgerGuard API.',
            ),
          ...keys.map((key) {
            return Padding(
              padding: const EdgeInsets.only(bottom: LgSpacing.s300),
              child: LgCard(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child:
                              Text(key.name, style: theme.textTheme.titleSmall),
                        ),
                        // Every key the API returns is active — revoking removes
                        // it — so there is no second state to render.
                        const LgBadge(label: 'ACTIVE', tone: BadgeTone.success),
                      ],
                    ),
                    const SizedBox(height: LgSpacing.s200),
                    Text(
                      key.keyPrefix,
                      style: TextStyle(
                        fontSize: 13,
                        fontFamily: 'monospace',
                        color: LgColors.textSecondary,
                      ),
                    ),
                    const SizedBox(height: LgSpacing.s200),
                    Row(
                      children: [
                        Text(
                          'Created ${dateFmt.format(key.createdAt)}',
                          style: TextStyle(
                              fontSize: 12, color: LgColors.textSecondary),
                        ),
                        const SizedBox(width: LgSpacing.s400),
                        Text(
                          key.lastUsedAt != null
                              ? 'Last used ${dateFmt.format(key.lastUsedAt!)}'
                              : 'Never used',
                          style: TextStyle(
                              fontSize: 12, color: LgColors.textSecondary),
                        ),
                        const Spacer(),
                        TextButton.icon(
                          onPressed: () => _confirmRevoke(context, provider, key),
                          icon: const Icon(Icons.block, size: 16),
                          label: const Text('Revoke'),
                          style: TextButton.styleFrom(
                              foregroundColor: LgColors.critical),
                        ),
                      ],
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

  /// The secret exists only in this response. Say so, rather than letting
  /// someone assume they can come back for it.
  void _showSecretOnce(
      BuildContext context, ApiKeyProvider provider, String secret) {
    showDialog(
      context: context,
      barrierDismissible: false,
      builder: (ctx) => AlertDialog(
        title: const Text('Copy your API key now'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'This is the only time the full key is shown. '
              'It cannot be retrieved again — if you lose it, revoke this key '
              'and create another.',
            ),
            const SizedBox(height: LgSpacing.s400),
            SelectableText(
              secret,
              style: const TextStyle(fontFamily: 'monospace', fontSize: 13),
            ),
          ],
        ),
        actions: [
          TextButton.icon(
            onPressed: () => Clipboard.setData(ClipboardData(text: secret)),
            icon: const Icon(Icons.copy, size: 16),
            label: const Text('Copy'),
          ),
          FilledButton(
            onPressed: () {
              provider.clearNewlyCreatedSecret();
              Navigator.of(ctx).pop();
            },
            child: const Text('Done'),
          ),
        ],
      ),
    );
  }

  void _confirmRevoke(
      BuildContext context, ApiKeyProvider provider, ApiKey key) {
    showDialog(
      context: context,
      builder: (ctx) => LgConfirmationDialog(
        title: 'Revoke API Key',
        message:
            'Revoke "${key.name}"? Anything using it will stop working immediately, and this cannot be undone.',
        confirmLabel: 'Revoke',
        destructive: true,
        onConfirm: () => provider.revokeKey(key.id),
      ),
    );
  }

  void _showCreateDialog(BuildContext context, ApiKeyProvider provider) {
    final nameController = TextEditingController();

    showDialog(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Create API Key'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            TextField(
              controller: nameController,
              autofocus: true,
              decoration: const InputDecoration(
                labelText: 'Key Name',
                hintText: 'e.g. Production Key',
              ),
            ),
            const SizedBox(height: LgSpacing.s300),
            // No permissions picker: the API has no per-key permissions, and
            // offering the choice implied a scoping that did not exist.
            Text(
              'Keys are read-only and can access all of your apps.',
              style: TextStyle(fontSize: 12, color: LgColors.textSecondary),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () {
              final name = nameController.text.trim();
              if (name.isEmpty) return;
              Navigator.of(ctx).pop();
              provider.createKey(name);
            },
            child: const Text('Create'),
          ),
        ],
      ),
    );
  }
}
