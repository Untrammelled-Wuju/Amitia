import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'ui_provider.dart';
import 'ui_runtime_controller.dart';
import 'mobile_host_runtime_registry.dart';
import 'mobile_ui_host_actions.dart';
import 'mobile_page_failure_boundary.dart';
import 'renderers/schema_provider_host.dart';
import 'renderers/sandbox_web_provider_host.dart';
import 'renderers/mobile_web_runtime_provider_host.dart';
import 'renderers/external_web_ui_provider_host.dart';
import '../../app/theme/design_tokens.dart';
import '../../app/theme/app_text_scaler.dart';
import '../widgets/amitia_visual_scope.dart';

class UIProviderHost extends ConsumerStatefulWidget {
  const UIProviderHost({
    super.key,
    required this.capability,
    required this.fallback,
    this.providerId,
    this.context = const {},
    this.actions = const {},
  });
  final String capability;
  final String? providerId;
  final Widget fallback;
  final Map<String, dynamic> context;
  final Map<String, FutureOr<dynamic> Function(dynamic input)> actions;
  @override
  ConsumerState<UIProviderHost> createState() => _UIProviderHostState();
}

class _UIProviderHostState extends ConsumerState<UIProviderHost> {
  int _fallbackIndex = 0;
  static final Set<String> _diagnosticSelections = <String>{};

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) ref.read(uiRuntimeProvider.notifier).ensureLoaded();
    });
  }

  @override
  void didUpdateWidget(covariant UIProviderHost oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.capability != widget.capability ||
        oldWidget.providerId != widget.providerId) {
      _fallbackIndex = 0;
    }
  }

  void _advanceFallback(Object error) {
    MobilePageFailureJournal.record(
      MobilePageFailureReceipt.capture(
        pageKey: 'provider:${widget.providerId ?? widget.capability}',
        capability: widget.capability,
        providerId: widget.providerId ?? '',
        phase: MobilePageFailurePhase.runtime,
        error: error,
        stack: StackTrace.current,
      ),
    );
    final snapshot = ref.read(effectiveUIRuntimeSnapshotProvider);
    final chain =
        snapshot?.fallbackChain(
          widget.capability,
          providerId: widget.providerId,
        ) ??
        const <UIProviderDefinition>[];
    if (!mounted) return;
    setState(() {
      _fallbackIndex = _fallbackIndex + 1 < chain.length
          ? _fallbackIndex + 1
          : chain.length;
    });
  }

  Widget _externalRenderer(
    UIProviderDefinition provider,
    UIProviderEntry entry,
    Map<String, dynamic> renderContext,
    UIContributionSnapshotEntry? contribution,
    Map<String, FutureOr<dynamic> Function(dynamic)> actions,
  ) {
    final hostRuntime = resolveMobileHostRuntime(contribution?.runtimeId ?? '');
    if (hostRuntime != null) {
      return hostRuntime(renderContext);
    }
    switch (entry.type) {
      case UIProviderEntryType.schemaRenderer:
        return SchemaProviderHost(
          provider: provider,
          entry: entry,
          context: renderContext,
          actions: actions,
          onFailure: _advanceFallback,
        );
      case UIProviderEntryType.webRestricted:
      case UIProviderEntryType.webIsolated:
        return SandboxWebProviderHost(
          provider: provider,
          entry: entry,
          context: renderContext,
          actions: actions,
          onFailure: _advanceFallback,
        );
      case UIProviderEntryType.mobileWebRuntime:
        return MobileWebRuntimeProviderHost(
          provider: provider,
          entry: entry,
          context: renderContext,
          actions: actions,
          onFailure: _advanceFallback,
        );
      case UIProviderEntryType.externalWebUi:
        return ExternalWebUIProviderHost(
          provider: provider,
          entry: entry,
          context: renderContext,
          fallback: widget.fallback,
        );
      case UIProviderEntryType.webModule:
        // Flutter release builds are AOT; downloadable Dart/native modules
        // cannot be loaded dynamically. Cross-platform providers must ship a
        // schema_renderer or sandbox-web entry for mobile.
        return widget.fallback;
      case UIProviderEntryType.builtinNative:
      case UIProviderEntryType.declarative:
      case UIProviderEntryType.unknown:
        return widget.fallback;
    }
  }

  @override
  Widget build(BuildContext context) {
    final surface = _buildSurface(context);
    if (widget.capability != UICapability.conversationComposer) return surface;
    final theme = Theme.of(context);
    final typography = context.uiTypography;
    const readable = AmitiaTypographyTokens.readable();
    const compact = AmitiaTypographyTokens();
    double original(double value, double next, double previous) =>
        value == next ? previous : value;
    final preserved = typography.copyWith(
      pageTitleSize: original(
        typography.pageTitleSize,
        readable.pageTitleSize,
        compact.pageTitleSize,
      ),
      pageLargeTitleSize: original(
        typography.pageLargeTitleSize,
        readable.pageLargeTitleSize,
        compact.pageLargeTitleSize,
      ),
      sectionTitleSize: original(
        typography.sectionTitleSize,
        readable.sectionTitleSize,
        compact.sectionTitleSize,
      ),
      cardTitleSize: original(
        typography.cardTitleSize,
        readable.cardTitleSize,
        compact.cardTitleSize,
      ),
      bodySize: original(
        typography.bodySize,
        readable.bodySize,
        compact.bodySize,
      ),
      bodySmallSize: original(
        typography.bodySmallSize,
        readable.bodySmallSize,
        compact.bodySmallSize,
      ),
      captionSize: original(
        typography.captionSize,
        readable.captionSize,
        compact.captionSize,
      ),
      labelSize: original(
        typography.labelSize,
        readable.labelSize,
        compact.labelSize,
      ),
      statusLabelSize: original(
        typography.statusLabelSize,
        readable.statusLabelSize,
        compact.statusLabelSize,
      ),
      buttonSize: original(
        typography.buttonSize,
        readable.buttonSize,
        compact.buttonSize,
      ),
    );
    return AmitiaVisualScope(
      preserveComposer: true,
      child: Theme(
        data: theme.copyWith(
          extensions: [
            for (final extension in theme.extensions.values)
              if (extension is! AmitiaTypographyTokens) extension,
            preserved,
          ],
        ),
        child: MediaQuery(
          data: MediaQuery.of(context).copyWith(
            textScaler: MediaQuery.textScalerOf(context) is AppTextScaler
                ? (MediaQuery.textScalerOf(context) as AppTextScaler).composer
                : MediaQuery.textScalerOf(context),
          ),
          child: surface,
        ),
      ),
    );
  }

  Widget _buildSurface(BuildContext context) {
    final snapshot = ref.watch(effectiveUIRuntimeSnapshotProvider);
    final chain =
        snapshot?.fallbackChain(
          widget.capability,
          providerId: widget.providerId,
        ) ??
        const <UIProviderDefinition>[];
    if (chain.isEmpty) return widget.fallback;
    if (_fallbackIndex >= chain.length) return widget.fallback;
    final index = _fallbackIndex.clamp(0, chain.length - 1).toInt();
    final provider = chain[index];
    if (_diagnosticSelections.add(
      '${widget.capability}:${provider.providerId}:$index',
    )) {
      debugPrint(
        '[diag] UIHost ${widget.capability} provider=${provider.providerId} '
        'mode=${provider.mode.name} builtin=${provider.builtin} '
        'enabled=${provider.enabled} entry=${provider.entryFor(currentUIPlatform())?.type.name}',
      );
    }
    if (provider.builtin || !provider.enabled) return widget.fallback;
    final entry = provider.entryFor(currentUIPlatform());
    if (entry == null ||
        entry.type == UIProviderEntryType.builtinNative ||
        entry.type == UIProviderEntryType.declarative) {
      return widget.fallback;
    }
    final renderContext = <String, dynamic>{
      'capability': widget.capability,
      'providerId': provider.providerId,
      'providerMode': provider.mode.name,
      'platform': currentUIPlatform(),
      ...widget.context,
    };
    final contribution = snapshot?.contributionById(entry.contributionId ?? '');
    final actions = buildMobileUIHostActions(
      context: context,
      ref: ref,
      actions: widget.actions,
    );
    final external = _externalRenderer(
      provider,
      entry,
      renderContext,
      contribution,
      actions,
    );

    switch (provider.mode) {
      case UIProviderMode.replace:
        return external;
      case UIProviderMode.augment:
        return Stack(
          fit: StackFit.passthrough,
          children: [widget.fallback, external],
        );
      case UIProviderMode.compose:
        // Schema/Web providers cannot host an arbitrary native Widget subtree.
        // Keep the built-in surface as the composition base and layer the
        // provider on top. Trusted native providers remain compile-time built-ins.
        return Stack(
          fit: StackFit.passthrough,
          children: [widget.fallback, external],
        );
    }
  }
}
