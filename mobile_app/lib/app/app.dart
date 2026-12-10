import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import '../core/app_update/app_update_providers.dart';
import '../core/app_update/app_update_models.dart';
import '../core/app_update/app_update_preferences.dart';
import '../core/app_update/app_update_prompt_sheet.dart';
import '../core/native_bridge/providers/native_bridge_relay_bootstrap_provider.dart';
import '../core/native_bridge/providers/device_timezone_bootstrap_provider.dart';
import '../core/runtime/runtime_bootstrap_provider.dart';
import '../core/runtime/runtime_bootstrap_phase.dart';
import '../core/runtime/runtime_bootstrap_snapshot.dart';
import '../core/runtime/runtime_bridge_provider.dart';
import '../core/runtime/backend/mobile_backend_providers.dart';
import '../core/runtime/backend/mobile_deployment_mode.dart';
import '../core/debug/debug_log_overlay.dart';
import '../core/debug/debug_runtime_bridge.dart';
import '../core/widgets/amitia_system_bars.dart';
import '../core/widgets/amitia_dialogs.dart';
import '../core/ui_runtime/ui_provider.dart';
import '../core/ui_runtime/ui_device_identity.dart';
import '../core/ui_runtime/ui_navigation_registry.dart';
import '../core/ui_runtime/ui_runtime_controller.dart';
import '../core/ui_runtime/mobile_navigation_target.dart';
import '../core/ui_runtime/mobile_ui_host_event_client.dart';
import '../core/ui_runtime/mobile_ui_host_command_host.dart';
import '../core/ui_runtime/mobile_ui_portal_host.dart';
import '../core/ui_runtime/mobile_ui_right_pane_host.dart';
import '../core/ui_runtime/mobile_ui_workspace_sidebar_host.dart';
import '../core/ui_runtime/mobile_style_runtime.dart';
import '../core/ui_runtime/ui_theme.dart';
import '../core/settings/appearance_preferences.dart';
import '../core/settings/background_preferences.dart';
import '../core/settings/ui_style_profile.dart';
import '../core/settings/ui_style_command_service.dart';
import '../core/settings/chat_permission_preferences.dart';
import '../core/services/providers.dart'
    show deviceNameReporterProvider, extensionServiceProvider;
import '../features/desktop_pet/runtime/desktop_pet_mobile_runtime.dart';
import '../features/extensions/presentation/widgets/mcp_interaction_guard.dart';
import 'theme/app_theme.dart';
import 'theme/app_motion.dart';
import 'theme/app_text_scaler.dart';
import 'theme/design_tokens.dart';
import 'theme/appearance_colors.dart';
import '../core/settings/custom_palette.dart';
import 'notification_runtime_bootstrap.dart';
import 'router.dart';

class AmitiaAppRoot extends ConsumerStatefulWidget {
  const AmitiaAppRoot({super.key});

  @override
  ConsumerState<AmitiaAppRoot> createState() => _AmitiaAppRootState();
}

class _AmitiaAppRootState extends ConsumerState<AmitiaAppRoot>
    with WidgetsBindingObserver {
  bool _bootstrapInitialized = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _initializeBootstrap();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) return;
    if (ref.read(mobileDeploymentConfigProvider).mode !=
        MobileDeploymentMode.cloud) {
      return;
    }
    unawaited(_reportDeviceName());
  }

  Future<void> _reportDeviceName() async {
    try {
      await ref.read(deviceNameReporterProvider).reportCurrentName();
    } catch (error, stackTrace) {
      print('[original-error] $error\n$stackTrace');
    }
  }

  Future<void> _initializeBootstrap() async {
    await ref.read(appearancePreferencesProvider.notifier).init();
    await ref.read(uiStylePatchProvider.notifier).init();
    try {
      await ref.read(backgroundPreferencesProvider.notifier).init();
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
    }
    await ref.read(chatPermissionPreferencesProvider.notifier).init();
    final deploymentNotifier = ref.read(
      mobileDeploymentConfigProvider.notifier,
    );
    await deploymentNotifier.init();

    final runtimeBootstrap = ref.read(runtimeBootstrapProvider);
    await runtimeBootstrap.initialize();
    final bootstrapSnapshot = await runtimeBootstrap.snapshots.first;

    final config = ref.read(mobileDeploymentConfigProvider);
    final lifecycle = ref.read(mobileBackendLifecycleProvider);
    final localBootstrapBlocked =
        config.mode == MobileDeploymentMode.local &&
        (bootstrapSnapshot.phase == RuntimeBootstrapPhase.installRequired ||
            bootstrapSnapshot.phase == RuntimeBootstrapPhase.failed ||
            bootstrapSnapshot.phase == RuntimeBootstrapPhase.unavailable);
    if (!localBootstrapBlocked) {
      await lifecycle.reconcile(config);
    }
    if (config.mode == MobileDeploymentMode.cloud) {
      await _reportDeviceName();
    }
    await ref.read(uiRuntimeProvider.notifier).ensureLoaded();

    if (mounted) {
      setState(() => _bootstrapInitialized = true);
      WidgetsBinding.instance.addPostFrameCallback((_) {
        Future<void>.delayed(const Duration(seconds: 1), () {
          if (mounted) {
            unawaited(_checkUpdateOnStartup());
          }
        });
      });
    }
  }

  Future<void> _checkUpdateOnStartup() async {
    try {
      final service = ref.read(appUpdateServiceProvider);
      final installed = await service.getInstalledInfo();
      final includeTest = await AppUpdatePreferences.loadIncludeTest(
        defaultValue: isAppPrereleaseVersion(installed.versionName),
      );
      final skippedVersionCode =
          await AppUpdatePreferences.loadSkippedVersionCode();
      final result = await service.check(
        includeTest: includeTest,
        installed: installed,
      );
      final update = result.available;
      if (!mounted || update == null) return;
      final mandatory = update.requiresVersion(result.installed.versionCode);
      if (!mandatory && update.versionCode == skippedVersionCode) return;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        unawaited(_showUpdatePrompt(update, result.installed));
      });
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      return;
    }
  }

  Future<void> _showUpdatePrompt(
    AppUpdateManifest update,
    InstalledAppInfo installed,
  ) async {
    if (!mounted) return;
    final hostContext = appNavigatorKey.currentState?.overlay?.context;
    if (hostContext == null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          unawaited(_showUpdatePrompt(update, installed));
        }
      });
      return;
    }
    final service = ref.read(appUpdateServiceProvider);
    final controller = AppUpdateDownloadController(
      service: service,
      update: update,
    );
    final mandatory = update.requiresVersion(installed.versionCode);
    final action = await showModalBottomSheet<String>(
      context: hostContext,
      isScrollControlled: true,
      useSafeArea: true,
      isDismissible: !mandatory,
      enableDrag: !mandatory,
      backgroundColor: Colors.transparent,
      barrierColor: Theme.of(hostContext).colorScheme.scrim,
      builder: (_) => AppUpdatePromptSheet(
        update: update,
        currentVersion: installed.versionName,
        controller: controller,
        mandatory: mandatory,
      ),
    );
    if (!mounted || !hostContext.mounted) {
      controller.dispose();
      return;
    }
    if (action == 'skip') {
      await AppUpdatePreferences.saveSkippedVersionCode(update.versionCode);
      controller.dispose();
      return;
    }
    if (action != 'downloaded' && !controller.downloading) {
      final errorMessage = controller.errorMessage;
      controller.dispose();
      if (errorMessage != null && mounted && hostContext.mounted) {
        await showAmitiaInfoDialog(
          hostContext,
          title: '更新失败',
          message: errorMessage,
          okLabel: '关闭',
        );
      }
      return;
    }
    final completed = controller.completed ? true : await controller.terminal;
    if (!mounted || !hostContext.mounted) {
      controller.dispose();
      return;
    }
    final downloadId = controller.downloadId;
    final errorMessage = controller.errorMessage;
    controller.dispose();
    if (!completed || downloadId == null) {
      if (!mounted || !hostContext.mounted) return;
      await showAmitiaInfoDialog(
        hostContext,
        title: '更新失败',
        message: errorMessage ?? '下载未完成，且未返回可用结果',
        okLabel: '关闭',
      );
      return;
    }
    if (!hostContext.mounted) return;
    final confirmed = await showAppUpdateReadyDialog(hostContext, update);
    if (confirmed != true || !mounted || !hostContext.mounted) return;
    try {
      await service.install(downloadId, update);
    } catch (error, stackTrace) {
      print('[original-error] $error\n$stackTrace');
      if (!mounted || !hostContext.mounted) return;
      await showAmitiaInfoDialog(
        hostContext,
        title: '安装启动失败',
        message: '$error',
        okLabel: '关闭',
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    ref.watch(debugRuntimeLogBridgeProvider);
    return _BootstrapGate(bootstrapInitialized: _bootstrapInitialized);
  }
}

class _BootstrapGate extends ConsumerWidget {
  final bool bootstrapInitialized;

  const _BootstrapGate({required this.bootstrapInitialized});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    debugPrint(
      '[diag] BootstrapGate initialized=$bootstrapInitialized '
      'deployment=${ref.watch(mobileDeploymentConfigProvider).mode.name}',
    );
    Widget content;
    if (!bootstrapInitialized) {
      content = const _BootstrapInitializingWidget();
    } else {
      final deployment = ref.watch(mobileDeploymentConfigProvider);

      if (deployment.mode == MobileDeploymentMode.cloud) {
        content = const AmitiaApp();
      } else {
        final bootstrapAsync = ref.watch(runtimeBootstrapSnapshotProvider);
        content = bootstrapAsync.when(
          data: (snapshot) => _buildAppForSnapshot(snapshot),
          loading: () => const _BootstrapInitializingWidget(),
          error: (_, __) => const _BootstrapErrorWidget(),
        );
      }
    }

    return Directionality(textDirection: TextDirection.ltr, child: content);
  }

  Widget _buildAppForSnapshot(RuntimeBootstrapSnapshot snapshot) {
    switch (snapshot.phase) {
      case RuntimeBootstrapPhase.ready:
      case RuntimeBootstrapPhase.stopped:
      case RuntimeBootstrapPhase.starting:
      case RuntimeBootstrapPhase.stopping:
        return const AmitiaApp();
      case RuntimeBootstrapPhase.installRequired:
        return const _BootstrapInstallRequiredWidget();
      case RuntimeBootstrapPhase.failed:
        return _BootstrapFailedWidget(message: snapshot.error?.message);
      case RuntimeBootstrapPhase.unavailable:
        return const _BootstrapUnavailableWidget();
      case RuntimeBootstrapPhase.initializing:
        return const _BootstrapInitializingWidget();
    }
  }
}

class _BootstrapInitializingWidget extends StatelessWidget {
  const _BootstrapInitializingWidget();

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      home: Stack(
        children: [
          const Scaffold(body: Center(child: CircularProgressIndicator())),
          if (debugLogOverlayEnabled) const DebugLogOverlay(),
        ],
      ),
    );
  }
}

class _BootstrapInstallRequiredWidget extends ConsumerStatefulWidget {
  const _BootstrapInstallRequiredWidget();

  @override
  ConsumerState<_BootstrapInstallRequiredWidget> createState() =>
      _BootstrapInstallRequiredWidgetState();
}

class _BootstrapInstallRequiredWidgetState
    extends ConsumerState<_BootstrapInstallRequiredWidget> {
  bool _installing = false;
  String? _errorMessage;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _installRuntime());
  }

  Future<void> _installRuntime() async {
    if (_installing) return;

    setState(() {
      _installing = true;
      _errorMessage = null;
    });

    try {
      final bridge = ref.read(runtimeBridgeProvider);
      final result = await bridge.reconcileEmbedded();
      if (!mounted) return;

      if (result.error != null) {
        setState(() => _errorMessage = result.error!.message);
      } else if (!result.accepted) {
        setState(() => _errorMessage = '安装命令未被接受');
      } else {
        final config = ref.read(mobileDeploymentConfigProvider);
        unawaited(ref.read(mobileBackendLifecycleProvider).reconcile(config));
      }
    } catch (e) {
      if (mounted) {
        setState(() => _errorMessage = '安装失败: $e');
      }
    } finally {
      if (mounted) {
        setState(() => _installing = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      home: Stack(
        children: [
          Scaffold(
            body: Center(
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  const Text('正在准备运行环境'),
                  const SizedBox(height: 16),
                  if (_installing)
                    const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  if (_errorMessage != null) ...[
                    const SizedBox(height: 16),
                    Text(
                      _errorMessage!,
                      style: TextStyle(
                        color: Theme.of(context).colorScheme.error,
                      ),
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 16),
                    ElevatedButton(
                      onPressed: _installRuntime,
                      child: const Text('重试'),
                    ),
                  ],
                ],
              ),
            ),
          ),
          if (debugLogOverlayEnabled) const DebugLogOverlay(),
        ],
      ),
    );
  }
}

class _BootstrapFailedWidget extends StatelessWidget {
  final String? message;

  const _BootstrapFailedWidget({this.message});

  @override
  Widget build(BuildContext context) {
    final detail = message?.trim();
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      home: Stack(
        children: [
          Scaffold(
            body: Center(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const Text('Runtime startup failed'),
                    if (detail != null && detail.isNotEmpty) ...[
                      const SizedBox(height: 12),
                      Text(detail, textAlign: TextAlign.center),
                    ],
                  ],
                ),
              ),
            ),
          ),
          if (debugLogOverlayEnabled) const DebugLogOverlay(),
        ],
      ),
    );
  }
}

class _BootstrapUnavailableWidget extends StatelessWidget {
  const _BootstrapUnavailableWidget();

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      home: Stack(
        children: [
          const Scaffold(body: Center(child: Text('Runtime unavailable'))),
          if (debugLogOverlayEnabled) const DebugLogOverlay(),
        ],
      ),
    );
  }
}

class _BootstrapErrorWidget extends StatelessWidget {
  const _BootstrapErrorWidget();

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      home: Stack(
        children: [
          const Scaffold(
            body: Center(child: Text('Failed to initialize runtime')),
          ),
          if (debugLogOverlayEnabled) const DebugLogOverlay(),
        ],
      ),
    );
  }
}

class AmitiaApp extends ConsumerWidget {
  const AmitiaApp({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    ref.watch(deviceTimezoneBootstrapProvider);
    ref.watch(nativeBridgeRelayBootstrapProvider);
    ref.watch(notificationCoordinatorProvider);
    ref.watch(desktopPetMobileRuntimeBootstrapProvider);
    ref.watch(mobileUIHostEventClientProvider);
    final appearance = ref.watch(appearancePreferencesProvider);
    final stylePatch = ref.watch(uiStylePatchProvider).patch;
    final styleDocument = ref.watch(amitiaStyleDocumentProvider);
    AppMotion.setAnimationsEnabled(
      appearance.dynamicEffect && !appearance.reduceAnimation,
    );
    final runtimeSnapshot = ref.watch(uiRuntimeProvider).valueOrNull;
    if (runtimeSnapshot == null) {
      Future.microtask(
        () => ref.read(uiRuntimeProvider.notifier).ensureLoaded(),
      );
    }
    final visualProviders = <UIProviderDefinition?>[
      runtimeSnapshot?.resolve(UICapability.theme),
      runtimeSnapshot?.resolve(UICapability.tokens),
      runtimeSnapshot?.resolve(UICapability.icons),
      runtimeSnapshot?.resolve(UICapability.components),
    ];
    final router = ref.watch(goRouterProvider);
    ThemeData applyVisualProviders(ThemeData theme) {
      var result = theme;
      for (final provider in visualProviders) {
        result = applyUIThemeProvider(result, provider);
      }
      return result;
    }

    ThemeData applyAppearance(ThemeData theme) {
      final colors = theme.extension<AmitiaColorTokens>();
      final layout =
          theme.extension<AmitiaLayoutTokens>() ?? const AmitiaLayoutTokens();
      if (colors == null) return theme;

      final userColors = resolveAppearanceColors(
        colors,
        theme.brightness,
        appearance,
      );
      final accent = userColors.accentPrimary;
      final accentSoft = userColors.accentSoft;

      final userLayout = switch (appearance.cornerStyleIndex) {
        0 => layout.copyWith(
          radiusExtraSmall: 6,
          radiusSmall: 8,
          radiusMedium: 12,
          radiusLarge: 16,
          radiusTag: 8,
        ),
        2 => layout.copyWith(
          radiusExtraSmall: 10,
          radiusSmall: 16,
          radiusMedium: 20,
          radiusLarge: 28,
          radiusTag: 14,
        ),
        _ => layout.copyWith(
          radiusExtraSmall: 8,
          radiusSmall: 12,
          radiusMedium: 16,
          radiusLarge: 22,
          radiusTag: 10,
        ),
      };
      DesignTokenRuntime.activateLayout(userLayout);
      final extensions =
          theme.extensions.values
              .where(
                (item) =>
                    item is! AmitiaColorTokens && item is! AmitiaLayoutTokens,
              )
              .toList(growable: true)
            ..add(userColors)
            ..add(userLayout);
      return theme.copyWith(
        colorScheme: theme.colorScheme.copyWith(
          primary: accent,
          primaryContainer: accentSoft,
          onPrimary: appearance.customPalette.enabled
              ? readableForeground(accent)
              : theme.colorScheme.onPrimary,
          secondary: userColors.accentSecondary,
          onSecondary: readableForeground(userColors.accentSecondary),
          secondaryContainer: Color.alphaBlend(
            userColors.accentSecondary.withValues(alpha: 0.14),
            colors.surfacePrimary,
          ),
          onSurface: userColors.textPrimary,
          onSurfaceVariant: userColors.textSecondary,
        ),
        textTheme: appearance.customPalette.enabled
            ? theme.textTheme.apply(
                bodyColor: userColors.textPrimary,
                displayColor: userColors.textPrimary,
              )
            : theme.textTheme,
        appBarTheme: appearance.customPalette.enabled
            ? theme.appBarTheme.copyWith(
                foregroundColor: userColors.textPrimary,
              )
            : theme.appBarTheme,
        inputDecorationTheme: appearance.customPalette.enabled
            ? theme.inputDecorationTheme.copyWith(
                hintStyle: theme.inputDecorationTheme.hintStyle?.copyWith(
                  color: userColors.textTertiary,
                ),
              )
            : theme.inputDecorationTheme,
        extensions: extensions,
      );
    }

    final lightTheme = applyUIStylePatch(
      applyAppearance(applyVisualProviders(AppTheme.lightTheme())),
      stylePatch,
    );
    final darkTheme = applyUIStylePatch(
      applyAppearance(applyVisualProviders(AppTheme.darkTheme())),
      stylePatch,
    );

    return MaterialApp.router(
      title: 'Amitia',
      debugShowCheckedModeBanner: false,
      theme: lightTheme,
      darkTheme: darkTheme,
      themeMode: appearance.themeMode,
      themeAnimationDuration:
          (!appearance.dynamicEffect || appearance.reduceAnimation)
          ? Duration.zero
          : const Duration(milliseconds: 200),
      routerConfig: router,
      builder: (context, child) {
        final media = MediaQuery.of(context);
        final adjustedMedia = media.copyWith(
          textScaler: AppTextScaler(media.textScaler, appearance.fontScale),
          disableAnimations:
              media.disableAnimations ||
              !appearance.dynamicEffect ||
              appearance.reduceAnimation,
        );
        return ListenableBuilder(
          listenable: router.routerDelegate,
          builder: (context, _) {
            final location =
                router.routerDelegate.currentConfiguration.fullPath;
            final scope = AmitiaStyleScopeData(
              platform: 'mobile',
              page: amitiaStylePageId(location),
            );
            ref.read(uiStyleCommandServiceProvider).setCurrentPage(scope.page);
            return AmitiaStyleScopeHost(
              scope: scope,
              child: AmitiaStyleDocumentHost(
                document: styleDocument,
                child: MediaQuery(
                  data: adjustedMedia,
                  child: AmitiaSystemBars(
                    child: MobileUIHostCommandHost(
                      router: router,
                      navigatorKey: appNavigatorKey,
                      extensionService: ref.read(extensionServiceProvider),
                      deviceIdResolver: () => UIDeviceIdentity().getOrCreate(),
                      hostAddressResolver: () async {
                        final client = ref.read(
                          mobileUIHostEventClientProvider,
                        );
                        return UIHostAddress(
                          hostClientId: client?.hostClientId ?? '',
                          hostSessionId: client?.hostSessionId ?? '',
                        );
                      },
                      styleRevisionResolver: () async =>
                          ref.read(amitiaStyleDocumentProvider).revision,
                      navigationItemsResolver: () async =>
                          UINavigationRegistry.resolve(
                            ref.read(effectiveUIRuntimeSnapshotProvider),
                          ),
                      child: Stack(
                        children: [
                          if (child case final Widget currentChild)
                            currentChild,
                          MobileUIPortalHost(
                            context: <String, dynamic>{
                              'route': location,
                              'platform': 'mobile',
                              'host': 'mobile',
                            },
                            actions:
                                <String, FutureOr<dynamic> Function(dynamic)>{
                                  'navigate': (input) {
                                    final value = input is Map
                                        ? input['target'] ?? input['route']
                                        : input;
                                    final target =
                                        value?.toString().trim() ?? '';
                                    if (target.isEmpty) {
                                      throw StateError(
                                        'portal navigate target is required',
                                      );
                                    }
                                    router.go(target);
                                    return <String, dynamic>{
                                      'ok': true,
                                      'target': target,
                                    };
                                  },
                                },
                          ),
                          const MobileUIWorkspaceSidebarHost(
                            context: <String, dynamic>{
                              'platform': 'mobile',
                              'host': 'mobile',
                            },
                          ),
                          const MobileUIRightPaneHost(
                            context: <String, dynamic>{
                              'platform': 'mobile',
                              'host': 'mobile',
                            },
                          ),
                          const McpInteractionGuard(),
                          if (debugLogOverlayEnabled) const DebugLogOverlay(),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            );
          },
        );
      },
    );
  }
}
