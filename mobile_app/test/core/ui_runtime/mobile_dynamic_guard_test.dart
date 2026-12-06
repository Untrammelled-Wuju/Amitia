import 'package:amitia_app/core/ui_runtime/ui_boundary_policy.dart';
import 'package:amitia_app/core/ui_runtime/ui_navigation_registry.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('P09-05 动态修改边界', () {
    test('受支持的 dispatch kind 才能解析为动态页面声明', () {
      final declaration = parseDynamicPageDeclaration(<String, dynamic>{
        'slotId': 'root',
        'kind': 'keyed',
        'layout': 'grid',
        'supportedKinds': <String>['panel'],
      });
      expect(declaration.kind, 'keyed');
      expect(declaration.layout, 'grid');
    });

    test('未实现的 dispatch kind 如实报 unsupported_kind，不静默降级', () {
      try {
        parseDynamicPageDeclaration(<String, dynamic>{
          'slotId': 'root',
          'kind': 'three-d-spatial',
        });
        fail('expected UiBoundaryException');
      } on UiBoundaryException catch (error) {
        expect(error.code, 'unsupported_kind');
        expect(error.message, contains('three-d-spatial'));
        expect(error.fields, <String>['three-d-spatial']);
      }
    });

    test('未知动态页面字段被拒绝并列出原始字段名', () {
      try {
        parseDynamicPageDeclaration(<String, dynamic>{
          'slotId': 'root',
          'kind': 'single',
          'opacity': 0.5,
        });
        fail('expected UiBoundaryException');
      } on UiBoundaryException catch (error) {
        expect(error.code, 'unknown_field');
        expect(error.fields, <String>['opacity']);
      }
    });

    test('不受支持的 layout 触发 unsupported_layout', () {
      expect(
        () => normalizeLayoutName('hologram'),
        throwsA(
          isA<UiBoundaryException>().having(
            (error) => error.code,
            'code',
            'unsupported_layout',
          ),
        ),
      );
      expect(normalizeLayoutName('  Grid '), 'grid');
      expect(normalizeLayoutName(''), 'stack');
    });

    test('原生表面不可被 Provider 动态替换，限制如实返回', () {
      expect(nativeSurfaceReplaceable('root'), isFalse);
      expect(layoutRequiresSourcePatch('hologram'), isTrue);
      expect(layoutRequiresSourcePatch('stack'), isFalse);
    });

    test('declaredKindsWithoutSupport 只报告确实未渲染的槽位类型', () {
      const declaration = DynamicPageDeclaration(
        slotId: 'root',
        kind: 'list',
        layout: 'stack',
        fallbackPolicy: 'empty',
        supportedKinds: <String>['panel', 'web_restricted'],
        scope: 'session',
        contractVersion: 2,
      );
      expect(
        declaredKindsWithoutSupport(declaration, const <String>['panel']),
        <String>['web_restricted'],
      );
      expect(
        declaredKindsWithoutSupport(declaration, const <String>[]),
        <String>['panel', 'web_restricted'],
      );
    });

    testWidgets('Provider 快照不可用时导航项仍保留内置兜底（Provider 回退）', (
      tester,
    ) async {
      final items = UINavigationRegistry.resolve(null);
      expect(items, isNotEmpty);
      expect(
        items.map((item) => item.id),
        containsAll(<String>['core.memory', 'core.tasks']),
      );
    });
  });
}
