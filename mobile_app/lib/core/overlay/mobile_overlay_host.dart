import 'dart:io' show Platform;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../native_bridge/native_bridge_platform_dispatcher.dart';
import '../native_bridge/providers/native_bridge_relay_provider.dart';

final mobileOverlayHostProvider = Provider<MobileOverlayHost>((ref) {
  final dispatcher = ref.watch(nativeBridgePlatformDispatcherProvider);
  return MobileOverlayHost(dispatcher: dispatcher);
});

class MobileOverlayHost {
  MobileOverlayHost({
    required NativeBridgePlatformDispatcher dispatcher,
    bool? androidSupportedOverride,
  }) : _dispatcher = dispatcher,
       _androidSupportedOverride = androidSupportedOverride;

  final NativeBridgePlatformDispatcher _dispatcher;
  final bool? _androidSupportedOverride;
  int _requestSequence = 0;

  bool get isSupported {
    final override = _androidSupportedOverride;
    if (override != null) return override;
    return !kIsWeb && Platform.isAndroid;
  }

  Future<Map<String, dynamic>> executeOverlayCommand(
    Map<String, dynamic> payload, {
    String extensionId = '',
  }) async {
    if (!isSupported) {
      final osName = kIsWeb ? 'web' : Platform.operatingSystem;
      throw UnsupportedError(
        '当前平台（$osName）不支持系统级悬浮窗（host.overlay），请使用页内 ui.portal.overlay 槽位',
      );
    }

    final operation = (payload['operation'] ?? '').toString().trim();
    switch (operation) {
      case 'open':
        return _open(payload, extensionId: extensionId);
      case 'update':
        return _update(payload, extensionId: extensionId);
      case 'close':
        return _close(payload);
      case 'list':
        return _list();
      default:
        throw ArgumentError('不支持的 overlay 操作: $operation');
    }
  }

  Future<Map<String, dynamic>> status() => _invokeNative('system.overlay.status');

  Future<Map<String, dynamic>> requestPermission() =>
      _invokeNative('system.overlay.permission.request');

  Future<Map<String, dynamic>> _open(
    Map<String, dynamic> payload, {
    required String extensionId,
  }) async {
    final rawBounds = payload['bounds'];
    final bounds = rawBounds is Map
        ? Map<String, dynamic>.from(rawBounds)
        : const <String, dynamic>{};
    final x = _intValue(bounds['x'] ?? payload['x'], 0);
    final y = _intValue(bounds['y'] ?? payload['y'], 0);
    final width = _intValue(bounds['width'] ?? payload['width'], 280);
    final height = _intValue(bounds['height'] ?? payload['height'], 200);
    final title = (payload['title'] ?? '').toString();
    final body = (payload['body'] ?? payload['text'] ?? payload['url'] ?? '').toString();
    final imageUri = (payload['imageUri'] ?? '').toString();
    final opacity = _doubleValue(payload['opacity'], 1.0).clamp(0.2, 1.0);
    final clickThrough = payload['clickThrough'] == true;
    final visible = payload['visible'] != false;
    final explicitId = (payload['overlayId'] ?? '').toString().trim();

    final kind = (payload['kind'] ?? '').toString().trim().isNotEmpty
        ? (payload['kind'] ?? '').toString().trim()
        : imageUri.trim().isNotEmpty || title.trim().isNotEmpty
        ? 'card'
        : 'text';

    final created = await _invokeNative(
      'system.overlay.create',
      <String, dynamic>{
        if (explicitId.isNotEmpty) 'overlayId': explicitId,
        'kind': kind,
        'focusable': false,
        'touchable': !clickThrough,
        'draggable': true,
        'x': x,
        'y': y,
        'width': width,
        'height': height,
        'content': <String, dynamic>{
          if (title.isNotEmpty) 'title': title,
          if (body.isNotEmpty) 'body': body,
          if (body.isNotEmpty) 'text': body,
          if (imageUri.isNotEmpty) 'imageUri': imageUri,
          'alpha': opacity,
        },
      },
    );

    final overlayId = (created['overlayId'] ?? explicitId).toString().trim();
    var finalInfo = created;
    if (visible && overlayId.isNotEmpty) {
      finalInfo = await _invokeNative(
        'system.overlay.show',
        <String, dynamic>{'overlayId': overlayId},
      );
    }
    return _normalizeOverlayState(finalInfo, extensionId: extensionId);
  }

  Future<Map<String, dynamic>> _update(
    Map<String, dynamic> payload, {
    required String extensionId,
  }) async {
    final overlayId = (payload['overlayId'] ?? '').toString().trim();
    if (overlayId.isEmpty) {
      throw ArgumentError('overlayId is required');
    }
    final rawBounds = payload['bounds'];
    final bounds = rawBounds is Map
        ? Map<String, dynamic>.from(rawBounds)
        : const <String, dynamic>{};

    final updatePayload = <String, dynamic>{'overlayId': overlayId};
    if (bounds.containsKey('x') || payload.containsKey('x')) {
      updatePayload['x'] = _intValue(bounds['x'] ?? payload['x'], 0);
    }
    if (bounds.containsKey('y') || payload.containsKey('y')) {
      updatePayload['y'] = _intValue(bounds['y'] ?? payload['y'], 0);
    }
    if (bounds.containsKey('width') || payload.containsKey('width')) {
      updatePayload['width'] = _intValue(bounds['width'] ?? payload['width'], 280);
    }
    if (bounds.containsKey('height') || payload.containsKey('height')) {
      updatePayload['height'] = _intValue(bounds['height'] ?? payload['height'], 200);
    }
    if (payload.containsKey('clickThrough')) {
      updatePayload['touchable'] = payload['clickThrough'] != true;
    }

    final content = <String, dynamic>{};
    if (payload.containsKey('title')) content['title'] = payload['title'];
    if (payload.containsKey('body')) content['body'] = payload['body'];
    if (payload.containsKey('text')) content['text'] = payload['text'];
    if (payload.containsKey('url') && !payload.containsKey('body')) {
      content['body'] = payload['url'];
    }
    if (payload.containsKey('imageUri')) content['imageUri'] = payload['imageUri'];
    if (payload.containsKey('opacity')) {
      content['alpha'] = _doubleValue(payload['opacity'], 1.0).clamp(0.2, 1.0);
    }
    if (content.isNotEmpty) {
      updatePayload['content'] = content;
    }

    var updated = await _invokeNative('system.overlay.update', updatePayload);
    if (payload.containsKey('visible')) {
      updated = await _invokeNative(
        payload['visible'] == true ? 'system.overlay.show' : 'system.overlay.hide',
        <String, dynamic>{'overlayId': overlayId},
      );
    }
    return _normalizeOverlayState(updated, extensionId: extensionId);
  }

  Future<Map<String, dynamic>> _close(Map<String, dynamic> payload) async {
    final overlayId = (payload['overlayId'] ?? '').toString().trim();
    if (overlayId.isEmpty) {
      throw ArgumentError('overlayId is required');
    }
    return _invokeNative(
      'system.overlay.close',
      <String, dynamic>{'overlayId': overlayId},
    );
  }

  Future<Map<String, dynamic>> _list() async {
    final listed = await _invokeNative('system.overlay.list');
    final rawOverlays = listed['overlays'];
    final overlays = rawOverlays is List
        ? rawOverlays
            .whereType<Map>()
            .map((item) => _normalizeOverlayState(Map<String, dynamic>.from(item)))
            .toList()
        : const <Map<String, dynamic>>[];
    return <String, dynamic>{
      'overlays': overlays,
      'count': overlays.length,
    };
  }

  Future<Map<String, dynamic>> _invokeNative(
    String operation, [
    Map<String, dynamic> payload = const <String, dynamic>{},
  ]) async {
    final response = await _dispatcher.execute(<String, dynamic>{
      'protocolVersion': 1,
      'requestId': 'ovl_${DateTime.now().microsecondsSinceEpoch}_${++_requestSequence}',
      'operation': operation,
      'payload': payload,
    });
    final status = (response['status'] ?? '').toString().trim();
    if (status == 'error') {
      final rawError = response['error'];
      if (rawError is Map) {
        final code = (rawError['code'] ?? 'OVERLAY_ERROR').toString().trim();
        final message = (rawError['message'] ?? rawError.toString()).toString().trim();
        throw StateError('$code: $message');
      }
      throw StateError(rawError?.toString() ?? 'native overlay error');
    }
    final result = response['result'];
    if (result is Map<String, dynamic>) return result;
    if (result is Map) return Map<String, dynamic>.from(result);
    return <String, dynamic>{};
  }

  static Map<String, dynamic> _normalizeOverlayState(
    Map<String, dynamic> info, {
    String extensionId = '',
  }) {
    return <String, dynamic>{
      'overlayId': (info['overlayId'] ?? '').toString(),
      if (extensionId.isNotEmpty) 'extensionId': extensionId,
      'visible': info['visible'] == true,
      'alwaysOnTop': true,
      'clickThrough': info['touchable'] == false,
      'bounds': <String, dynamic>{
        'x': info['x'] ?? 0,
        'y': info['y'] ?? 0,
        'width': info['width'] ?? 0,
        'height': info['height'] ?? 0,
      },
      'nativeOverlay': info,
    };
  }

  static int _intValue(Object? value, int fallback) {
    if (value is int) return value;
    if (value is num) return value.round();
    if (value is String) return int.tryParse(value.trim()) ?? fallback;
    return fallback;
  }

  static double _doubleValue(Object? value, double fallback) {
    if (value is double) return value;
    if (value is num) return value.toDouble();
    if (value is String) return double.tryParse(value.trim()) ?? fallback;
    return fallback;
  }
}
