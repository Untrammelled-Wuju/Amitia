import 'package:amitia_app/core/ui_runtime/mobile_hot_update_boundary.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('compiled widget layout needs a new build', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.layout,
    );
    expect(verdict.allowed, isFalse);
    expect(verdict.channel, FlutterChangeChannel.compileRequired);
    expect(verdict.code, 'native_widget_requires_compile');
    expect(verdict.requiresRestart, isTrue);
  });

  test('compiled widget style also needs a new build', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.style,
    );
    expect(verdict.allowed, isFalse);
    expect(verdict.compileRequired, isTrue);
  });

  test('compiled widget copy can update without a build', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.content,
    );
    expect(verdict.allowed, isTrue);
    expect(verdict.channel, FlutterChangeChannel.hostCommand);
    expect(verdict.code, 'content_only_update');
    expect(verdict.requiresRestart, isFalse);
  });

  test('unsupported layout returns a clear restriction message', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.layout,
    );
    expect(verdict.message, contains('只能通过编译新版本改变'));
    expect(verdict.message, contains('Schema'));
    expect(verdict.alternatives, containsAll(<String>['schemaDocument', 'webRuntime', 'declarativeBridge']));
  });

  test('schema documents update through host commands', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.schemaDocument,
      intent: FlutterChangeIntent.layout,
    );
    expect(verdict.allowed, isTrue);
    expect(verdict.code, 'schema_surface_hot_update');
    expect(verdict.message, contains('revision'));
  });

  test('web runtime updates through host commands', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.webRuntime,
      intent: FlutterChangeIntent.style,
    );
    expect(verdict.allowed, isTrue);
    expect(verdict.code, 'web_surface_hot_update');
    expect(verdict.requiresRestart, isFalse);
  });

  test('declarative slots update but keep the native host compiled', () {
    final verdict = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.declarativeBridge,
      intent: FlutterChangeIntent.layout,
    );
    expect(verdict.allowed, isTrue);
    expect(verdict.code, 'declarative_surface_hot_update');
    expect(verdict.message, contains('原生宿主组件'));
  });

  test('natural language layout request maps to the layout verdict', () {
    final verdict = MobileHotUpdateBoundary.classifyRequest(
      origin: FlutterSurfaceOrigin.compiledWidget,
      request: '把这个页面的布局改成两列',
    );
    expect(verdict.code, 'native_widget_requires_compile');
  });

  test('natural language style and copy requests map separately', () {
    expect(
      MobileHotUpdateBoundary.classifyRequest(
        origin: FlutterSurfaceOrigin.schemaDocument,
        request: '把按钮颜色改成蓝色',
      ).code,
      'schema_surface_hot_update',
    );
    expect(
      MobileHotUpdateBoundary.classifyRequest(
        origin: FlutterSurfaceOrigin.compiledWidget,
        request: '更换标题文案',
      ).code,
      'content_only_update',
    );
  });

  test('empty and unknown requests are rejected', () {
    expect(
      () => MobileHotUpdateBoundary.classifyRequest(
        origin: FlutterSurfaceOrigin.compiledWidget,
        request: '   ',
      ),
      throwsA(isA<ArgumentError>()),
    );
    expect(
      () => MobileHotUpdateBoundary.classifyRequest(
        origin: FlutterSurfaceOrigin.compiledWidget,
        request: '换一种感觉',
      ),
      throwsA(isA<ArgumentError>()),
    );
  });

  test('classification is deterministic and serializable', () {
    final first = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.layout,
    );
    final second = MobileHotUpdateBoundary.classify(
      origin: FlutterSurfaceOrigin.compiledWidget,
      intent: FlutterChangeIntent.layout,
    );
    expect(first.toJson(), second.toJson());
    expect(first.toJson()['channel'], 'compileRequired');
    expect(first.toJson()['requiresRestart'], true);
  });

  test('only the compile channel requires a restart', () {
    for (final origin in FlutterSurfaceOrigin.values) {
      for (final intent in FlutterChangeIntent.values) {
        final verdict = MobileHotUpdateBoundary.classify(origin: origin, intent: intent);
        expect(verdict.requiresRestart, verdict.channel == FlutterChangeChannel.compileRequired);
      }
    }
  });
}
