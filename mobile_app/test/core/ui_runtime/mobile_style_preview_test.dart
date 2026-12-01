import 'package:amitia_app/core/ui_runtime/mobile_style_preview.dart';
import 'package:flutter_test/flutter_test.dart';

MobileStyleSnapshot _current() => captureMobileStyleSnapshot(
      revision: 3,
      patch: <String, dynamic>{
        'palette': <String, dynamic>{'primary': '#112233'},
      },
    );

void main() {
  group('Flutter 样式预览与快照', () {
    test('快照深拷贝且 digest 稳定', () {
      final patch = <String, dynamic>{'palette': <String, dynamic>{'primary': '#112233'}};
      final snapshot = captureMobileStyleSnapshot(revision: 1, patch: patch);
      patch['palette'] = <String, dynamic>{'primary': '#000000'};
      expect((snapshot.patch['palette'] as Map)['primary'], '#112233');
      expect(snapshot.digest, snapshot.digest);
      expect(snapshot.digest.length, 8);
    });

    test('预览只升 revision 并给出差异', () {
      final preview = previewStyleChange(
        current: _current(),
        expectedRevision: 3,
        changes: <String, dynamic>{
          'palette': <String, dynamic>{'primary': '#445566'},
        },
      );
      expect(preview.applied, isFalse);
      expect(preview.revision, 4);
      expect(preview.diff.changed, <String>['palette']);
      expect((preview.patch['palette'] as Map)['primary'], '#445566');
    });

    test('预览不修改当前快照', () {
      final current = _current();
      previewStyleChange(current: current, expectedRevision: 3, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
      expect((current.patch['palette'] as Map)['primary'], '#112233');
      expect(current.patch.containsKey('layout'), isFalse);
      expect(current.revision, 3);
    });

    test('陈旧 revision 冲突带期望与实际', () {
      try {
        previewStyleChange(current: _current(), expectedRevision: 2, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
        fail('expected conflict');
      } on StylePreviewException catch (error) {
        expect(error.code, 'revision_conflict');
        expect(error.expected, 2);
        expect(error.actual, 3);
      }
    });

    test('缺少正整数 revision 被拒绝', () {
      expect(
        () => previewStyleChange(current: _current(), expectedRevision: 0, changes: <String, dynamic>{}),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'revision_required')),
      );
    });

    test('未知字段被拒绝并列名', () {
      expect(
        () => previewStyleChange(current: _current(), expectedRevision: 3, changes: <String, dynamic>{'rawCss': 'x'}),
        throwsA(isA<StylePreviewException>().having((error) => error.fields, 'fields', <String>['rawCss'])),
      );
    });

    test('样式桶必须是对象', () {
      expect(
        () => previewStyleChange(current: _current(), expectedRevision: 3, changes: <String, dynamic>{'palette': 'red'}),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'invalid_field')),
      );
    });

    test('规则缺 target 被拒绝', () {
      expect(
        () => previewStyleChange(current: _current(), expectedRevision: 3, changes: <String, dynamic>{
          'rules': <dynamic>[
            <String, dynamic>{'properties': <String, dynamic>{'color': '#fff'}},
          ],
        }),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'invalid_rule')),
      );
    });

    test('无差异预览被拒绝', () {
      expect(
        () => previewStyleChange(current: _current(), expectedRevision: 3, changes: <String, dynamic>{
          'palette': <String, dynamic>{'primary': '#112233'},
        }),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'empty_preview')),
      );
    });

    test('激活成功提交新快照', () {
      final activation = MobileStyleActivation(_current());
      final preview = previewStyleChange(current: activation.current, expectedRevision: 3, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
      var applied = 0;
      activation.activate(
        preview,
        3,
        onApply: (_) => applied += 1,
        onVerify: (_) => true,
        onRestore: (_) => fail('should not restore'),
      );
      expect(applied, 1);
      expect(activation.current.revision, 4);
      expect(activation.undoDepth, 1);
    });

    test('回读不一致自动恢复并拒绝提交', () {
      final activation = MobileStyleActivation(_current());
      final preview = previewStyleChange(current: activation.current, expectedRevision: 3, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
      MobileStyleSnapshot? restored;
      expect(
        () => activation.activate(
          preview,
          3,
          onApply: (_) {},
          onVerify: (_) => false,
          onRestore: (snapshot) => restored = snapshot,
        ),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'verify_failed')),
      );
      expect(restored, isNotNull);
      expect(restored!.revision, 3);
      expect(activation.current.revision, 3);
    });

    test('提交时 revision 变化则冲突', () {
      final activation = MobileStyleActivation(_current());
      final preview = previewStyleChange(current: activation.current, expectedRevision: 3, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
      expect(
        () => activation.activate(preview, 4, onApply: (_) {}, onVerify: (_) => true, onRestore: (_) {}),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'revision_conflict')),
      );
    });

    test('撤销恢复上一份且只能用一次', () {
      final activation = MobileStyleActivation(_current());
      final preview = previewStyleChange(current: activation.current, expectedRevision: 3, changes: <String, dynamic>{'layout': <String, dynamic>{'radius': 8}});
      activation.activate(preview, 3, onApply: (_) {}, onVerify: (_) => true, onRestore: (_) {});
      MobileStyleSnapshot? restored;
      activation.undo(onRestore: (snapshot) => restored = snapshot);
      expect(restored!.revision, 3);
      expect(activation.current.revision, 3);
      expect(activation.undoDepth, 0);
      expect(
        () => activation.undo(onRestore: (_) {}),
        throwsA(isA<StylePreviewException>().having((error) => error.code, 'code', 'nothing_to_undo')),
      );
    });
  });
}
