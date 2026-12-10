import 'package:amitia_app/core/ui_runtime/mobile_host_runtime_registry.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_disposal.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_failure_boundary.dart';
import 'package:amitia_app/core/ui_runtime/provider_tab_host.dart';
import 'package:amitia_app/core/ui_runtime/ui_provider.dart';
import 'package:amitia_app/core/ui_runtime/ui_runtime_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

UIProviderDefinition _provider({
  required String id,
  required String capability,
  required Map<String, dynamic> metadata,
  required Map<String, UIProviderEntry> entries,
}) {
  return UIProviderDefinition(
    providerId: id,
    extensionId: 'com.example/shell-page',
    capability: capability,
    mode: UIProviderMode.replace,
    priority: 100,
    platforms: const <String>[],
    entries: entries,
    permissions: const <String>[],
    placement: UIProviderPlacement.any,
    generation: 1,
    enabled: true,
    builtin: false,
    metadata: metadata,
  );
}

void main() {
  testWidgets('shell tab content comes from the route-selected provider', (
    tester,
  ) async {
    registerMobileHostRuntime(
      'host.test.shell-tab',
      (_) => const Text('provider shell content'),
    );
    final snapshot = UIProviderSnapshot(
      providers: [
        _provider(
          id: 'shell-page-provider',
          capability: UICapability.pageProvider,
          metadata: const {
            'routes': ['/tasks'],
          },
          entries: const {
            'mobile': UIProviderEntry(
              type: UIProviderEntryType.schemaRenderer,
              contributionId: 'shell-tab-page',
            ),
          },
        ),
      ],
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
              contributionId: 'shell-tab-page',
              extensionId: 'com.example/shell-page',
              moduleId: 'main',
              kind: 'schema_page',
              slotId: 'provider.page.provider',
              contractVersion: 1,
              entryType: 'host_native',
              runtimeId: 'host.test.shell-tab',
              entryPath: 'builtin://com.example/shell-page/tasks',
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
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: ProviderTabHost(
            routePath: '/tasks',
            fallback: Text('fallback shell content'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('provider shell content'), findsOneWidget);
    expect(find.text('fallback shell content'), findsNothing);
    expect(find.text('页面插件不可用'), findsNothing);
  });

  testWidgets('数百个已注册插件只实例化当前路由的页面', (tester) async {
    final builds = List<int>.filled(300, 0);
    for (var index = 0; index < builds.length; index += 1) {
      registerMobileHostRuntime('host.bench.$index', (_) {
        builds[index] += 1;
        return Text('bench content $index');
      });
    }
    final providers = List<UIProviderDefinition>.generate(300, (index) {
      return _provider(
        id: 'bench-provider-$index',
        capability: UICapability.pageProvider,
        metadata: <String, dynamic>{
          'routes': [index == 7 ? '/tasks' : '/bench/$index'],
        },
        entries: <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'bench-page-$index',
          ),
        },
      );
    });
    final snapshot = _benchSnapshot(
      providers: providers,
      contributionRuntime: const <String, String>{'bench-page-7': 'host.bench.7'},
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: ProviderTabHost(
            routePath: '/tasks',
            fallback: Text('fallback shell content'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(builds[7], 1);
    expect(builds.where((count) => count > 0).length, 1);
    expect(find.text('bench content 7'), findsOneWidget);
    expect(find.text('fallback shell content'), findsNothing);
  });

  testWidgets('故障元数据被隔离回原生 fallback 并保留原始错误', (tester) async {
    MobilePageFailureJournal.clear();
    final providers = <UIProviderDefinition>[
      _provider(
        id: 'broken-provider',
        capability: UICapability.pageProvider,
        // Malformed selector crashes provider resolution synchronously while
        // building this surface; only this page may fall back.
        metadata: const <String, dynamic>{'routes': 'not-a-list'},
        entries: const <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'broken-page',
          ),
        },
      ),
    ];
    final snapshot = _benchSnapshot(
      providers: providers,
      contributionRuntime: const <String, String>{'broken-page': 'host.test.broken'},
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: const MaterialApp(
          home: ProviderTabHost(
            routePath: '/faulty',
            fallback: Text('fallback shell content'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('fallback shell content'), findsOneWidget);
    expect(find.text('插件页面已回到原生页面'), findsOneWidget);
    final receipt = MobilePageFailureJournal.recent().last;
    expect(receipt.message, contains('List'));
    expect(receipt.digestValid, isTrue);
  });

  testWidgets('切换与退出标签页释放订阅和计时器', (tester) async {
    var disposed = 0;
    final providers = <UIProviderDefinition>[
      _provider(
        id: 'resource-a',
        capability: UICapability.pageProvider,
        metadata: const <String, dynamic>{'routes': ['/resources-a']},
        entries: const <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'resource-a-page',
          ),
        },
      ),
      _provider(
        id: 'resource-b',
        capability: UICapability.pageProvider,
        metadata: const <String, dynamic>{'routes': ['/resources-b']},
        entries: const <String, UIProviderEntry>{
          '*': UIProviderEntry(
            type: UIProviderEntryType.schemaRenderer,
            contributionId: 'resource-b-page',
          ),
        },
      ),
    ];
    final snapshot = _benchSnapshot(
      providers: providers,
      contributionRuntime: const <String, String>{
        'resource-a-page': 'host.test.resource-a',
        'resource-b-page': 'host.test.resource-b',
      },
    );
    registerMobileHostRuntime('host.test.resource-a', (context) {
      return Builder(
        builder: (context) {
          final scope = ProviderTabResources.maybeOf(context);
          if (scope != null) {
            scope.registry.register(
              pageId: scope.pageKey,
              kind: PageResourceKind.subscription,
              label: 'a-subscription',
              dispose: () => disposed += 1,
            );
            scope.registry.register(
              pageId: scope.pageKey,
              kind: PageResourceKind.timer,
              label: 'a-timer',
              dispose: () => disposed += 1,
            );
          }
          return const Text('resource page a');
        },
      );
    });
    registerMobileHostRuntime(
      'host.test.resource-b',
      (_) => const Text('resource page b'),
    );
    Widget hostFor(String route) {
      return ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: MaterialApp(
          home: ProviderTabHost(
            routePath: route,
            fallback: const Text('fallback shell content'),
          ),
        ),
      );
    }

    await tester.pumpWidget(hostFor('/resources-a'));
    await tester.pumpAndSettle();
    expect(find.text('resource page a'), findsOneWidget);
    expect(disposed, 0);

    await tester.pumpWidget(hostFor('/resources-b'));
    await tester.pumpAndSettle();
    expect(find.text('resource page b'), findsOneWidget);
    expect(disposed, 2);

    await tester.pumpWidget(hostFor('/resources-a'));
    await tester.pumpAndSettle();
    expect(disposed, 2);

    await tester.pumpWidget(const SizedBox.shrink());
    expect(disposed, 4);
  });
}

UIProviderSnapshot _benchSnapshot({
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
              extensionId: 'com.example/shell-page',
              moduleId: 'main',
              kind: 'schema_page',
              slotId: 'provider.page.provider',
              contractVersion: 1,
              entryType: 'host_native',
              runtimeId: entry.value,
              entryPath: 'builtin://com.example/shell-page/${entry.key}',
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
