import 'package:amitia_app/core/ui_runtime/ui_boundary_policy.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('Flutter 动态布局边界', () {
    test('合法声明解析并规范化', () {
      final declaration = parseDynamicPageDeclaration(<String, dynamic>{
        'slotId': ' chat.header ',
        'kind': 'single',
        'layout': ' GRID ',
        'supportedKinds': <dynamic>['panel', ' ', 'card'],
        'contractVersion': '2',
      });
      expect(declaration.slotId, 'chat.header');
      expect(declaration.layout, 'grid');
      expect(declaration.supportedKinds, <String>['panel', 'card']);
      expect(declaration.contractVersion, 2);
      expect(declaration.fallbackPolicy, 'empty');
    });

    test('未知字段返回 unknown_field 而不是静默忽略', () {
      expect(
        () => parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'single', 'rawCss': 'x'}),
        throwsA(isA<UiBoundaryException>().having((error) => error.code, 'code', 'unknown_field').having((error) => error.fields, 'fields', <String>['rawCss'])),
      );
    });

    test('缺少 slotId 被拒绝', () {
      expect(
        () => parseDynamicPageDeclaration(<String, dynamic>{'kind': 'single'}),
        throwsA(isA<UiBoundaryException>().having((error) => error.code, 'code', 'invalid_slot')),
      );
    });

    test('缺少 kind 被拒绝', () {
      expect(
        () => parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a'}),
        throwsA(isA<UiBoundaryException>().having((error) => error.code, 'code', 'invalid_kind')),
      );
    });

    test('不支持的布局明确要求 Dart 源码补丁', () {
      try {
        parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'single', 'layout': 'masonry'});
        fail('expected UiBoundaryException');
      } on UiBoundaryException catch (error) {
        expect(error.code, 'unsupported_layout');
        expect(error.patchRequired, isTrue);
        expect(error.runtimeMutable, isFalse);
        expect(error.message, contains('Dart source patch'));
      }
    });

    test('九种受支持布局都能解析', () {
      for (final layout in kSupportedLayouts) {
        final declaration = parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'single', 'layout': layout});
        expect(declaration.layout, layout);
      }
    });

    test('非法 contractVersion 被拒绝', () {
      expect(
        () => parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'single', 'contractVersion': 0}),
        throwsA(isA<UiBoundaryException>().having((error) => error.code, 'code', 'invalid_contract')),
      );
    });

    test('原生 surface 永不可被运行时替换', () {
      expect(nativeSurfaceReplaceable('chat'), isFalse);
      expect(nativeSurfaceReplaceable('mobile.native.page'), isFalse);
    });

    test('未知 dispatch kind 被拒绝', () {
      expect(
        () => parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'masonry'}),
        throwsA(isA<UiBoundaryException>().having((error) => error.code, 'code', 'unsupported_kind')),
      );
    });

    test('布局补丁需求判定', () {
      expect(layoutRequiresSourcePatch('masonry'), isTrue);
      expect(layoutRequiresSourcePatch('STACK'), isFalse);
    });

    test('声明了但未渲染的 kind 被列出', () {
      final declaration = parseDynamicPageDeclaration(<String, dynamic>{
        'slotId': 'a',
        'kind': 'list',
        'supportedKinds': <dynamic>['panel', 'card'],
      });
      expect(declaredKindsWithoutSupport(declaration, <String>['panel']), <String>['card']);
      expect(declaredKindsWithoutSupport(declaration, <String>['panel', 'card']), isEmpty);
    });

    test('边界描述明确运行时可改、无需补丁', () {
      final declaration = parseDynamicPageDeclaration(<String, dynamic>{'slotId': 'a', 'kind': 'single', 'layout': 'stack'});
      expect(describeBoundary(declaration), contains('"runtimeMutable":true'));
      expect(describeBoundary(declaration), contains('"sourcePatchRequired":false'));
    });

    test('异常文本包含错误码与字段', () {
      const error = UiBoundaryException('unknown_field', 'bad', fields: <String>['x']);
      expect(error.toString(), contains('unknown_field'));
      expect(error.toString(), contains('x'));
    });
  });
}
