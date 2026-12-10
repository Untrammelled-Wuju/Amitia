import 'package:amitia_app/core/ui_runtime/mobile_host_runtime_registry.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_disposal.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_failure_boundary.dart';
import 'package:amitia_app/core/ui_runtime/route_surface_provider_host.dart';
import 'package:amitia_app/core/ui_runtime/routing/ui_surface_catalog.dart';
import 'package:amitia_app/core/ui_runtime/ui_page_provider_registry.dart';
import 'package:amitia_app/core/ui_runtime/ui_provider.dart';
import 'package:amitia_app/core/ui_runtime/ui_runtime_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('plugin character subroutes resolve through page providers', () {
    expect(
      capabilityForBuiltinRoute('/characters/c1/active-task'),
      UICapability.pageProvider,
    );
    expect(
      capabilityForBuiltinRoute('/characters/c1/life-rules'),
      UICapability.pageProvider,
    );
    expect(
      capabilityForBuiltinRoute('/characters/c1'),
      UICapability.characterDetail,
    );
  });

  test('character route identity is available to plugin providers', () {
    expect(
      providerRouteIdentity('/characters/c1/active-task'),
      <String, String>{'characterId': 'c1'},
    );
  });

  test('memory routes follow the root hub and detail hierarchy', () {
    expect(capabilityForBuiltinRoute('/memory-hub'), UICapability.memoryShell);
    expect(capabilityForBuiltinRoute('/memory'), UICapability.memoryDetail);
    expect(
      capabilityForBuiltinRoute('/memory/timeline'),
      UICapability.memoryDetail,
    );
    expect(canonicalUISurfaceId('/memory-hub'), 'surface.memory.hub');
    expect(canonicalUISurfaceId('/memory'), 'surface.memory.detail');
  });

  testWidgets('channel routes use the generic provider surface', (
    tester,
  ) async {
    registerMobileHostRuntime(
      'host.test.channel',
      (_) => const Text('provider channel content'),
    );
    final provider = UIProviderDefinition(
      providerId: 'channel-page-provider',
      extensionId: 'com.example/channel',
      capability: UICapability.pageProvider,
      mode: UIProviderMode.replace,
      priority: 100,
      platforms: const <String>[],
      entries: const {
        '*': UIProviderEntry(
          type: UIProviderEntryType.schemaRenderer,
          contributionId: 'channel-page',
        ),
      },
      permissions: const <String>[],
      placement: UIProviderPlacement.any,
      generation: 1,
      enabled: true,
      builtin: false,
      metadata: const {
        'routes': ['/channels/test'],
      },
    );
    final snapshot = UIProviderSnapshot(
      providers: [provider],
      slots: const [
        UISlotSnapshotEntry(
          slotId: 'provider.page.provider',
          contractVersion: 1,
          kind: 'single',
          layout: 'stack',
          fallbackPolicy: 'default',
          declarationEpoch: 1,
          scope: 'root',
          dynamicSlot: false,
          contributions: [
            UIContributionSnapshotEntry(
              contributionId: 'channel-page',
              extensionId: 'com.example/channel',
              moduleId: 'main',
              kind: 'schema_page',
              slotId: 'provider.page.provider',
              contractVersion: 1,
              entryType: 'host_native',
              runtimeId: 'host.test.channel',
              entryPath: 'builtin://com.example/channel/test',
              permissions: <String>[],
              dataContract: <String, dynamic>{},
              visibility: <String, dynamic>{},
              ordering: 100,
              priority: 100,
            ),
          ],
        ),
      ],
      profile: const UIProfile(
        profileId: 'default',
        name: 'Default',
        selections: <String, String>{},
      ),
      profileLayers: const <UIProfile>[],
      context: const UIProviderResolveContext(localRuntime: true),
      resolved: const <String, UIProviderDefinition>{},
      providerResolutions: const <String, UIProviderResolution>{
        'channel-page-provider': UIProviderResolution(
          providerId: 'channel-page-provider',
          capability: UICapability.pageProvider,
          compatible: true,
        ),
      },
      version: 1,
    );
    expect(
      UIPageProviderRegistry.resolve(
        snapshot,
        capability: UICapability.pageProvider,
        route: '/channels/test',
      )?.providerId,
      'channel-page-provider',
    );
    expect(
      snapshot
          .fallbackChain(
            UICapability.pageProvider,
            providerId: 'channel-page-provider',
          )
          .map((item) => item.providerId),
      contains('channel-page-provider'),
    );
    expect(
      snapshot.contributionById('channel-page')?.runtimeId,
      'host.test.channel',
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: RouteSurfaceProviderHost(
            route: '/channels/test',
            child: Text('fallback channel content'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('provider channel content'), findsOneWidget);
    expect(find.text('fallback channel content'), findsNothing);
  });

  testWidgets('数百个扩展中心插件只实例化当前路由', (tester) async {
    final builds = List<int>.filled(300, 0);
    for (var index = 0; index < builds.length; index += 1) {
      registerMobileHostRuntime('host.surface.$index', (_) {
        builds[index] += 1;
        return Text('surface content $index');
      });
    }
    final providers = List<UIProviderDefinition>.generate(300, (index) {
      return UIProviderDefinition(
        providerId: 'surface-provider-$index',
        extensionId: 'com.example/surface-$index',
        capability: UICapability.extensionPage,
        mode: UIProviderMode.replace,
        priority: 100,
        platforms: const <String>[],
        entries: <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'surface-page-$index',
          ),
        },
        permissions: const <String>[],
        placement: UIProviderPlacement.any,
        generation: 1,
        enabled: true,
        builtin: false,
        metadata: <String, dynamic>{
          'routes': [index == 7 ? '/extensions/plugin-7' : '/extensions/plugin-$index'],
        },
      );
    });
    final snapshot = _surfaceSnapshot(
      providers: providers,
      contributionRuntime: const <String, String>{'surface-page-7': 'host.surface.7'},
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: RouteSurfaceProviderHost(
            route: '/extensions/plugin-7',
            child: Text('native surface'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(builds[7], 1);
    expect(builds.where((count) => count > 0).length, 1);
    expect(find.text('surface content 7'), findsOneWidget);
    expect(find.text('native surface'), findsNothing);
  });

  testWidgets('故障元数据被隔离回原生页面并保留原始错误', (tester) async {
    MobilePageFailureJournal.clear();
    final providers = <UIProviderDefinition>[
      UIProviderDefinition(
        providerId: 'broken-surface',
        extensionId: 'com.example/broken',
        capability: UICapability.extensionPage,
        mode: UIProviderMode.replace,
        priority: 100,
        platforms: const <String>[],
        entries: const <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'broken-surface-page',
          ),
        },
        permissions: const <String>[],
        placement: UIProviderPlacement.any,
        generation: 1,
        enabled: true,
        builtin: false,
        metadata: const <String, dynamic>{'routes': 'not-a-list'},
      ),
    ];
    final snapshot = _surfaceSnapshot(providers: providers);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: RouteSurfaceProviderHost(
            route: '/extensions/faulty',
            child: Text('native surface'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('native surface'), findsOneWidget);
    expect(find.text('插件页面已回到原生页面'), findsOneWidget);
    final receipt = MobilePageFailureJournal.recent().last;
    expect(receipt.message, contains('List'));
    expect(receipt.digestValid, isTrue);
  });

  testWidgets('切换路由释放旧页面的订阅与计时器', (tester) async {
    var disposed = 0;
    final providers = <UIProviderDefinition>[
      _surfaceProvider('resource-surface-a', '/extensions/resources-a', 'resource-surface-a-page'),
      _surfaceProvider('resource-surface-b', '/extensions/resources-b', 'resource-surface-b-page'),
    ];
    final snapshot = _surfaceSnapshot(
      providers: providers,
      contributionRuntime: const <String, String>{
        'resource-surface-a-page': 'host.surface.resource-a',
        'resource-surface-b-page': 'host.surface.resource-b',
      },
    );
    registerMobileHostRuntime('host.surface.resource-a', (context) {
      return Builder(
        builder: (context) {
          final scope = RouteSurfaceResources.maybeOf(context);
          if (scope != null) {
            scope.registry.register(
              pageId: scope.pageKey,
              kind: PageResourceKind.subscription,
              label: 'surface-subscription',
              dispose: () => disposed += 1,
            );
            scope.registry.register(
              pageId: scope.pageKey,
              kind: PageResourceKind.timer,
              label: 'surface-timer',
              dispose: () => disposed += 1,
            );
          }
          return const Text('resource surface a');
        },
      );
    });
    registerMobileHostRuntime(
      'host.surface.resource-b',
      (_) => const Text('resource surface b'),
    );
    Widget hostFor(String route) {
      return ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: MaterialApp(
          home: RouteSurfaceProviderHost(
            route: route,
            child: const Text('native surface'),
          ),
        ),
      );
    }

    await tester.pumpWidget(hostFor('/extensions/resources-a'));
    await tester.pumpAndSettle();
    expect(find.text('resource surface a'), findsOneWidget);
    expect(disposed, 0);

    await tester.pumpWidget(hostFor('/extensions/resources-b'));
    await tester.pumpAndSettle();
    expect(find.text('resource surface b'), findsOneWidget);
    expect(disposed, 2);

    await tester.pumpWidget(hostFor('/extensions/resources-a'));
    await tester.pumpAndSettle();
    expect(disposed, 2);

    await tester.pumpWidget(const SizedBox.shrink());
    expect(disposed, 4);
  });
}

UIProviderDefinition _surfaceProvider(
  String id,
  String route,
  String contributionId,
) {
  return UIProviderDefinition(
    providerId: id,
    extensionId: 'com.example/$id',
    capability: UICapability.extensionPage,
    mode: UIProviderMode.replace,
    priority: 100,
    platforms: const <String>[],
    entries: <String, UIProviderEntry>{
      '*': UIProviderEntry(
        type: UIProviderEntryType.schemaRenderer,
        contributionId: contributionId,
      ),
    },
    permissions: const <String>[],
    placement: UIProviderPlacement.any,
    generation: 1,
    enabled: true,
    builtin: false,
    metadata: <String, dynamic>{'routes': [route]},
  );
}

UIProviderSnapshot _surfaceSnapshot({
  required List<UIProviderDefinition> providers,
  Map<String, String> contributionRuntime = const <String, String>{},
}) {
  return UIProviderSnapshot(
    providers: providers,
    slots: <UISlotSnapshotEntry>[
      UISlotSnapshotEntry(
        slotId: 'provider.page.provider',
        contractVersion: 1,
        kind: 'single',
        layout: 'stack',
        fallbackPolicy: 'default',
        declarationEpoch: 1,
        scope: 'root',
        dynamicSlot: false,
        contributions: <UIContributionSnapshotEntry>[
          for (final entry in contributionRuntime.entries)
            UIContributionSnapshotEntry(
              contributionId: entry.key,
              extensionId: 'com.example/surface',
              moduleId: 'main',
              kind: 'schema_page',
              slotId: 'provider.page.provider',
              contractVersion: 1,
              entryType: 'host_native',
              runtimeId: entry.value,
              entryPath: 'builtin://com.example/surface/${entry.key}',
              permissions: <String>[],
              dataContract: <String, dynamic>{},
              visibility: <String, dynamic>{},
              ordering: 100,
              priority: 100,
            ),
        ],
      ),
    ],
    profile: const UIProfile(
      profileId: 'default',
      name: 'Default',
      selections: <String, String>{},
    ),
    profileLayers: const <UIProfile>[],
    context: const UIProviderResolveContext(localRuntime: true),
    resolved: const <String, UIProviderDefinition>{},
    version: 1,
  );
}
