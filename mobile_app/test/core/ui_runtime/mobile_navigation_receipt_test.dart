import 'package:amitia_app/core/services/extension_service.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_command_host.dart';
import 'package:amitia_app/core/ui_runtime/mobile_ui_host_event_client.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class RecordingExtensionService implements ExtensionService {
  final List<Map<String, String>> responses = [];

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
    responses.add({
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

void main() {
  testWidgets('reports actual route and rejects invalid or missing routes', (tester) async {
    final service = RecordingExtensionService();
    final key = GlobalKey<NavigatorState>();
    final router = GoRouter(
      navigatorKey: key,
      routes: [
        GoRoute(path: '/', builder: (_, _) => const Text('home')),
        GoRoute(path: '/memory', builder: (_, _) => const Text('memory')),
      ],
      errorBuilder: (_, _) => const Text('not found'),
    );
    addTearDown(router.dispose);
    await tester.pumpWidget(MaterialApp.router(
      routerConfig: router,
      builder: (_, child) => MobileUIHostCommandHost(
        router: router,
        navigatorKey: key,
        extensionService: service,
        child: child!,
      ),
    ));
    await tester.pumpAndSettle();

    void send(String id, String target) {
      MobileUIHostCommandBus.emit(MobileUIHostCommand(
        eventType: 'ui_navigate',
        envelope: {
          'requestId': id,
          'hostClientId': 'client-a',
          'hostSessionId': 'session-a',
          'payload': {'target': target},
        },
      ));
    }

    send('one', '/memory');
    await tester.pumpAndSettle();
    expect(find.text('memory'), findsOneWidget);
    expect(service.responses.single, {
      'requestId': 'one',
      'hostClientId': 'client-a',
      'hostSessionId': 'session-a',
      'route': '/memory',
      'error': '',
    });

    send('two', 'https://example.com');
    await tester.pumpAndSettle();
    expect(service.responses.last['error'], contains('mobile navigation target is invalid'));
    expect(router.routerDelegate.currentConfiguration.uri.toString(), '/memory');

    send('three', '/missing');
    await tester.pumpAndSettle();
    expect(service.responses.last['error'], contains('/missing'));
    expect(service.responses.last['route'], isEmpty);
  });
}
