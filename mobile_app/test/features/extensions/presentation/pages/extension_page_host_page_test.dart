import 'package:amitia_app/core/services/extension_service.dart';
import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/ui_runtime/ui_runtime_controller.dart';
import 'package:amitia_app/features/extensions/presentation/pages/extension_page_host_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class FakeExtensionService extends Fake implements ExtensionService {
  FakeExtensionService(this.openResult, {this.throwOnOpen = false});

  final Map<String, dynamic> openResult;
  final bool throwOnOpen;

  @override
  Future<Map<String, dynamic>> openExtensionPage(
    String extensionId,
    String pageId, {
    Map<String, dynamic> params = const {},
    String scopeSnapshot = '',
  }) async {
    if (throwOnOpen) {
      throw StateError('open-page transport failed');
    }
    return openResult;
  }

  @override
  Future<Map<String, dynamic>> getExtensionPageSessionStatus(
    String sessionId,
  ) async => openResult;

  @override
  Future<void> closeExtensionPageSession(String sessionId) async {}
}

Future<GoRouter> pumpPage(
  WidgetTester tester,
  FakeExtensionService service,
) async {
  final router = GoRouter(
    routes: <GoRoute>[
      GoRoute(
        path: '/',
        builder: (_, _) => const ExtensionPageHostPage(
          pageId: 'vendor.dashboard',
          extensionId: 'com.example/vendor',
        ),
      ),
    ],
  );
  addTearDown(router.dispose);
  await tester.pumpWidget(
    ProviderScope(
      overrides: <Override>[
        extensionServiceProvider.overrideWithValue(service),
        effectiveUIRuntimeSnapshotProvider.overrideWithValue(null),
      ],
      child: MaterialApp.router(routerConfig: router),
    ),
  );
  await tester.pump();
  return router;
}

void main() {
  testWidgets('打开失败时回到原生页面并保留原始原因', (tester) async {
    await pumpPage(
      tester,
      FakeExtensionService(<String, dynamic>{
        'state': 'failed',
        'reason': '插件运行时不在线',
      }),
    );

    expect(find.text('扩展页面不可用'), findsOneWidget);
    expect(find.textContaining('插件运行时不在线'), findsOneWidget);
    expect(find.text('重试'), findsOneWidget);
  });

  testWidgets('传输异常原文透传到原生兜底页', (tester) async {
    await pumpPage(
      tester,
      FakeExtensionService(
        const <String, dynamic>{},
        throwOnOpen: true,
      ),
    );

    expect(find.text('扩展页面不可用'), findsOneWidget);
    expect(find.textContaining('open-page transport failed'), findsOneWidget);
  });

  testWidgets('不支持的页面入口类型如实提示限制', (tester) async {
    await pumpPage(
      tester,
      FakeExtensionService(<String, dynamic>{
        'state': 'ready',
        'sessionId': 'session-1',
        'definition': <String, dynamic>{
          'entryKind': 'native_gl_compositor',
          'title': <String, dynamic>{'default': '原生合成页'},
        },
      }),
    );

    expect(find.text('原生合成页'), findsOneWidget);
    expect(find.text('不支持的扩展页面类型'), findsOneWidget);
  });
}
