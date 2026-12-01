import 'package:amitia_app/core/ui_runtime/mobile_page_disposal.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('插件页面离开后的资源释放', () {
    test('离开页面释放全部资源', () {
      final registry = PageDisposalRegistry();
      var released = 0;
      registry.register(pageId: 'plugin:emote', kind: PageResourceKind.widget, label: 'widget', dispose: () => released += 1);
      registry.register(pageId: 'plugin:emote', kind: PageResourceKind.subscription, label: 'sub', dispose: () => released += 1);
      registry.register(pageId: 'plugin:emote', kind: PageResourceKind.timer, label: 'timer', dispose: () => released += 1);
      registry.register(pageId: 'plugin:emote', kind: PageResourceKind.cache, label: 'cache', dispose: () => released += 1);
      expect(registry.countOf('plugin:emote'), 4);
      registry.disposePage('plugin:emote');
      expect(released, 4);
      expect(registry.totalLive, 0);
      expect(registry.leakReport(), isEmpty);
    });

    test('重复离开不会二次释放', () {
      final registry = PageDisposalRegistry();
      var released = 0;
      registry.register(pageId: 'p', kind: PageResourceKind.timer, label: 't', dispose: () => released += 1);
      registry.disposePage('p');
      registry.disposePage('p');
      expect(released, 1);
    });

    test('未知页面离开是空操作', () {
      final registry = PageDisposalRegistry();
      expect(registry.disposePage('missing'), isEmpty);
      expect(registry.pageCount, 0);
    });

    test('页面之间互不影响', () {
      final registry = PageDisposalRegistry();
      var a = 0;
      var b = 0;
      registry.register(pageId: 'a', kind: PageResourceKind.widget, label: 'a', dispose: () => a += 1);
      registry.register(pageId: 'b', kind: PageResourceKind.widget, label: 'b', dispose: () => b += 1);
      registry.disposePage('a');
      expect(a, 1);
      expect(b, 0);
      expect(registry.countOf('b'), 1);
    });

    test('单个 token 可以提前释放', () {
      final registry = PageDisposalRegistry();
      var released = 0;
      final token = registry.register(pageId: 'p', kind: PageResourceKind.subscription, label: 's', dispose: () => released += 1);
      token.dispose();
      token.dispose();
      expect(released, 1);
      expect(token.disposed, isTrue);
      expect(registry.countOf('p'), 0);
    });

    test('某个资源抛错仍释放其余资源并保留错误', () {
      final registry = PageDisposalRegistry();
      final boom = StateError('dispose failed');
      var released = 0;
      registry.register(pageId: 'p', kind: PageResourceKind.widget, label: 'bad', dispose: () => throw boom);
      registry.register(pageId: 'p', kind: PageResourceKind.cache, label: 'ok', dispose: () => released += 1);
      try {
        registry.disposePage('p');
        fail('expected PageDisposalException');
      } on PageDisposalException catch (error) {
        expect(error.pageId, 'p');
        expect(error.failures.single, same(boom));
        expect(error.toString(), contains('1 resource'));
      }
      expect(released, 1);
      expect(registry.countOf('p'), 0);
    });

    test('disposeAll 覆盖所有页面', () {
      final registry = PageDisposalRegistry();
      var released = 0;
      registry.register(pageId: 'a', kind: PageResourceKind.widget, label: 'a', dispose: () => released += 1);
      registry.register(pageId: 'b', kind: PageResourceKind.timer, label: 'b', dispose: () => released += 1);
      registry.disposeAll();
      expect(released, 2);
      expect(registry.pageCount, 0);
    });

    test('泄漏报告只列仍有存活资源的页面', () {
      final registry = PageDisposalRegistry();
      registry.register(pageId: 'a', kind: PageResourceKind.widget, label: 'a', dispose: () {});
      registry.register(pageId: 'b', kind: PageResourceKind.cache, label: 'b', dispose: () {});
      registry.disposePage('a');
      expect(registry.leakReport(), <String, int>{'b': 1});
      registry.disposePage('b');
      expect(registry.leakReport(), isEmpty);
    });

    test('空 pageId 注册被拒绝', () {
      expect(
        () => PageDisposalRegistry().register(pageId: ' ', kind: PageResourceKind.widget, label: 'x', dispose: () {}),
        throwsArgumentError,
      );
    });

    test('资源类型被记录', () {
      final registry = PageDisposalRegistry();
      final token = registry.register(pageId: 'p', kind: PageResourceKind.timer, label: 'refresh', dispose: () {});
      expect(token.kind, PageResourceKind.timer);
      expect(token.label, 'refresh');
      expect(registry.liveOf('p').single, same(token));
    });

    test('释放错误的页面后其他页面仍可继续释放', () {
      final registry = PageDisposalRegistry();
      registry.register(pageId: 'bad', kind: PageResourceKind.widget, label: 'bad', dispose: () => throw StateError('x'));
      registry.register(pageId: 'good', kind: PageResourceKind.widget, label: 'good', dispose: () {});
      registry.disposeAll();
      expect(registry.leakReport(), isEmpty);
    });
  });
}
