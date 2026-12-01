import 'package:amitia_app/core/ui_runtime/mobile_navigation_adapter.dart';
import 'package:flutter_test/flutter_test.dart';

PlatformDescriptor _descriptor({String platform = 'ios', String scope = 'global'}) {
  return PlatformDescriptor(
    platform: platform,
    surfaces: <String>{'main', 'settings'},
    entryTypes: <String>{'schema_renderer', 'host_native'},
    capabilities: <String>['navigation.local'],
    scope: scope,
  );
}

void main() {
  group('本机页面 Navigation Adapter', () {
    test('合法注册进入隔离表', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      expect(adapter.size, 1);
      expect(adapter.routeIds, <String>['/me']);
    });

    test('routeId 必须以斜杠开头', () {
      expect(
        () => MobileNavigationAdapter().register(routeId: 'me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main'),
        throwsA(isA<NavigationAdapterException>().having((error) => error.code, 'code', 'invalid_route')),
      );
    });

    test('带查询串的 routeId 被拒绝', () {
      expect(
        () => MobileNavigationAdapter().register(routeId: '/me?tab=1', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main'),
        throwsA(isA<NavigationAdapterException>().having((error) => error.code, 'code', 'invalid_route')),
      );
    });

    test('重复 routeId 被拒绝', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      expect(
        () => adapter.register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main'),
        throwsA(isA<NavigationAdapterException>().having((error) => error.code, 'code', 'duplicate_route')),
      );
    });

    test('平台不一致的 descriptor 被拒绝', () {
      expect(
        () => MobileNavigationAdapter().register(routeId: '/me', descriptor: _descriptor(platform: 'android'), platform: 'ios', targetSurface: 'main'),
        throwsA(isA<NavigationAdapterException>().having((error) => error.code, 'code', 'platform_mismatch')),
      );
    });

    test('未声明的 surface 被拒绝', () {
      expect(
        () => MobileNavigationAdapter().register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'overlay'),
        throwsA(isA<NavigationAdapterException>().having((error) => error.code, 'code', 'surface_unsupported')),
      );
    });

    test('匹配时返回允许的本地路由', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      final decision = adapter.resolve(routeId: '/me', platform: 'ios', entryType: 'schema_renderer', surface: 'main', scope: 'global');
      expect(decision.allowed, isTrue);
      expect(decision.routeId, '/me');
      expect(decision.surface, 'main');
    });

    test('未注册路由不启动页面', () {
      final decision = MobileNavigationAdapter().resolve(routeId: '/ghost', platform: 'ios', entryType: 'schema_renderer', surface: 'main', scope: 'global');
      expect(decision.allowed, isFalse);
      expect(decision.code, 'unknown_route');
    });

    test('平台不匹配不启动页面', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      final decision = adapter.resolve(routeId: '/me', platform: 'android', entryType: 'schema_renderer', surface: 'main', scope: 'global');
      expect(decision.allowed, isFalse);
      expect(decision.code, 'platform_unsupported');
    });

    test('Web-only Provider 不启动 Flutter 页面', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      for (final entryType in <String>['web_module', 'mobile_web_runtime', 'external_web_ui']) {
        final decision = adapter.resolve(routeId: '/me', platform: 'ios', entryType: entryType, surface: 'main', scope: 'global');
        expect(decision.allowed, isFalse);
        expect(decision.code, 'web_only_provider');
      }
      expect(isWebOnlyNavigationEntry('WEB_MODULE'), isTrue);
    });

    test('跨 scope 引用被拒绝', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(scope: 'character:1'), platform: 'ios', targetSurface: 'main');
      final decision = adapter.resolve(routeId: '/me', platform: 'ios', entryType: 'schema_renderer', surface: 'main', scope: 'character:2');
      expect(decision.allowed, isFalse);
      expect(decision.code, 'cross_scope');
    });

    test('未声明的 entryType 被拒绝', () {
      final adapter = MobileNavigationAdapter()
        ..register(routeId: '/me', descriptor: _descriptor(), platform: 'ios', targetSurface: 'main');
      final decision = adapter.resolve(routeId: '/me', platform: 'ios', entryType: 'native_widget', surface: 'main', scope: 'global');
      expect(decision.allowed, isFalse);
      expect(decision.code, 'entry_unsupported');
    });

    test('异常文本保留错误码与 routeId', () {
      const error = NavigationAdapterException('invalid_route', 'bad', routeId: '/x');
      expect(error.toString(), contains('invalid_route'));
      expect(error.toString(), contains('/x'));
    });
  });
}
