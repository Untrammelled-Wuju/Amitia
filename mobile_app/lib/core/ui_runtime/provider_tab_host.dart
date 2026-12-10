import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../errors/original_error.dart';
import 'mobile_page_disposal.dart';
import 'mobile_page_failure_boundary.dart';
import 'ui_page_provider_registry.dart';
import 'ui_provider.dart';
import 'ui_provider_host.dart';
import 'ui_runtime_controller.dart';

/// Metadata-only description of the provider selected for one tab route.
/// Resolving metadata never builds the page; [UIProviderHost] materializes the
/// provider entry lazily, so hundreds of installed plugins stay uninstantiated.
class ProviderTabMetadata {
  const ProviderTabMetadata({
    required this.routePath,
    required this.providerId,
    required this.extensionId,
    required this.capability,
  });

  final String routePath;
  final String providerId;
  final String extensionId;
  final String capability;
}

ProviderTabMetadata? resolveProviderTabMetadata(
  UIProviderSnapshot? snapshot, {
  required String routePath,
}) {
  if (snapshot == null) return null;
  final provider = UIPageProviderRegistry.resolve(
    snapshot,
    capability: UICapability.pageProvider,
    route: routePath,
  );
  if (provider == null) return null;
  return ProviderTabMetadata(
    routePath: routePath,
    providerId: provider.providerId,
    extensionId: provider.extensionId,
    capability: UICapability.pageProvider,
  );
}

/// Resource ledger scope for the currently displayed tab page. Plugin-owned
/// subscriptions, timers and caches register here so leaving the tab releases
/// exactly those resources.
class ProviderTabResources extends InheritedWidget {
  const ProviderTabResources({
    super.key,
    required this.registry,
    required this.pageKey,
    required super.child,
  });

  final PageDisposalRegistry registry;
  final String pageKey;

  static ProviderTabResources? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<ProviderTabResources>();

  @override
  bool updateShouldNotify(ProviderTabResources oldWidget) =>
      registry != oldWidget.registry || pageKey != oldWidget.pageKey;
}

class ProviderTabHost extends ConsumerStatefulWidget {
  const ProviderTabHost({
    super.key,
    required this.routePath,
    required this.fallback,
  });

  final String routePath;
  final Widget fallback;

  @override
  ConsumerState<ProviderTabHost> createState() => _ProviderTabHostState();
}

class _ProviderTabHostState extends ConsumerState<ProviderTabHost> {
  final PageDisposalRegistry _registry = PageDisposalRegistry();

  String get _pageKey => 'provider-tab:${widget.routePath}';

  void _disposePage(String pageKey) {
    try {
      _registry.disposePage(pageKey);
    } on PageDisposalException catch (error) {
      reportOriginalError(error, StackTrace.current, source: 'provider-tab-host');
    }
  }

  @override
  void didUpdateWidget(covariant ProviderTabHost oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.routePath == widget.routePath) return;
    _disposePage('provider-tab:${oldWidget.routePath}');
  }

  @override
  void dispose() {
    _disposePage(_pageKey);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final snapshot = ref.watch(effectiveUIRuntimeSnapshotProvider);
    return MobilePageFailureBoundary(
      key: ValueKey<String>(_pageKey),
      pageKey: _pageKey,
      route: widget.routePath,
      builder: (context) {
        final metadata = resolveProviderTabMetadata(
          snapshot,
          routePath: widget.routePath,
        );
        if (metadata == null) return widget.fallback;
        return ProviderTabResources(
          registry: _registry,
          pageKey: _pageKey,
          child: UIProviderHost(
            capability: metadata.capability,
            providerId: metadata.providerId,
            context: {'route': widget.routePath, 'shellRoute': widget.routePath},
            fallback: widget.fallback,
          ),
        );
      },
      nativeBuilder: (_) => widget.fallback,
    );
  }
}
