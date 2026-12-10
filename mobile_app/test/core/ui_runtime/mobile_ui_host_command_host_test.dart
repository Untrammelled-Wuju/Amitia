import 'package:amitia_app/core/services/extension_service.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_command_host.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_event_client.dart';
import 'package:amitia_app/core/ui_runtime/ui_navigation_registry.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

void main() {
  final navigatorKey = GlobalKey<NavigatorState>();

  GoRouter buildRouter() => GoRouter(
        navigatorKey: navigatorKey,
        initialLocation: '/memory',
        routes: <GoRoute>[
          GoRoute(path: '/', builder: (_, __) => const Scaffold()),
          GoRoute(path: '/memory', builder: (_, __) => const Scaffold()),
          GoRoute(path: '/chat', builder: (_, __) => const Scaffold()),
        ],
        errorBuilder: (_, state) =>
            Scaffold(body: Text('not found: ${state.error}')),
      );

  group('MobileUIHostCommandHost', () {
    late RecordingExtensionService service;

    setUp(() {
      MobileUIUnhandledEventJournal.clear();
      service = RecordingExtensionService();
    });

    Future<void> pumpHost(
      WidgetTester tester,
      GoRouter router, {
      Future<String> Function()? deviceIdResolver,
      Future<List<UINavigationItem>> Function()? navigationItemsResolver,
    }) async {
      await tester.pumpWidget(
        MaterialApp.router(
          routerConfig: router,
          builder: (_, child) => MobileUIHostCommandHost(
            router: router,
            navigatorKey: navigatorKey,
            extensionService: service,
            deviceIdResolver: deviceIdResolver,
            navigationItemsResolver: navigationItemsResolver,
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
          'hostClientId': 'host-client',
          'hostSessionId': 'host-session',
          'payload': payload,
        }),
      );
    }

    testWidgets('字面 route 导航返回实际 route 与 device/session 回执', (
      tester,
    ) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        deviceIdResolver: () async => 'ui-test-device',
      );

      emit('ui_navigate', 'nav-1', <String, dynamic>{'target': '/chat'});
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/chat');
      final response = service.responses.single;
      expect(response['requestId'], 'nav-1');
      expect(response['hostSessionId'], 'host-session');
      expect(response['hostClientId'], 'host-client');
      expect(response['route'], '/chat');
      expect(response['error'], '');
      expect(response['deviceId'], 'ui-test-device');
    });

    testWidgets('按注册表 id 解析目标并返回解析后的实际 route', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        navigationItemsResolver: () async => <UINavigationItem>[
          const UINavigationItem(
            id: 'core.memory',
            route: '/memory',
            label: '记忆',
            icon: Icons.memory_outlined,
            panel: UINavigationPanel.main,
          ),
          const UINavigationItem(
            id: 'core.chat',
            route: '/chat',
            label: '聊天',
            icon: Icons.chat_bubble_outline,
            panel: UINavigationPanel.main,
          ),
        ],
      );

      emit('ui_navigate', 'nav-id', <String, dynamic>{'target': 'core.chat'});
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/chat');
      expect(service.responses.single['route'], '/chat');
      expect(service.responses.single['error'], '');
    });

    testWidgets('自然语言地址（label）解析到实际 route', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(
        tester,
        router,
        navigationItemsResolver: () async => <UINavigationItem>[
          const UINavigationItem(
            id: 'core.chat',
            route: '/chat',
            label: '聊天',
            icon: Icons.chat_bubble_outline,
            panel: UINavigationPanel.main,
          ),
        ],
      );

      emit('ui_navigate', 'nav-label', <String, dynamic>{'target': '聊天'});
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/chat');
      expect(service.responses.single['route'], '/chat');
    });

    testWidgets('不可达目标如实回执，不伪造成功', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(tester, router);

      emit('ui_navigate', 'nav-bad', <String, dynamic>{
        'target': 'https://example.com',
      });
      await tester.pumpAndSettle();

      expect(router.routerDelegate.currentConfiguration.uri.toString(), '/memory');
      final response = service.responses.single;
      expect(response['route'], '');
      expect(response['error'], contains('https://example.com'));
    });

    testWidgets('未识别事件记录原始错误与堆栈，且不产生成功回执', (tester) async {
      final router = buildRouter();
      addTearDown(router.dispose);
      await pumpHost(tester, router);

      emit('ui_unknown', 'evt-99', <String, dynamic>{'text': 'unsupported'});
      await tester.pump();

      expect(service.responses, isEmpty);
      final record = MobileUIUnhandledEventJournal.records().single;
      expect(record.eventType, 'ui_unknown');
      expect(record.requestId, 'evt-99');
      expect(record.error, contains('ui_unknown'));
      expect(record.stackTrace, isNotEmpty);
    });
  });
}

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
