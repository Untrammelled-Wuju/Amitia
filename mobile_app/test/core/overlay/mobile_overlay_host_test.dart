import 'package:amitia_app/core/native_bridge/native_bridge_platform_dispatcher.dart';
import 'package:amitia_app/core/overlay/mobile_overlay_host.dart';
import 'package:flutter_test/flutter_test.dart';

class _FakeNativeBridgeDispatcher implements NativeBridgePlatformDispatcher {
  final List<Map<String, dynamic>> requests = <Map<String, dynamic>>[];
  final Map<String, Map<String, dynamic> Function(Map<String, dynamic>)>
  handlers = <String, Map<String, dynamic> Function(Map<String, dynamic>)>{};

  @override
  Future<Map<String, dynamic>> execute(
    Map<String, dynamic> nativeRequest,
  ) async {
    requests.add(nativeRequest);
    final operation = (nativeRequest['operation'] ?? '').toString();
    final handler = handlers[operation];
    if (handler != null) {
      return handler(nativeRequest);
    }
    return <String, dynamic>{
      'protocolVersion': 1,
      'requestId': nativeRequest['requestId'],
      'status': 'success',
      'result': <String, dynamic>{},
    };
  }

  @override
  Stream<Map<String, dynamic>> get eventStream => const Stream.empty();

  @override
  Future<Map<String, dynamic>> health() async => <String, dynamic>{
    'ready': true,
  };

  @override
  void setBackendActionHandler(NativeBackendActionHandler? handler) {}
}

void main() {
  test('opens, updates, lists and closes overlays on Android', () async {
    final dispatcher = _FakeNativeBridgeDispatcher();
    dispatcher.handlers['system.overlay.create'] = (req) => <String, dynamic>{
      'status': 'success',
      'result': <String, dynamic>{
        'overlayId': 'ovl_widget_1',
        'visible': false,
        'touchable': true,
        'x': 24,
        'y': 48,
        'width': 320,
        'height': 180,
      },
    };
    dispatcher.handlers['system.overlay.show'] = (req) => <String, dynamic>{
      'status': 'success',
      'result': <String, dynamic>{
        'overlayId': 'ovl_widget_1',
        'visible': true,
        'touchable': true,
        'x': 24,
        'y': 48,
        'width': 320,
        'height': 180,
      },
    };
    dispatcher.handlers['system.overlay.update'] = (req) => <String, dynamic>{
      'status': 'success',
      'result': <String, dynamic>{
        'overlayId': 'ovl_widget_1',
        'visible': true,
        'touchable': false,
        'x': 50,
        'y': 60,
        'width': 320,
        'height': 180,
      },
    };
    dispatcher.handlers['system.overlay.list'] = (req) => <String, dynamic>{
      'status': 'success',
      'result': <String, dynamic>{
        'overlays': <Map<String, dynamic>>[
          <String, dynamic>{
            'overlayId': 'ovl_widget_1',
            'visible': true,
            'touchable': false,
            'x': 50,
            'y': 60,
            'width': 320,
            'height': 180,
          },
        ],
      },
    };
    dispatcher.handlers['system.overlay.close'] = (req) => <String, dynamic>{
      'status': 'success',
      'result': <String, dynamic>{'closed': true, 'overlayId': 'ovl_widget_1'},
    };

    final host = MobileOverlayHost(
      dispatcher: dispatcher,
      androidSupportedOverride: true,
    );

    final opened = await host.executeOverlayCommand(<String, dynamic>{
      'operation': 'open',
      'overlayId': 'ovl_widget_1',
      'title': '状态卡片',
      'body': 'thinking',
      'bounds': <String, dynamic>{'x': 24, 'y': 48, 'width': 320, 'height': 180},
    }, extensionId: 'com.amitia/status-widget');
    expect(opened['overlayId'], 'ovl_widget_1');
    expect(opened['extensionId'], 'com.amitia/status-widget');
    expect(opened['visible'], isTrue);
    expect(
      dispatcher.requests.map((r) => r['operation']),
      <String>['system.overlay.create', 'system.overlay.show'],
    );

    final updated = await host.executeOverlayCommand(<String, dynamic>{
      'operation': 'update',
      'overlayId': 'ovl_widget_1',
      'clickThrough': true,
      'bounds': <String, dynamic>{'x': 50, 'y': 60},
    }, extensionId: 'com.amitia/status-widget');
    expect(updated['clickThrough'], isTrue);
    expect(updated['bounds'], <String, dynamic>{
      'x': 50,
      'y': 60,
      'width': 320,
      'height': 180,
    });

    final listed = await host.executeOverlayCommand(<String, dynamic>{
      'operation': 'list',
    });
    expect(listed['count'], 1);

    final closed = await host.executeOverlayCommand(<String, dynamic>{
      'operation': 'close',
      'overlayId': 'ovl_widget_1',
    });
    expect(closed['closed'], isTrue);
  });

  test('propagates native overlay error verbatim', () async {
    final dispatcher = _FakeNativeBridgeDispatcher();
    dispatcher.handlers['system.overlay.create'] = (req) => <String, dynamic>{
      'status': 'error',
      'error': <String, dynamic>{
        'code': 'OVERLAY_PERMISSION_DENIED',
        'message': 'overlay permission not granted',
      },
    };
    final host = MobileOverlayHost(
      dispatcher: dispatcher,
      androidSupportedOverride: true,
    );

    await expectLater(
      host.executeOverlayCommand(<String, dynamic>{
        'operation': 'open',
        'text': 'hello',
      }),
      throwsA(
        isA<StateError>().having(
          (e) => e.message,
          'message',
          allOf(
            contains('OVERLAY_PERMISSION_DENIED'),
            contains('overlay permission not granted'),
          ),
        ),
      ),
    );
  });

  test('fails explicitly on unsupported platforms', () async {
    final host = MobileOverlayHost(
      dispatcher: _FakeNativeBridgeDispatcher(),
      androidSupportedOverride: false,
    );

    await expectLater(
      host.executeOverlayCommand(<String, dynamic>{'operation': 'list'}),
      throwsA(isA<UnsupportedError>()),
    );
  });
}
