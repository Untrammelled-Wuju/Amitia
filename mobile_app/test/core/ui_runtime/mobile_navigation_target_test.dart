import 'package:amitia_app/core/services/extension_service.dart';
import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/ui_runtime/mobile_extension_slot.dart';
import 'package:amitia_app/core/ui_runtime/mobile_navigation_target.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_failure_boundary.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_command_host.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_event_client.dart';
import 'package:amitia_app/core/ui_runtime/ui_provider.dart';
import 'package:amitia_app/core/ui_runtime/ui_runtime_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class RecordingExtensionService implements ExtensionService {
  final List<Map<String, dynamic>> responses = <Map<String, dynamic>>[];

  @override
  Future<void> sendUINavigationResponse({
    required String requestId,
    required String hostClientId,
    required String hostSessionId,
    required String route,
    required String error,
    String deviceId = '',
    int revision = 0,
    String restoredRoute = '',
  }) async {
    responses.add(<String, dynamic>{
      'requestId': requestId,
      'hostClientId': hostClientId,
      'hostSessionId': hostSessionId,
      'route': route,
      'error': error,
      if (deviceId.trim().isNotEmpty) 'deviceId': deviceId,
      if (revision > 0) 'revision': '$revision',
      if (restoredRoute.trim().isNotEmpty) 'restoredRoute': restoredRoute,
    });
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

UIProviderSnapshot _emptySnapshot() => UIProviderSnapshot(
      providers: const <UIProviderDefinition>[],
      slots: const <UISlotSnapshotEntry>[],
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

const Map<String, dynamic> _unsupportedDynamicSlotSession = <String, dynamic>{
  'revision': 7,
  'packages': <dynamic>[
    <String, dynamic>{
      'id': 'pkg.unsupported',
      'running': true,
      'activeVersion': '1',
      'versions': <dynamic>[
        <String, dynamic>{
          'version': '1',
          'contributions': <dynamic>[
            <String, dynamic>{
              'slotId': 'root',
              'children': <dynamic>[
                <String, dynamic>{
                  'slotId': 'dyn.unsupported',
                  'kind': 'three-d-spatial',
                  'layout': 'stack',
                },
              ],
            },
          ],
        },
      ],
    },
  ],
};

void main() {
  group('目标宿主地址判定（与 Web R09-04 isHostCommandForLocal 对齐）', () {
    test('envelope 携带的身份必须与本机一致', () {
      const local = UIHostAddress(
        hostClientId: 'client-a',
        hostSessionId: 'session-a',
      );
      expect(
        isUIHostCommandForLocal(
          address: normalizeUIHostAddress(const <String, dynamic>{
            'hostClientId': 'client-a',
            'hostSessionId': 'session-a',
          }),
          local: local,
        ),
        isTrue,
      );
      expect(
        isUIHostCommandForLocal(
          address: normalizeUIHostAddress(const <String, dynamic>{
            'hostClientId': 'client-b',
            'hostSessionId': 'session-a',
          }),
          local: local,
        ),
        isFalse,
      );
      expect(
        isUIHostCommandForLocal(
          address: normalizeUIHostAddress(const <String, dynamic>{
            'hostClientId': 'client-a',
            'hostSessionId': 'session-b',
          }),
          local: local,
        ),
        isFalse,
      );
    });

    test('本机未注册或离线时忽略带身份的命令；缺失身份字段不约束', () {
      const offline = UIHostAddress();
      expect(
        isUIHostCommandForLocal(
          address: normalizeUIHostAddress(const <String, dynamic>{
            'hostClientId': 'client-a',
            'hostSessionId': 'session-a',
          }),
          local: offline,
        ),
        isFalse,
      );
      expect(
        isUIHostCommandForLocal(
          address: normalizeUIHostAddress(const <String, dynamic>{}),
          local: offline,
        ),
        isTrue,
      );
    });
  });

  group('MobileUIHostCommandHost 导航 scope 与回执', () {
    late RecordingExtensionService service;
    final navigatorKey = GlobalKey<NavigatorState>();

    GoRouter buildRouter({String initialLocation = '/memory'}) => GoRouter(
          navigatorKey: navigatorKey,
          initialLocation: initialLocation,
          routes: <GoRoute>[
            GoRoute(path: '/', builder: _pageBuilder),
            GoRoute(path: '/memory', builder: _pageBuilder),
            GoRoute(path: '/chat', builder: _pageBuilder),
          ],
          errorBuilder: (_, state) => Scaffold(
            body: Text('not found: ${state.error}'),
          ),
        );

    setUp(() {
      MobileNavigationJournal.clear();
      MobileUIUnhandledEventJournal.clear();
      service = RecordingExtensionService();
    });

    Future<void> pumpHost(
      WidgetTester tester,
      GoRouter router, {
      Future<String> Function()? deviceIdResolver,
      Future<int> Function()? styleRevisionResolver,
      Future<UIHostAddress> Function()? hostAddressResolver,
    }) async {
      await tester.pumpWidget(
        MaterialApp.router(
          routerConfig: router,
          builder: (_, child) => MobileUIHostCommandHost(
            router: router,
            navigatorKey: navigatorKey,
            extensionService: service,
            deviceIdResolver: deviceIdResolver,
            styleRevisionResolver: styleRevisionResolver,
            hostAddressResolver: hostAddressResolver,
            child: child ?? const SizedBox.shrink(),
          ),
        ),
      );
      await tester.pumpAndSettle();
    }

    void emit(String eventType, String requestId, Map<String, dynamic> payload) {
      MobileUIHostCommandBus.emit(
        MobileUIHostCommand(eventType: eventType, envelope: {
          'requestId': requestId,
          'hostClientId': 'client-local',
          'hostSessionId': 'session-local',
          'payload': payload,
        }),
      );
    }

    testWidgets('回执包含实际 route、revision 与 deviceId', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        deviceIdResolver: () async => 'device-local',
        styleRevisionResolver: () async => 42,
      );

      emit('ui_navigate', 'nav-ok', <String, dynamic>{'target': '/chat'});
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/chat');
      final response = service.responses.single;
      expect(response['route'], '/chat');
      expect(response['error'], '');
      expect(response['revision'], '42');
      expect(response['deviceId'], 'device-local');

      final entry = MobileNavigationJournal.entries().single;
      expect(entry.outcome, MobileNavigationOutcome.navigated);
      expect(entry.fromRoute, '/memory');
      expect(entry.route, '/chat');
      expect(entry.revision, 42);
      expect(entry.restoredRoute, '');
    });

    testWidgets('目标设备不匹配：不执行、不回执成功，留痕 other_host', (
      tester,
    ) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        hostAddressResolver: () async => const UIHostAddress(
          hostClientId: 'client-local',
          hostSessionId: 'session-local',
        ),
      );

      MobileUIHostCommandBus.emit(
        MobileUIHostCommand(eventType: 'ui_navigate', envelope: {
          'requestId': 'nav-other',
          'hostClientId': 'client-other',
          'hostSessionId': 'session-other',
          'payload': <String, dynamic>{'target': '/chat'},
        }),
      );
      await tester.pumpAndSettle();

      expect(
        router.routerDelegate.currentConfiguration.uri.toString(),
        '/memory',
      );
      expect(service.responses, isEmpty);
      final entry = MobileNavigationJournal.entries().single;
      expect(entry.outcome, MobileNavigationOutcome.ignored);
      expect(entry.reason, 'other_host');
      expect(entry.route, isEmpty);
    });

    testWidgets('本机未注册/离线（地址为空）不误报已打开', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(tester, router, hostAddressResolver: () async => const UIHostAddress());

      emit('ui_navigate', 'nav-offline', <String, dynamic>{'target': '/chat'});
      await tester.pumpAndSettle();

      expect(
        router.routerDelegate.currentConfiguration.uri.toString(),
        '/memory',
      );
      expect(service.responses, isEmpty);
      expect(MobileNavigationJournal.entries().single.outcome,
          MobileNavigationOutcome.ignored);
    });

    testWidgets('导航失败恢复命令前页面，并回传 restoredRoute 与原始错误', (
      tester,
    ) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        deviceIdResolver: () async => 'device-local',
        styleRevisionResolver: () async => 9,
      );

      emit('ui_navigate', 'nav-missing', <String, dynamic>{
        'target': '/missing',
      });
      await tester.pumpAndSettle();

      expect(
        router.routerDelegate.currentConfiguration.uri.toString(),
        '/memory',
      );
      final response = service.responses.single;
      expect(response['route'], '');
      expect(response['restoredRoute'], '/memory');
      expect(response['error'], contains('/missing'));
      expect(response['revision'], '9');

      final entry = MobileNavigationJournal.entries().single;
      expect(entry.outcome, MobileNavigationOutcome.failed);
      expect(entry.fromRoute, '/memory');
      expect(entry.restoredRoute, '/memory');
      expect(entry.error, contains('/missing'));
    });

    testWidgets('非法目标按默认聊天页恢复', (tester) async {
      final router = buildRouter(initialLocation: '/');
      addTearDown(router.dispose);
      await pumpHost(tester, router);

      emit('ui_navigate', 'nav-invalid', <String, dynamic>{
        'target': 'https://example.com',
      });
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/');
      expect(service.responses.single['error'], contains('invalid'));
    });
  });

  group('不可动态重构的动态声明给出限制', () {
    testWidgets('不受支持的 dispatch kind 落卷并展示限制，不击穿构建', (
      tester,
    ) async {
      MobilePageFailureJournal.clear();
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            effectiveUIRuntimeSnapshotProvider.overrideWithValue(
              _emptySnapshot(),
            ),
            clientRuntimeSessionStateProvider('conv').overrideWith(
              (ref) => Stream<Map<String, dynamic>>.value(
                _unsupportedDynamicSlotSession,
              ),
            ),
          ],
          child: const MaterialApp(
            home: MobileExtensionSlot(
              slotId: 'dyn.unsupported',
              context: <String, dynamic>{'conversationId': 'conv'},
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.byType(MobilePageFailureBanner), findsOneWidget);
      expect(find.text('插件页面已回到原生页面'), findsOneWidget);
      expect(
        MobilePageFailureJournal.recent(pageLimit: 1).single.message,
        contains('three-d-spatial'),
      );
    });
  });
}

Widget _pageBuilder(BuildContext context, GoRouterState state) =>
    Scaffold(body: Text(state.uri.toString()));
