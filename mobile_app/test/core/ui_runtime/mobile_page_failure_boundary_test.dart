import 'dart:async';

import 'package:amitia_app/core/ui_runtime/mobile_native_page_host.dart';
import 'package:amitia_app/core/ui_runtime/mobile_page_failure_boundary.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

Widget _host(Widget child) => MaterialApp(home: Scaffold(body: child));

void main() {
  setUp(() => MobilePageFailureJournal.clear());

  testWidgets('a throwing builder falls back to the native page with a receipt', (tester) async {
    MobilePageFailureReceipt? captured;
    await tester.pumpWidget(
      _host(
        MobilePageFailureBoundary(
          pageKey: 'plugin:page-1',
          route: '/extension/page/1',
          providerId: 'com.example/plugin',
          builder: (_) => throw FormatException('bad schema'),
          nativeBuilder: (_) => const Text('native page'),
          onReceipt: (receipt) => captured = receipt,
        ),
      ),
    );
    expect(find.text('native page'), findsOneWidget);
    expect(find.text('插件页面已回到原生页面'), findsOneWidget);
    expect(find.textContaining('ui_contract_invalid'), findsOneWidget);
    final receipt = captured!;
    expect(receipt.code, 'ui_contract_invalid');
    expect(receipt.phase, MobilePageFailurePhase.build);
    expect(receipt.verified, isFalse);
    expect(receipt.digestValid, isTrue);
    expect(receipt.message, contains('bad schema'));
    expect(MobilePageFailureJournal.count, 1);
  });

  testWidgets('a healthy builder renders without a receipt', (tester) async {
    await tester.pumpWidget(
      _host(
        MobilePageFailureBoundary(
          pageKey: 'plugin:page-2',
          builder: (_) => const Text('plugin content'),
          nativeBuilder: (_) => const Text('native page'),
        ),
      ),
    );
    expect(find.text('plugin content'), findsOneWidget);
    expect(find.text('native page'), findsNothing);
    expect(MobilePageFailureJournal.count, 0);
  });

  testWidgets('retry rebuilds the plugin surface after a failure', (tester) async {
    var attempt = 0;
    await tester.pumpWidget(
      _host(
        MobilePageFailureBoundary(
          pageKey: 'plugin:page-3',
          builder: (_) {
            attempt += 1;
            if (attempt == 1) throw StateError('first render failed');
            return const Text('recovered content');
          },
          nativeBuilder: (_) => const Text('native page'),
        ),
      ),
    );
    expect(find.text('native page'), findsOneWidget);
    await tester.tap(find.text('重试'));
    await tester.pump();
    expect(find.text('recovered content'), findsOneWidget);
    expect(find.text('native page'), findsNothing);
  });

  testWidgets('a failing page does not rebuild the surrounding app', (tester) async {
    var parentBuilds = 0;
    await tester.pumpWidget(
      _FailureHarness(onBuild: () => parentBuilds += 1),
    );
    expect(find.text('plugin content'), findsOneWidget);
    expect(parentBuilds, 1);
    await tester.tap(find.text('break'));
    await tester.pump();
    expect(parentBuilds, 2);
    expect(find.text('native page'), findsOneWidget);
    await tester.pump();
    expect(parentBuilds, 2);
  });

  testWidgets('the old native page stays mounted under the banner', (tester) async {
    await tester.pumpWidget(
      _host(
        MobilePageFailureBoundary(
          pageKey: 'plugin:page-5',
          builder: (_) => throw TimeoutException('slow render'),
          nativeBuilder: (_) => const Text('previous page'),
        ),
      ),
    );
    expect(find.text('previous page'), findsOneWidget);
    expect(find.text('插件页面已回到原生页面'), findsOneWidget);
    final receipt = MobilePageFailureJournal.recent().single;
    expect(receipt.code, 'render_timeout');
  });

  testWidgets('changing the page key clears the previous failure', (tester) async {
    Widget build(String key) => _host(
      MobilePageFailureBoundary(
        pageKey: key,
        builder: (_) => const Text('plugin content'),
        nativeBuilder: (_) => const Text('native page'),
      ),
    );
    await tester.pumpWidget(
      _host(
        MobilePageFailureBoundary(
          pageKey: 'plugin:old',
          builder: (_) => throw StateError('broken'),
          nativeBuilder: (_) => const Text('native page'),
        ),
      ),
    );
    expect(find.text('native page'), findsOneWidget);
    await tester.pumpWidget(build('plugin:new'));
    expect(find.text('plugin content'), findsOneWidget);
    expect(find.text('native page'), findsNothing);
  });

  testWidgets('missing native route shows an unavailable page', (tester) async {
    await tester.pumpWidget(
      _host(const MobileNativePageHost(context: {'route': '/no/such/page'})),
    );
    expect(find.text('页面不可用'), findsOneWidget);
    expect(find.text('没有可用的原生页面'), findsOneWidget);
  });

  test('receipt digests detect tampering', () {
    final receipt = MobilePageFailureReceipt.capture(
      pageKey: 'plugin:page-6',
      phase: MobilePageFailurePhase.schema,
      error: const FormatException('bad json'),
      stack: StackTrace.current,
    );
    expect(receipt.digestValid, isTrue);
    final tampered = MobilePageFailureReceipt(
      pageKey: receipt.pageKey,
      route: receipt.route,
      capability: receipt.capability,
      providerId: receipt.providerId,
      contributionId: receipt.contributionId,
      phase: receipt.phase,
      code: receipt.code,
      message: 'different',
      stack: receipt.stack,
      digest: receipt.digest,
    );
    expect(tampered.digestValid, isFalse);
    expect(tampered.toJson()['verified'], isFalse);
  });

  test('journal keeps a bounded window of failures', () {
    MobilePageFailureJournal.configure(limit: 3);
    for (var index = 0; index < 5; index += 1) {
      MobilePageFailureJournal.record(
        MobilePageFailureReceipt.capture(
          pageKey: 'plugin:$index',
          phase: MobilePageFailurePhase.runtime,
          error: StateError('failure $index'),
        ),
      );
    }
    expect(MobilePageFailureJournal.count, 3);
    expect(MobilePageFailureJournal.recent().first.pageKey, 'plugin:2');
    expect(MobilePageFailureJournal.recent(pageLimit: 1).single.pageKey, 'plugin:4');
    expect(MobilePageFailureJournal.recent(pageLimit: 0), isEmpty);
    MobilePageFailureJournal.configure(limit: 50);
  });

  test('unavailable errors map to runtime_unavailable', () {
    expect(
      mobilePageFailureCode(MobilePageUnavailableError('/extension/page/9')),
      'runtime_unavailable',
    );
    expect(mobilePageFailureCode(StateError('bad')), 'ui_contract_invalid');
    expect(mobilePageFailureCode(Exception('boom')), 'ui_crashed');
  });
}

class _FailureHarness extends StatefulWidget {
  const _FailureHarness({required this.onBuild});

  final VoidCallback onBuild;

  @override
  State<_FailureHarness> createState() => _FailureHarnessState();
}

class _FailureHarnessState extends State<_FailureHarness> {
  bool _fail = false;

  @override
  Widget build(BuildContext context) {
    widget.onBuild();
    return MaterialApp(
      home: Scaffold(
        body: Column(
          children: [
            TextButton(
              onPressed: () => setState(() => _fail = true),
              child: const Text('break'),
            ),
            Expanded(
              child: MobilePageFailureBoundary(
                pageKey: 'plugin:page-4',
                builder: (_) {
                  if (_fail) throw ArgumentError('invalid field');
                  return const Text('plugin content');
                },
                nativeBuilder: (_) => const Text('native page'),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
