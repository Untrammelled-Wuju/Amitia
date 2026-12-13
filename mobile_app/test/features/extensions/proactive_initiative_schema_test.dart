import 'dart:convert';
import 'dart:io';

import 'package:amitia_app/features/extensions/schema_ui/models/schema_ui_types.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('主动性扩展移动端 schema 可解析且包含两种互斥模式', () {
    final file = File('../plugins-code/proactive-initiative/ui/schema/mobile.json');
    final desktopFile = File('../plugins-code/proactive-initiative/ui/schema/desktop.json');
    final document = SchemaUIDocument.fromJson(jsonDecode(file.readAsStringSync()) as Map<String, dynamic>);
    final desktop = SchemaUIDocument.fromJson(jsonDecode(desktopFile.readAsStringSync()) as Map<String, dynamic>);

    expect(document.lifecycle?.onMount, hasLength(1));
    expect(document.lifecycle!.onMount.single.actionId, 'config');
    expect(document.lifecycle!.onMount.single.statePath, 'config');

    final nodes = <SchemaUINode>[];
    void walk(SchemaUINode node) {
      nodes.add(node);
      node.children.forEach(walk);
    }
    document.children.forEach(walk);

    final modes = nodes
        .expand((node) => node.actions)
        .map((action) => action.input?['config'] is Map<String, dynamic> ? (action.input!['config'] as Map<String, dynamic>)['mode'] : null)
        .whereType<String>()
        .toSet();
    expect(modes, containsAll(<String>['default', 'roles']));
    expect(file.readAsStringSync() == desktopFile.readAsStringSync(), isFalse);
  });
}
