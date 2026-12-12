import 'dart:convert';
import 'dart:io';

import 'package:amitia_app/core/widgets/amitia_misc.dart';
import 'package:amitia_app/features/extensions/schema_ui/engine/action_dispatcher.dart';
import 'package:amitia_app/features/extensions/schema_ui/models/schema_ui_types.dart';
import 'package:amitia_app/features/extensions/schema_ui/renderer/schema_ui_renderer.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('插件页面按角色 ID 分别切换并刷新', (tester) async {
    final json = jsonDecode(
      File('../plugins-code/psyche/ui/schema/mobile.json').readAsStringSync(),
    );
    final document = SchemaUIDocument.fromJson(json);
    final enabled = <String>{};
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(
            child: SchemaUIRenderer(
              document: document,
              extensionId: 'test',
              contributionId: 'test',
              embedded: true,
              onActionDispatch: (invocation) async {
                final input = invocation.input as Map;
                if (input['action'] == 'set') {
                  final payload = input['payload'];
                  final id = payload['role'] as String;
                  if (payload['mode'] == 'on') {
                    enabled.add(id);
                  } else {
                    enabled.remove(id);
                  }
                }
                return {
                  'structured': {
                    'roles': [
                      for (final id in ['a', 'b'])
                        {
                          'name': id,
                          'id': id,
                          'mode': enabled.contains(id) ? 'off' : 'on',
                          'button': enabled.contains(id) ? '关闭' : '开启',
                        },
                    ],
                  },
                };
              },
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('开启'), findsNWidgets(2));
    await tester.tap(find.text('开启').first);
    await tester.pumpAndSettle();
    expect(enabled, {'a'});
    await tester.tap(find.text('开启'));
    await tester.pumpAndSettle();
    expect(enabled, {'a', 'b'});
    await tester.tap(find.text('关闭').first);
    await tester.pumpAndSettle();
    expect(enabled, {'b'});
  });

  testWidgets('扩展入口不可用时提示原因且不触发动作', (tester) async {
    var calls = 0;
    const document = SchemaUIDocument(
      children: [
        SchemaUINode(
          id: 'no-action',
          type: SchemaUI.nodeButton,
          props: {'label': '扩展操作'},
        ),
      ],
    );
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SchemaUIRenderer(
            document: document,
            extensionId: 'test',
            contributionId: 'test',
            embedded: true,
            onActionDispatch: (_) async {
              calls++;
              return <String, dynamic>{};
            },
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.tap(find.text('扩展操作'));
    await tester.pump();
    expect(find.text('该扩展入口尚未提供可执行操作。'), findsOneWidget);
    expect(calls, 0);
  });

  testWidgets('refresh lifecycle polls and stops when disposed', (
    tester,
  ) async {
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    var calls = 0;
    final document = SchemaUIDocument.fromJson({
      'schemaVersion': 'schema-ui/1',
      'type': 'document',
      'lifecycle': {
        'refreshIntervalMs': 1000,
        'onMount': [
          {'action_id': 'status', 'target': 'host_command'},
        ],
        'onRefresh': [
          {'action_id': 'status', 'target': 'host_command'},
        ],
      },
      'children': <dynamic>[],
    });
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SchemaUIRenderer(
            document: document,
            extensionId: 'test',
            contributionId: 'test',
            embedded: true,
            onActionDispatch: (_) async {
              calls++;
              return <String, dynamic>{};
            },
          ),
        ),
      ),
    );
    await tester.pump();
    final initial = calls;
    await tester.pump(const Duration(seconds: 1));
    expect(calls, greaterThan(initial));
    await tester.pumpWidget(const SizedBox());
    final disposed = calls;
    await tester.pump(const Duration(seconds: 2));
    expect(calls, disposed);
  });

  testWidgets('reload_schema result invokes the host schema reloader', (
    tester,
  ) async {
    var reloadCount = 0;
    final document = SchemaUIDocument(
      children: const <SchemaUINode>[
        SchemaUINode(
          id: 'reload-button',
          type: SchemaUI.nodeButton,
          props: <String, dynamic>{'label': 'Reload schema'},
          actions: <SchemaUIActionBinding>[
            SchemaUIActionBinding(
              actionId: 'reload.action',
              target: 'invoke_capability',
            ),
          ],
        ),
      ],
    );

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SchemaUIRenderer(
            document: document,
            extensionId: 'extension.test',
            contributionId: 'contribution.test',
            embedded: true,
            onActionDispatch: (_) async => <String, dynamic>{
              'reload_schema': true,
            },
            onReloadSchema: () {
              reloadCount++;
            },
          ),
        ),
      ),
    );

    await tester.tap(find.text('Reload schema'));
    await tester.pumpAndSettle();

    expect(reloadCount, 1);
  });

  testWidgets('tool action keeps render metadata outside input', (
    tester,
  ) async {
    late ActionInvocation captured;
    final document = SchemaUIDocument(
      children: const <SchemaUINode>[
        SchemaUINode(
          id: 'direction',
          type: SchemaUI.nodeSelect,
          props: <String, dynamic>{
            'label': 'Direction',
            'options': <dynamic>[
              <String, dynamic>{'label': 'Up', 'value': 'up'},
            ],
          },
          bindings: <SchemaUIBinding>[
            SchemaUIBinding(
              path: 'direction',
              source: 'form',
              defaultValue: 'up',
            ),
          ],
        ),
        SchemaUINode(
          id: 'move-button',
          type: SchemaUI.nodeButton,
          props: <String, dynamic>{'text': 'Run'},
          actions: <SchemaUIActionBinding>[
            SchemaUIActionBinding(
              actionId: 'move',
              target: 'tool',
              input: <String, dynamic>{'direction': r'$form.direction'},
            ),
          ],
        ),
      ],
    );
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SchemaUIRenderer(
            document: document,
            extensionId: 'extension.test',
            contributionId: 'contribution.test',
            embedded: true,
            initialContext: <String, dynamic>{
              'localState': <String, dynamic>{'ready': true},
            },
            onActionDispatch: (invocation) async {
              captured = invocation;
              return <String, dynamic>{};
            },
          ),
        ),
      ),
    );

    await tester.tap(find.text('Run'));
    await tester.pump();

    expect(captured.input?['direction'], 'up');
    expect(captured.input?.containsKey('node_id'), isFalse);
    expect(captured.input?.containsKey('form_state'), isFalse);
    expect(captured.input?.containsKey('local_state'), isFalse);
    expect(captured.meta?['node_id'], 'move-button');
    expect(captured.meta?['form_state'], {'direction': 'up'});
    expect(captured.meta?['local_state'], {'ready': true});
  });

  testWidgets('button_group resolves child button bindings', (tester) async {
    final document = SchemaUIDocument(
      children: const <SchemaUINode>[
        SchemaUINode(
          id: 'actions',
          type: SchemaUI.nodeButtonGroup,
          children: <SchemaUINode>[
            SchemaUINode(
              id: 'install',
              type: SchemaUI.nodeButton,
              props: <String, dynamic>{'text': '开始安装'},
              bindings: <SchemaUIBinding>[
                SchemaUIBinding(
                  path: 'text',
                  source: 'state',
                  sourcePath: 'status.installLabel',
                ),
                SchemaUIBinding(
                  path: 'disabled',
                  source: 'state',
                  sourcePath: 'status.installing',
                ),
              ],
              actions: <SchemaUIActionBinding>[
                SchemaUIActionBinding(
                  actionId: 'install',
                  target: 'host_command',
                ),
              ],
            ),
          ],
        ),
      ],
    );

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SchemaUIRenderer(
            document: document,
            extensionId: 'extension.test',
            contributionId: 'contribution.test',
            embedded: true,
            initialContext: <String, dynamic>{
              'localState': <String, dynamic>{
                'status': <String, dynamic>{
                  'installLabel': '重新安装 QQ 与 SnowLuma',
                  'installing': true,
                },
              },
            },
            onActionDispatch: (_) async => <String, dynamic>{},
          ),
        ),
      ),
    );
    await tester.pump();

    expect(find.text('重新安装 QQ 与 SnowLuma'), findsOneWidget);
    final button = tester.widget<AmitiaButton>(find.byType(AmitiaButton));
    expect(button.onPressed, isNull);
  });
}
