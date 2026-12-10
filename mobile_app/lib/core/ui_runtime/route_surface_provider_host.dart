import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../errors/original_error.dart';
import 'mobile_page_disposal.dart';
import 'mobile_page_failure_boundary.dart';
import 'routing/ui_surface_catalog.dart';
import 'ui_page_provider_registry.dart';
import 'ui_provider.dart';
import 'ui_provider_host.dart';
import 'ui_runtime_controller.dart';

String? capabilityForBuiltinRoute(String route) {
  if (route == '/chat') return null; // Conversation runtime has its own host.
  if (route == '/characters') return UICapability.characterShell;
  if (route.startsWith('/characters/') &&
      (route.endsWith('/life-rules') ||
          route.endsWith('/active-task') ||
          route.endsWith('/proactive'))) {
    return UICapability.pageProvider;
  }
  if (route.startsWith('/characters/')) return UICapability.characterDetail;
  if (route == '/memory-hub') {
    return UICapability.memoryShell;
  }
  if (route == '/memory' || route.startsWith('/memory/')) {
    return UICapability.memoryDetail;
  }
  if (route == '/settings/ui-providers') return null;
  if (route == '/settings') return UICapability.settingsShell;
  if (route.startsWith('/settings/')) return UICapability.settingsSection;
  if (route == '/extensions') return UICapability.extensionCenter;
  if (route.startsWith('/extensions/') ||
      route.startsWith('/extension/page/')) {
    return UICapability.extensionPage;
  }
  return UICapability.pageProvider;
}

/// Resource ledger scope for one route surface. Plugin pages register their
/// subscriptions, timers and caches here; changing route or disposing the host
/// releases exactly those resources.
class RouteSurfaceResources extends InheritedWidget {
  const RouteSurfaceResources({
    super.key,
    required this.registry,
    required this.pageKey,
    required super.child,
  });

  final PageDisposalRegistry registry;
  final String pageKey;

  static RouteSurfaceResources? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<RouteSurfaceResources>();

  @override
  bool updateShouldNotify(RouteSurfaceResources oldWidget) =>
      registry != oldWidget.registry || pageKey != oldWidget.pageKey;
}

/// Provider boundary applied to every built-in business route. Route-targeted
/// providers can replace one page, a route family, or an entire surface class
/// without adding a static GoRoute to the core router.
class RouteSurfaceProviderHost extends ConsumerStatefulWidget {
  const RouteSurfaceProviderHost({
    super.key,
    required this.route,
    required this.child,
  });

  final String route;
  final Widget child;

  @override
  ConsumerState<RouteSurfaceProviderHost> createState() =>
      _RouteSurfaceProviderHostState();
}

class _RouteSurfaceProviderHostState
    extends ConsumerState<RouteSurfaceProviderHost> {
  final PageDisposalRegistry _registry = PageDisposalRegistry();

  String get _pageKey => 'route-surface:${widget.route}';

  void _disposePage(String pageKey) {
    try {
      _registry.disposePage(pageKey);
    } on PageDisposalException catch (error) {
      reportOriginalError(error, StackTrace.current, source: 'route-surface-host');
    }
  }

  @override
  void didUpdateWidget(covariant RouteSurfaceProviderHost oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.route == widget.route) return;
    _disposePage('route-surface:${oldWidget.route}');
  }

  @override
  void dispose() {
    _disposePage(_pageKey);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MobilePageFailureBoundary(
      key: ValueKey<String>(_pageKey),
      pageKey: _pageKey,
      route: widget.route,
      builder: (context) {
        final capability = capabilityForBuiltinRoute(widget.route);
        if (capability == null) return widget.child;
        final snapshot = ref.watch(effectiveUIRuntimeSnapshotProvider);
        final selected = UIPageProviderRegistry.resolve(
          snapshot,
          capability: capability,
          route: widget.route,
        );
        if (selected == null) return widget.child;
        return RouteSurfaceResources(
          registry: _registry,
          pageKey: _pageKey,
          child: UIProviderHost(
            capability: capability,
            providerId: selected.providerId,
            context: <String, dynamic>{
              'route': widget.route,
              'pathParameters': providerRoutePathParameters(widget.route),
              'surface': capability,
              'surfaceId': canonicalUISurfaceId(widget.route),
              ...providerRouteIdentity(widget.route),
            },
            fallback: widget.child,
          ),
        );
      },
      nativeBuilder: (_) => widget.child,
    );
  }
}

Map<String, String> providerRoutePathParameters(String route) {
  final segments = Uri.tryParse(route)?.pathSegments ?? const <String>[];
  if (segments.length >= 3 && segments.first == 'characters') {
    return <String, String>{'id': segments[1]};
  }
  return const <String, String>{};
}

Map<String, String> providerRouteIdentity(String route) {
  final parameters = providerRoutePathParameters(route);
  final characterId = (parameters['characterId'] ?? parameters['id'] ?? '')
      .trim();
  final conversationId = (parameters['conversationId'] ?? '').trim();
  return <String, String>{
    if (characterId.isNotEmpty) 'characterId': characterId,
    if (conversationId.isNotEmpty) 'conversationId': conversationId,
  };
}
