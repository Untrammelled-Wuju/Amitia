import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';

import '../backend_transport/backend_service_api.dart';
import '../backend_transport/role_management_target.dart';
import '../ui_runtime/ui_client_info.dart';
import '../ui_runtime/ui_runtime_invalidation.dart';

Stream<Map<String, dynamic>> decodeConversationUIEventStream(
  Stream<List<int>> source,
) async* {
  var buffer = '';
  const maxBytes = 4 * 1024 * 1024;
  await for (final chunk in source.transform(utf8.decoder)) {
    buffer += chunk;
    if (utf8.encode(buffer).length > maxBytes) {
      throw StateError('会话事件数据超出接收上限');
    }
    while (true) {
      final boundary = RegExp(r'\r?\n\r?\n').firstMatch(buffer);
      if (boundary == null) break;
      final frame = buffer.substring(0, boundary.start);
      buffer = buffer.substring(boundary.end);
      var eventType = 'message';
      final data = <String>[];
      for (final line in const LineSplitter().convert(frame)) {
        if (line.startsWith('event:')) {
          eventType = line.substring(6).trim();
        } else if (line.startsWith('data:')) {
          data.add(line.substring(5).trimLeft());
        }
      }
      if (data.isEmpty) continue;
      final decoded = jsonDecode(data.join('\n'));
      if (eventType == 'stream_error') {
        throw StateError('会话事件流返回错误: $decoded');
      }
      if (eventType != 'conversation_ui_event') continue;
      if (decoded is! Map) {
        throw StateError('会话事件格式无效: $decoded');
      }
      final record = Map<String, dynamic>.from(decoded);
      final sequence = (record['sequence'] as num?)?.toInt() ?? 0;
      final eventId = (record['eventId'] ?? '').toString().trim();
      if (sequence <= 0 || eventId.isEmpty || record['payload'] is! Map) {
        throw StateError('会话事件字段无效: $record');
      }
      yield record;
    }
  }
}

class ExtensionCenterCard {
  final String extensionId;
  final String installationId;
  final int generation;
  final String displayName;
  final String description;
  final String version;
  final String status;
  final bool enabled;
  final bool updateAvailable;
  final bool rollbackAvailable;
  final String? latestVersion;
  final String trust;
  final String? permissionRisk;
  final String source;
  final bool systemManaged;
  final bool devMode;
  final List<String> permissions;
  final List<String> missingPermissions;
  final List<Map<String, dynamic>> actions;
  final List<Map<String, dynamic>> diagnostics;
  final List<String> contributionTags;
  final List<String> platforms;
  final String? installedAt;
  final String? updatedAt;

  ExtensionCenterCard({
    required this.extensionId,
    required this.installationId,
    required this.generation,
    required this.displayName,
    required this.description,
    required this.version,
    required this.status,
    required this.enabled,
    required this.updateAvailable,
    required this.rollbackAvailable,
    this.latestVersion,
    required this.trust,
    this.permissionRisk,
    required this.source,
    required this.systemManaged,
    required this.devMode,
    required this.permissions,
    required this.missingPermissions,
    required this.actions,
    required this.diagnostics,
    required this.contributionTags,
    required this.platforms,
    this.installedAt,
    this.updatedAt,
  });

  factory ExtensionCenterCard.fromJson(Map<String, dynamic> json) {
    return ExtensionCenterCard(
      extensionId: (json['extensionId'] ?? '').toString(),
      installationId: (json['installationId'] ?? '').toString(),
      generation: (json['generation'] as num?)?.toInt() ?? 0,
      displayName: (json['displayName'] ?? '').toString(),
      description: (json['description'] ?? '').toString(),
      version: (json['version'] ?? '').toString(),
      status: (json['status'] ?? '').toString(),
      enabled: (json['enabled'] as bool?) ?? false,
      updateAvailable: json['updateAvailable'] == true,
      rollbackAvailable: json['rollbackAvailable'] == true,
      latestVersion: json['latestVersion'] as String?,
      trust: (json['trust'] ?? 'untrusted').toString(),
      permissionRisk: json['permissionRisk'] as String?,
      source: (json['source'] ?? '').toString(),
      systemManaged: json['systemManaged'] == true,
      devMode: json['devMode'] == true,
      permissions: ((json['permissions'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      missingPermissions: ((json['missingPermissions'] as List?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      actions: ((json['actions'] as List?) ?? const [])
          .whereType<Map>()
          .map((e) => Map<String, dynamic>.from(e))
          .toList(),
      diagnostics: ((json['diagnostics'] as List?) ?? const [])
          .whereType<Map>()
          .map((e) => Map<String, dynamic>.from(e))
          .toList(),
      contributionTags: ((json['contributionTags'] as List?) ?? [])
          .map((e) => e.toString())
          .toList(),
      platforms: ((json['platforms'] as List?) ?? [])
          .map((e) => e.toString())
          .toList(),
      installedAt: json['installedAt'] as String?,
      updatedAt: json['updatedAt'] as String?,
    );
  }
}

class ExtensionCenterView {
  final List<ExtensionCenterCard> installed;
  final List<ExtensionCenterCard> discover;
  final List<ExtensionCenterCard> localImports;
  final List<ExtensionCenterCard> dev;
  final List<ExtensionCenterCard> updates;
  final List<ExtensionCenterCard> needsAction;
  final DateTime? generatedAt;
  final bool partial;
  final List<Map<String, dynamic>> errors;

  ExtensionCenterView({
    required this.installed,
    required this.discover,
    required this.localImports,
    required this.dev,
    required this.updates,
    required this.needsAction,
    this.generatedAt,
    required this.partial,
    required this.errors,
  });

  factory ExtensionCenterView.fromJson(Map<String, dynamic> json) {
    return ExtensionCenterView(
      installed: ((json['installed'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
      discover: ((json['discover'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
      localImports: ((json['localImports'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
      dev: ((json['dev'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
      updates: ((json['updates'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
      generatedAt: DateTime.tryParse((json['generatedAt'] ?? '').toString()),
      partial: json['partial'] == true,
      errors: ((json['errors'] as List?) ?? const [])
          .whereType<Map>()
          .map((e) => Map<String, dynamic>.from(e))
          .toList(),
      needsAction: ((json['needsAction'] as List?) ?? [])
          .map((e) => ExtensionCenterCard.fromJson(e as Map<String, dynamic>))
          .toList(),
    );
  }

  List<ExtensionCenterCard> get all => [
    ...installed,
    ...discover,
    ...localImports,
    ...dev,
    ...updates,
    ...needsAction,
  ];
}

class WorkflowApiTarget {
  final String location;
  final String deviceId;

  const WorkflowApiTarget._(this.location, [this.deviceId = '']);
  const WorkflowApiTarget.local() : this._('local');
  const WorkflowApiTarget.cloud() : this._('cloud');
  const WorkflowApiTarget.device(String deviceId) : this._('device', deviceId);

  bool get isDevice => location == 'device';
  bool get isCloud => location == 'cloud';
  bool get isLocal => location == 'local';
}

class ExtensionService {
  final BackendServiceApi _api;
  final RoleManagementTarget? Function()? agentSkillTarget;

  ExtensionService(this._api, {this.agentSkillTarget});

  Map<String, String>? get _agentSkillHeaders =>
      withRoleManagementTarget(null, agentSkillTarget?.call());

  Future<Map<String, dynamic>> getUISnapshot(
    String platform, {
    String deviceId = '',
  }) async {
    final client = currentUIClientInfo();
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/ui/snapshot',
      queryParameters: {
        'platform': platform,
        if (deviceId.isNotEmpty) 'deviceId': deviceId,
        ...client.toQueryParameters(),
      },
    );
    return resp ?? <String, dynamic>{};
  }

  Future<List<Map<String, dynamic>>> getConversationUIEvents(
    String conversationId, {
    int limit = 2000,
    int offset = 0,
  }) async {
    final id = conversationId.trim();
    if (id.isEmpty) return const <Map<String, dynamic>>[];
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/events/conversation-ui/${Uri.encodeComponent(id)}',
      queryParameters: {
        'limit': limit.clamp(1, 5000),
        'offset': offset < 0 ? 0 : offset,
      },
    );
    return ((resp?['items'] as List?) ?? const <dynamic>[])
        .whereType<Map>()
        .map((item) => item.cast<String, dynamic>())
        .toList(growable: false);
  }

  Future<List<Map<String, dynamic>>> getConversationUIEventsAfterSequence(
    String conversationId, {
    int afterSequence = 0,
    int limit = 2000,
  }) async {
    final id = conversationId.trim();
    if (id.isEmpty) return const <Map<String, dynamic>>[];
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/events/conversation-ui/${Uri.encodeComponent(id)}',
      queryParameters: {
        'limit': limit.clamp(1, 5000),
        'afterSequence': afterSequence < 0 ? 0 : afterSequence,
      },
    );
    return ((resp?['items'] as List?) ?? const <dynamic>[])
        .whereType<Map>()
        .map((item) => item.cast<String, dynamic>())
        .toList(growable: false);
  }

  Future<Stream<Map<String, dynamic>>> conversationUIEvents(
    String conversationId, {
    required int afterSequence,
    required CancelToken cancelToken,
  }) async {
    final id = conversationId.trim();
    if (id.isEmpty) return const Stream<Map<String, dynamic>>.empty();
    final stream = await _api.getStream(
      '/api/extensions/events/conversation-ui/${Uri.encodeComponent(id)}/stream',
      queryParameters: {'afterSequence': afterSequence < 0 ? 0 : afterSequence},
      headers: const {'Accept': 'text/event-stream'},
      cancelToken: cancelToken,
    );
    return decodeConversationUIEventStream(stream);
  }

  Future<Map<String, dynamic>> registerUIHostSession({
    required String hostClientId,
    required String deviceId,
    required String platform,
    String windowId = 'main',
    List<String> features = const <String>[
      'ui.notify',
      'ui.dialog',
      'ui.navigate',
      'ui.style',
    ],
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/ui/host-session',
          data: <String, dynamic>{
            'hostClientId': hostClientId.trim(),
            'deviceId': deviceId.trim(),
            'platform': platform.trim(),
            'windowId': windowId.trim(),
            'features': features,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<void> heartbeatUIHostSession({
    required String hostClientId,
    required String hostSessionId,
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/host-session/heartbeat',
      data: <String, dynamic>{
        'hostClientId': hostClientId.trim(),
        'hostSessionId': hostSessionId.trim(),
      },
    );
  }

  Future<void> disconnectUIHostSession({
    required String hostClientId,
    required String hostSessionId,
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/host-session/disconnect',
      data: <String, dynamic>{
        'hostClientId': hostClientId.trim(),
        'hostSessionId': hostSessionId.trim(),
      },
    );
  }

  Future<void> sendUINavigationResponse({
    required String requestId,
    required String hostClientId,
    required String hostSessionId,
    required String route,
    required String error,
    String deviceId = '',
    int revision = 0,
    String restoredRoute = '',
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/navigation-response',
      data: <String, dynamic>{
        'requestId': requestId,
        'hostClientId': hostClientId,
        'hostSessionId': hostSessionId,
        'route': route,
        'error': error,
        if (deviceId.trim().isNotEmpty) 'deviceId': deviceId.trim(),
        if (revision > 0) 'revision': revision,
        if (restoredRoute.trim().isNotEmpty) 'restoredRoute': restoredRoute.trim(),
      },
    );
  }

  Future<void> sendUIDialogResponse({
    required String dialogId,
    required String result,
    String hostClientId = '',
    String hostSessionId = '',
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/dialog-response',
      data: <String, dynamic>{
        'dialogId': dialogId.trim(),
        'result': result,
        if (hostClientId.trim().isNotEmpty) 'hostClientId': hostClientId.trim(),
        if (hostSessionId.trim().isNotEmpty)
          'hostSessionId': hostSessionId.trim(),
      },
    );
  }

  Future<void> sendClientRuntimeResponse({
    required String commandId,
    required String hostClientId,
    required String hostSessionId,
    Map<String, dynamic> result = const <String, dynamic>{},
    String error = '',
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/client-runtime-response',
      data: <String, dynamic>{
        'commandId': commandId.trim(),
        'hostClientId': hostClientId.trim(),
        'hostSessionId': hostSessionId.trim(),
        'result': result,
        'error': error.trim(),
      },
    );
  }

  Future<void> sendUIOverlayResponse({
    required String requestId,
    required String hostClientId,
    required String hostSessionId,
    Map<String, dynamic> data = const <String, dynamic>{},
    String error = '',
  }) async {
    await _api.post<Map<String, dynamic>>(
      '/api/extensions/ui/overlay-response',
      data: <String, dynamic>{
        'requestId': requestId.trim(),
        'hostClientId': hostClientId.trim(),
        'hostSessionId': hostSessionId.trim(),
        'data': data,
        'error': error.trim(),
      },
    );
  }

  Future<Map<String, dynamic>> getClientRuntimeSessionState(
    String conversationId,
  ) async {
    final id = conversationId.trim();
    if (id.isEmpty) {
      return const <String, dynamic>{
        'conversationId': '',
        'revision': 0,
        'packages': <dynamic>[],
      };
    }
    return await _api.get<Map<String, dynamic>>(
          '/api/extensions/ui/client-runtime-state',
          queryParameters: {'conversationId': id},
        ) ??
        <String, dynamic>{
          'conversationId': id,
          'revision': 0,
          'packages': <dynamic>[],
        };
  }

  Future<Map<String, dynamic>> acknowledgeClientRuntimeSessionState(
    String conversationId,
    int revision,
  ) async {
    final id = conversationId.trim();
    if (id.isEmpty) {
      return const <String, dynamic>{
        'conversationId': '',
        'revision': 0,
        'packages': <dynamic>[],
      };
    }
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/ui/client-runtime-session-ack',
          data: {'conversationId': id, 'revision': revision},
        ) ??
        <String, dynamic>{
          'conversationId': id,
          'revision': revision,
          'packages': <dynamic>[],
        };
  }

  Future<List<Map<String, dynamic>>> getUIProviders() async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/ui/providers',
    );
    return ((resp?['providers'] as List?) ?? const [])
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList();
  }

  Future<Map<String, dynamic>> getUIProfile({
    required String platform,
    String deviceId = '',
    String scope = 'space',
  }) async {
    final client = currentUIClientInfo();
    return await _api.get<Map<String, dynamic>>(
          '/api/extensions/ui/profile',
          queryParameters: {
            'platform': platform,
            'scope': scope,
            if (deviceId.isNotEmpty) 'deviceId': deviceId,
            ...client.toQueryParameters(),
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> updateUIProfile(
    Map<String, dynamic> profile, {
    required String platform,
    String deviceId = '',
    String scope = 'space',
  }) async {
    final client = currentUIClientInfo();
    return await _api.put<Map<String, dynamic>>(
          '/api/extensions/ui/profile',
          data: profile,
          queryParameters: {
            'platform': platform,
            'scope': scope,
            if (deviceId.isNotEmpty) 'deviceId': deviceId,
            ...client.toQueryParameters(),
          },
        ) ??
        <String, dynamic>{};
  }

  Future<void> deleteUIProfileOverride({
    required String platform,
    String deviceId = '',
    required String scope,
    int? revision,
  }) async {
    final client = currentUIClientInfo();
    await _api.delete(
      '/api/extensions/ui/profile',
      queryParameters: {
        'platform': platform,
        'scope': scope,
        if (deviceId.isNotEmpty) 'deviceId': deviceId,
        'revision': ?revision,
        ...client.toQueryParameters(),
      },
    );
  }

  Future<Map<String, dynamic>> getUISchema(
    String extensionId,
    String contributionId,
  ) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/ui/schema/${Uri.encodeComponent(extensionId)}/${Uri.encodeComponent(contributionId)}',
    );
    final document = resp?['document'];
    if (document is Map<String, dynamic>) return document;
    if (document is Map) return document.cast<String, dynamic>();
    throw StateError('UI schema document missing');
  }

  Future<Map<String, dynamic>> createSchemaUISession({
    required String contributionId,
    String characterId = '',
    String conversationId = '',
    String surface = 'mobile',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/ui/sessions',
          data: {
            'contributionId': contributionId,
            'surface': surface,
            if (characterId.trim().isNotEmpty)
              'characterId': characterId.trim(),
            if (conversationId.trim().isNotEmpty)
              'conversationId': conversationId.trim(),
          },
        ) ??
        <String, dynamic>{};
  }

  Future<dynamic> invokeSchemaUIBridgeMessage(
    String sessionId, {
    required String contributionId,
    required String origin,
    required int contractVersion,
    required String token,
    required int generation,
    required String nonce,
    required String method,
    Map<String, dynamic> payload = const <String, dynamic>{},
  }) async {
    final response =
        await _api.post<Map<String, dynamic>>(
          '/api/extensions/ui/sessions/${Uri.encodeComponent(sessionId)}/bridge',
          data: {
            'method': method,
            'contributionId': contributionId,
            'origin': origin,
            'contractVersion': contractVersion,
            'token': token,
            'generation': generation,
            'nonce': nonce,
            'payload': payload,
          },
        ) ??
        <String, dynamic>{};
    if (response['ok'] == false) {
      final error = response['error'];
      final message = error is Map
          ? (error['message'] ?? error['code'] ?? 'UI bridge request failed')
                .toString()
          : (error ?? 'UI bridge request failed').toString();
      throw StateError(message);
    }
    return response['result'];
  }

  Future<Map<String, dynamic>> invokeSchemaUIBridge(
    String sessionId, {
    required String contributionId,
    required String origin,
    required int contractVersion,
    required String token,
    required int generation,
    required String nonce,
    required String actionId,
    Map<String, dynamic> input = const <String, dynamic>{},
    Map<String, dynamic>? meta,
  }) async {
    final result = await invokeSchemaUIBridgeMessage(
      sessionId,
      contributionId: contributionId,
      origin: origin,
      contractVersion: contractVersion,
      token: token,
      generation: generation,
      nonce: nonce,
      method: 'ui.action.invoke',
      payload: {
        'action_id': actionId,
        'input': input,
        if (meta != null) 'meta': meta,
      },
    );
    if (result is Map<String, dynamic>) return result;
    if (result is Map) return result.cast<String, dynamic>();
    return <String, dynamic>{};
  }

  Future<void> revokeSchemaUISession(String sessionId) async {
    final id = sessionId.trim();
    if (id.isEmpty) return;
    await _api.delete('/api/extensions/ui/sessions/${Uri.encodeComponent(id)}');
  }

  Future<Map<String, dynamic>> createWebUISession(
    Map<String, dynamic> request,
  ) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extension/webui/session',
          data: request,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> invokeWebUIBridge(
    String sessionId,
    Map<String, dynamic> request,
  ) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extension/webui/bridge/${Uri.encodeComponent(sessionId)}',
          data: request,
        ) ??
        <String, dynamic>{};
  }

  Future<void> revokeWebUISession(String sessionId) async {
    await _api.delete(
      '/api/extension/webui/session/${Uri.encodeComponent(sessionId)}',
    );
  }

  Future<Map<String, dynamic>> openExtensionPage(
    String extensionId,
    String pageId, {
    Map<String, dynamic> params = const {},
    String scopeSnapshot = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/ui/open-page',
          data: {
            'extensionId': extensionId,
            'pageId': pageId,
            'params': params,
            if (scopeSnapshot.isNotEmpty) 'scopeSnapshot': scopeSnapshot,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> getExtensionPageSessionStatus(
    String sessionId,
  ) async {
    return await _api.get<Map<String, dynamic>>(
          '/api/extensions/ui/page-sessions/${Uri.encodeComponent(sessionId)}/status',
        ) ??
        <String, dynamic>{};
  }

  Future<void> closeExtensionPageSession(String sessionId) async {
    await _api.delete(
      '/api/extensions/ui/page-sessions/${Uri.encodeComponent(sessionId)}',
    );
  }

  Future<ExtensionCenterView> getExtensionCenterView() async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extension-center/view',
    );
    if (resp == null) {
      return ExtensionCenterView(
        installed: [],
        discover: [],
        localImports: [],
        dev: [],
        updates: [],
        needsAction: [],
        partial: false,
        errors: const [],
      );
    }
    return ExtensionCenterView.fromJson(resp);
  }

  Future<List<Map<String, dynamic>>> centerExtensions() async {
    final view = await getExtensionCenterView();
    final seen = <String>{};
    final items = view.all.where((card) => seen.add(card.extensionId));
    return items
        .map(
          (card) => <String, dynamic>{
            'name': card.displayName,
            'extensionId': card.extensionId,
            'version': card.version,
            'installationId': card.installationId.isEmpty
                ? card.extensionId
                : card.installationId,
            'state': card.status,
            'enablement': card.enabled ? 'enabled' : 'disabled',
            'systemManaged': card.systemManaged,
            'installedAt': card.installedAt,
            'updatedAt': card.updatedAt,
            'generation': card.generation,
            'updateAvailable': card.updateAvailable,
            'rollbackAvailable': card.rollbackAvailable,
            'latestVersion': card.latestVersion,
            'trust': card.trust,
            'permissionRisk': card.permissionRisk,
            'devMode': card.devMode,
          },
        )
        .toList(growable: false);
  }

  Future<Map<String, dynamic>> checkExtensionUpdate(String extensionId) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/updates/check',
          data: {'extensionId': extensionId},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> startExtensionUpdateDownload(
    String extensionId,
    String version,
  ) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/updates/downloads',
          data: {'extensionId': extensionId, 'version': version},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> extensionUpdateDownload(
    String downloadId,
  ) async {
    return await _api.get<Map<String, dynamic>>(
          '/api/extensions/updates/downloads/${Uri.encodeComponent(downloadId)}',
        ) ??
        <String, dynamic>{};
  }

  Future<void> cancelExtensionUpdateDownload(String downloadId) async {
    await _api.post(
      '/api/extensions/updates/downloads/${Uri.encodeComponent(downloadId)}/cancel',
    );
  }

  Future<Map<String, dynamic>> retryExtensionUpdateDownload(
    String downloadId,
  ) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/updates/downloads/${Uri.encodeComponent(downloadId)}/retry',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> previewExtensionUpdate(
    String extensionId,
    String downloadId, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/updates/previews',
          data: {
            'extensionId': extensionId,
            'downloadId': downloadId,
            'scopeType': scopeType,
            'scopeId': scopeId,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> commitPackagePreview(
    Map<String, dynamic> preview,
    Map<String, bool> confirmations, {
    String expectedExtensionId = '',
    String managementTarget = '',
  }) async {
    final sessionId = (preview['sessionId'] ?? '').toString();
    if (sessionId.isEmpty) throw StateError('预览会话无效');
    final targetExtensionId = expectedExtensionId.isEmpty
        ? (preview['currentVersion'] ?? '').toString().isNotEmpty
              ? (preview['id'] ?? '').toString()
              : ''
        : expectedExtensionId;
    final operationType = targetExtensionId.isEmpty ? 'install' : 'update';
    final idempotencyKey =
        'mobile-package-$operationType-${DateTime.now().microsecondsSinceEpoch}';
    final headers = <String, String>{
      if (managementTarget.isNotEmpty)
        'X-Amitia-Management-Target': managementTarget,
      'Idempotency-Key': idempotencyKey,
    };
    final confirmed = await _api.post<Map<String, dynamic>>(
      '/api/extensions/packages/previews/${Uri.encodeComponent(sessionId)}/confirm',
      data: {
        'scopeType': (preview['scopeType'] ?? 'global').toString(),
        'scopeId': (preview['scopeId'] ?? '').toString(),
        'confirmations': confirmations,
      },
      headers: headers,
    );
    final token = (confirmed?['confirmationToken'] ?? '').toString();
    if (token.isEmpty) throw StateError('更新确认令牌缺失');
    final result = await _api.post<Map<String, dynamic>>(
      targetExtensionId.isEmpty
          ? '/api/extensions/packages/operations/install'
          : '/api/extensions/packages/operations/update',
      data: {
        'sessionId': sessionId,
        'scopeType': (preview['scopeType'] ?? 'global').toString(),
        'scopeId': (preview['scopeId'] ?? '').toString(),
        'confirmationToken': token,
        if (targetExtensionId.isNotEmpty)
          'expectedExtensionId': targetExtensionId,
        'idempotencyKey': idempotencyKey,
      },
      headers: headers,
    );
    UIRuntimeInvalidationBus.notifyChanged();
    return result ?? <String, dynamic>{};
  }

  Future<Map<String, dynamic>> kernelPackageOperation(
    String operationId,
  ) async {
    return await _api.get<Map<String, dynamic>>(
          '/api/extensions/packages/operations/${Uri.encodeComponent(operationId)}',
        ) ??
        <String, dynamic>{};
  }

  Future<List<Map<String, dynamic>>> kernelPackageVersions(
    String extensionId,
  ) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/versions',
      queryParameters: {'extensionId': extensionId},
    );
    final items = resp?['items'];
    if (items is! List) return const [];
    return items
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList(growable: false);
  }

  Future<Map<String, dynamic>> previewPackageRollback(
    String extensionId,
    String version, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/versions/rollback/preview',
          data: {
            'extensionId': extensionId,
            'targetVersion': version,
            'scopeType': scopeType,
            'scopeId': scopeId,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> confirmPackageRollback(
    String extensionId,
    String version,
    Map<String, dynamic> preview,
    Map<String, bool> confirmations, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/versions/rollback/confirm',
          data: {
            'extensionId': extensionId,
            'targetVersion': version,
            'scopeType': scopeType,
            'scopeId': scopeId,
            'previewSessionId': (preview['previewSessionId'] ?? '').toString(),
            'confirmations': confirmations,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> executePackageRollback(
    String extensionId,
    String version,
    String confirmationToken, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    final result =
        await _api.post<Map<String, dynamic>>(
          '/api/extensions/versions/rollback',
          data: {
            'extensionId': extensionId,
            'targetVersion': version,
            'scopeType': scopeType,
            'scopeId': scopeId,
            'confirmationToken': confirmationToken,
          },
        ) ??
        <String, dynamic>{};
    UIRuntimeInvalidationBus.notifyChanged();
    return result;
  }

  Future<Map<String, dynamic>> extensionCenterDetail(String id) async {
    return await _api.get<Map<String, dynamic>>(
          '/api/extension-center/extension',
          queryParameters: {'id': id},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> setKernelExtensionPermission(
    String id,
    String permission,
    bool granted,
  ) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/kernel/extensions/permissions',
          data: {
            'extensionId': id,
            'permission': permission,
            'granted': granted,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<void> pauseKernelExtension(String id) async {
    await _api.post(
      '/api/extensions/kernel/extensions/pause',
      data: {'id': id},
    );
    UIRuntimeInvalidationBus.notifyChanged();
  }

  Future<void> setKernelExtensionEnabled(String id, bool enabled) async {
    await _api.post(
      enabled
          ? '/api/extensions/kernel/extensions/enable'
          : '/api/extensions/kernel/extensions/disable',
      data: {'id': id},
    );
    UIRuntimeInvalidationBus.notifyChanged();
  }

  Future<Map<String, dynamic>> previewKernelUninstall(
    String id, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/kernel/extensions/uninstall/preview',
          data: {'extensionId': id, 'scopeType': scopeType, 'scopeId': scopeId},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> confirmKernelUninstall(
    String id,
    Map<String, bool> confirmations, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '/api/extensions/kernel/extensions/uninstall/confirm',
          data: {
            'extensionId': id,
            'scopeType': scopeType,
            'scopeId': scopeId,
            'confirmations': confirmations,
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> uninstallKernelExtension(
    String id,
    String confirmationToken, {
    String scopeType = 'global',
    String scopeId = '',
  }) async {
    final result =
        await _api.post<Map<String, dynamic>>(
          '/api/extensions/kernel/extensions/uninstall',
          data: {
            'extensionId': id,
            'scopeType': scopeType,
            'scopeId': scopeId,
            'confirmationToken': confirmationToken,
          },
        ) ??
        <String, dynamic>{};
    UIRuntimeInvalidationBus.notifyChanged();
    return result;
  }

  Future<List<Map<String, dynamic>>> agentSkills({
    int page = 1,
    int pageSize = 100,
    String query = '',
  }) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/kernel/agent-skills',
      queryParameters: {
        'page': page,
        'pageSize': pageSize,
        if (query.isNotEmpty) 'query': query,
      },
      headers: _agentSkillHeaders,
    );
    final items = resp?['items'];
    if (items is! List) return const [];
    return items
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList(growable: false);
  }

  Future<bool> enableAgentSkill(String id) async {
    await _api.post(
      '/api/extensions/kernel/agent-skills/$id/enable',
      headers: _agentSkillHeaders,
    );
    return true;
  }

  Future<bool> disableAgentSkill(String id) async {
    await _api.post(
      '/api/extensions/kernel/agent-skills/$id/disable',
      headers: _agentSkillHeaders,
    );
    return true;
  }

  Future<bool> removeAgentSkill(String id) async {
    await _api.delete(
      '/api/extensions/kernel/agent-skills/$id',
      headers: _agentSkillHeaders,
    );
    return true;
  }

  Future<List<Map<String, dynamic>>> workshopSessions({
    int page = 1,
    int pageSize = 100,
    String status = '',
    String characterId = '',
  }) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions',
      queryParameters: {
        'page': page,
        'pageSize': pageSize,
        if (status.trim().isNotEmpty) 'status': status.trim(),
        if (characterId.trim().isNotEmpty) 'characterId': characterId.trim(),
      },
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList(growable: false);
  }

  Future<Map<String, dynamic>?> createWorkshopSession({
    required String requirement,
    String characterId = '',
  }) {
    return _api.post<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions',
      data: {
        'requirement': requirement.trim(),
        if (characterId.trim().isNotEmpty) 'characterId': characterId.trim(),
      },
    );
  }

  Future<Map<String, dynamic>?> getWorkshopSession(String id) {
    return _api.get<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}',
    );
  }

  Future<void> archiveWorkshopSession(String id) {
    return _api.delete(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}',
    );
  }

  Future<List<Map<String, dynamic>>> workshopRevisions(String id) async {
    final resp = await _api.get<dynamic>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions',
    );
    dynamic items = resp;
    if (items is Map && items['items'] is List) items = items['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList(growable: false);
  }

  Future<Map<String, dynamic>?> getWorkshopRevision(String id, int revision) {
    return _api.get<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions/$revision',
    );
  }

  Future<Map<String, dynamic>?> generateWorkshopDraft(
    String id, {
    String requirement = '',
  }) {
    return _api.post<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/generate',
      data: requirement.trim().isEmpty
          ? const <String, dynamic>{}
          : <String, dynamic>{'requirement': requirement.trim()},
    );
  }

  Future<Map<String, dynamic>?> validateWorkshopRevision(
    String id,
    int revision,
  ) {
    return _api.post<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions/$revision/validate',
    );
  }

  Future<void> confirmWorkshopPermissions({
    required String id,
    required int revision,
    required String workflowChecksum,
    required List<String> capabilities,
    List<String> confirmedHighRisk = const <String>[],
    bool production = false,
  }) async {
    await _api.post(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions/$revision/permissions/confirm',
      data: {
        'workflowChecksum': workflowChecksum,
        'capabilities': capabilities,
        'confirmedHighRisk': confirmedHighRisk,
        'production': production,
      },
    );
  }

  Future<Map<String, dynamic>?> testWorkshopRevision({
    required String id,
    required int revision,
    String mode = 'dry_run',
    bool controlledLiveConfirmed = false,
  }) {
    return _api.post<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions/$revision/test',
      data: {'mode': mode, 'controlledLiveConfirmed': controlledLiveConfirmed},
    );
  }

  Future<Map<String, dynamic>?> installWorkshopRevision(
    String id,
    int revision,
  ) async {
    final result = await _api.post<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/revisions/$revision/install',
    );
    UIRuntimeInvalidationBus.notifyChanged();
    return result;
  }

  Future<List<Map<String, dynamic>>> workshopTests(String id) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/workshop/sessions/${Uri.encodeComponent(id)}/tests',
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList(growable: false);
  }

  // ---- Extension Kernel Workflow V2 ----
  String _workflowBase(WorkflowApiTarget target) {
    if (target.isLocal) return '/api/local/workflows';
    if (target.isDevice) {
      final deviceId = target.deviceId.trim();
      if (deviceId.isEmpty) {
        throw StateError('device workflow target requires deviceId');
      }
      return '/api/extensions/workflow-devices/${Uri.encodeComponent(deviceId)}/workflows';
    }
    return '/api/extensions/workflows';
  }

  String _workflowRunBase(WorkflowApiTarget target) {
    if (target.isLocal) return '/api/local/workflow-runs';
    if (target.isDevice) {
      final deviceId = target.deviceId.trim();
      if (deviceId.isEmpty) {
        throw StateError('device workflow target requires deviceId');
      }
      return '/api/extensions/workflow-devices/${Uri.encodeComponent(deviceId)}/runs';
    }
    return '/api/extensions/workflow-runs';
  }

  String _workflowSyncBase(WorkflowApiTarget target) {
    // Remote device mutations are mirrored as account-level workflow events in
    // Cloud Core; the local target reads the device-local durable outbox.
    return target.isLocal
        ? '/api/local/workflows/sync-events'
        : '/api/extensions/workflows/sync-events';
  }

  WorkflowApiTarget _kernelWorkflowTarget(
    WorkflowApiTarget target,
    String feature,
  ) {
    if (target.isDevice) {
      throw StateError(
        '$feature is not exposed through the remote device control plane',
      );
    }
    return target;
  }

  int? _workflowRevision(Map<String, dynamic>? definition) {
    final installation = definition?['installation'];
    if (installation is! Map) return null;
    final value = installation['revision'];
    if (value is int && value > 0) return value;
    return int.tryParse(value?.toString() ?? '');
  }

  Future<List<Map<String, dynamic>>> workflowDevices() async {
    final resp = await _api.get<Map<String, dynamic>>(
      '/api/extensions/workflow-devices',
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.map((k, v) => MapEntry(k.toString(), v)))
        .toList(growable: false);
  }

  Future<List<Map<String, dynamic>>> workflowTriggerCapabilities({
    required WorkflowApiTarget target,
  }) async {
    if (target.isCloud) return const <Map<String, dynamic>>[];
    final path = target.isLocal
        ? '/api/local/workflows/trigger-capabilities'
        : '/api/extensions/workflow-devices/${Uri.encodeComponent(target.deviceId.trim())}/trigger-capabilities';
    final resp = await _api.get<Map<String, dynamic>>(path);
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.map((k, v) => MapEntry(k.toString(), v)))
        .toList(growable: false);
  }

  Future<List<Map<String, dynamic>>> workflowTriggerAppCatalog({
    required WorkflowApiTarget target,
  }) async {
    if (target.isCloud) return const <Map<String, dynamic>>[];
    final path = target.isLocal
        ? '/api/local/workflows/trigger-app-catalog'
        : '/api/extensions/workflow-devices/${Uri.encodeComponent(target.deviceId.trim())}/trigger-app-catalog';
    final resp = await _api.get<Map<String, dynamic>>(path);
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.map((k, v) => MapEntry(k.toString(), v)))
        .toList(growable: false);
  }

  Future<List<Map<String, dynamic>>> workflowTriggerWakeConfigs({
    required WorkflowApiTarget target,
  }) async {
    if (target.isCloud) return const <Map<String, dynamic>>[];
    final path = target.isLocal
        ? '/api/local/workflows/trigger-wake-configs'
        : '/api/extensions/workflow-devices/${Uri.encodeComponent(target.deviceId.trim())}/trigger-wake-configs';
    final resp = await _api.get<Map<String, dynamic>>(path);
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.map((k, v) => MapEntry(k.toString(), v)))
        .toList(growable: false);
  }

  Future<Map<String, dynamic>> createWorkflowWakeConfig({
    required WorkflowApiTarget target,
    required String name,
    required List<String> phrases,
    String locale = 'zh-CN',
    double threshold = 0.85,
    int cooldownMs = 2000,
    String backend = 'local',
    String modelResourceUri = '',
  }) async {
    if (target.isCloud) {
      throw StateError(
        'Wake config requires a local or device workflow target',
      );
    }
    final path = target.isLocal
        ? '/api/local/workflows/trigger-wake-configs'
        : '/api/extensions/workflow-devices/${Uri.encodeComponent(target.deviceId.trim())}/trigger-wake-configs';
    return await _api.post<Map<String, dynamic>>(
          path,
          data: <String, dynamic>{
            'name': name.trim(),
            'phrases': phrases
                .map((value) => value.trim())
                .where((value) => value.isNotEmpty)
                .toList(growable: false),
            'locale': locale.trim(),
            'threshold': threshold,
            'cooldownMs': cooldownMs,
            'backend': backend.trim(),
            if (modelResourceUri.trim().isNotEmpty)
              'modelResourceUri': modelResourceUri.trim(),
          },
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> createWorkflowTaskerSecret({
    required WorkflowApiTarget target,
  }) async {
    if (target.isCloud) {
      throw StateError(
        'Tasker trigger secret requires a local or device workflow target',
      );
    }
    final path = target.isLocal
        ? '/api/local/workflows/trigger-secrets/tasker'
        : '/api/extensions/workflow-devices/${Uri.encodeComponent(target.deviceId.trim())}/trigger-secrets/tasker';
    return await _api.post<Map<String, dynamic>>(
          path,
          data: const <String, dynamic>{},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> workflowSyncEvents({
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
    int? afterCursor,
    int limit = 200,
  }) async {
    final resp = await _api.get<Map<String, dynamic>>(
      _workflowSyncBase(target),
      queryParameters: <String, dynamic>{
        if (afterCursor != null && afterCursor >= 0) 'afterCursor': afterCursor,
        if (afterCursor != null && afterCursor >= 0)
          'limit': limit.clamp(1, 1000),
      },
    );
    final items = ((resp?['items'] as List?) ?? const <dynamic>[])
        .whereType<Map>()
        .map(
          (item) => item.map((key, value) => MapEntry(key.toString(), value)),
        )
        .toList(growable: false);
    final rawCursor = resp?['cursor'];
    final cursor = rawCursor is int
        ? rawCursor
        : int.tryParse(rawCursor?.toString() ?? '') ?? (afterCursor ?? 0);
    return <String, dynamic>{'cursor': cursor, 'items': items};
  }

  Future<List<Map<String, dynamic>>> workflows({
    int limit = 100,
    int offset = 0,
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final resp = await _api.get<Map<String, dynamic>>(
      _workflowBase(target),
      queryParameters: target.isDevice
          ? null
          : {'limit': limit.clamp(1, 200), 'offset': offset < 0 ? 0 : offset},
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    final cached = resp?['cached'] == true;
    final offline = resp?['offline'] == true;
    return items
        .whereType<Map>()
        .map((raw) {
          final item = raw.map((k, v) => MapEntry(k.toString(), v));
          item['id'] ??= item['workflowId'];
          item['schemaVersion'] ??= 'workflow-v2';
          item['nodes'] ??= <dynamic>[];
          item['edges'] ??= <dynamic>[];
          item['triggers'] ??= <dynamic>[];
          item['callableByAgent'] ??= false;
          item['agentTool'] ??= <String, dynamic>{};
          item['cached'] = cached || item['cached'] == true;
          item['offline'] = offline || item['offline'] == true;
          return item;
        })
        .toList(growable: false);
  }

  Future<List<Map<String, dynamic>>> workflowCatalog({
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final resp = await _api.get<Map<String, dynamic>>(
      '${_workflowBase(target)}/catalog',
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList(growable: false);
  }

  Future<Map<String, dynamic>> generateWorkflowWithAI(
    String instruction, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'AI workflow generation');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/ai/generate',
          data: {'instruction': instruction},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> editWorkflowWithAI(
    String id,
    String instruction, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'AI workflow editing');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/ai/edit',
          data: {'instruction': instruction},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> repairWorkflowWithAI(
    String id, {
    String instruction = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'AI workflow repair');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/ai/repair',
          data: {'instruction': instruction},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> explainWorkflowWithAI(
    String id, {
    String instruction = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'AI workflow explanation');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/ai/explain',
          data: {'instruction': instruction},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> createWorkflow(
    Map<String, dynamic> definition, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.post<Map<String, dynamic>>(
          _workflowBase(target),
          data: definition,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> getWorkflow(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.get<Map<String, dynamic>>(
          '${_workflowBase(target)}/${Uri.encodeComponent(id)}',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> workflowAnalysis(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow analysis');
    return await _api.get<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/analysis',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> workflowStats(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow statistics');
    return await _api.get<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/stats',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> updateWorkflow(
    String id,
    Map<String, dynamic> definition, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
    int? expectedRevision,
  }) async {
    final revision = expectedRevision ?? _workflowRevision(definition);
    return await _api.put<Map<String, dynamic>>(
          '${_workflowBase(target)}/${Uri.encodeComponent(id)}',
          data: definition,
          queryParameters: revision != null && revision > 0
              ? {'expectedRevision': revision}
              : null,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> patchWorkflow(
    String id,
    Map<String, dynamic> patch, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
    int? expectedRevision,
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow patch');
    return await _api.patch<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}',
          data: patch,
          queryParameters: expectedRevision != null && expectedRevision > 0
              ? {'expectedRevision': expectedRevision}
              : null,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> exportWorkflow(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow export');
    return await _api.get<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/export',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> importWorkflow(
    Map<String, dynamic> payload, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow import');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/import',
          data: payload,
        ) ??
        <String, dynamic>{};
  }

  Future<List<Map<String, dynamic>>> workflowTemplates({
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow templates');
    final resp = await _api.get<Map<String, dynamic>>(
      '${_workflowBase(value)}/templates',
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList(growable: false);
  }

  Future<void> saveWorkflowTemplate(
    String id, {
    String name = '',
    String description = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow templates');
    await _api.post(
      '${_workflowBase(value)}/${Uri.encodeComponent(id)}/templates',
      data: {'name': name, 'description': description},
    );
  }

  Future<Map<String, dynamic>> instantiateWorkflowTemplate(
    String templateId, {
    String name = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow templates');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/templates/${Uri.encodeComponent(templateId)}/instantiate',
          data: {'name': name},
        ) ??
        <String, dynamic>{};
  }

  Future<void> deleteWorkflowTemplate(
    String templateId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow templates');
    await _api.delete(
      '${_workflowBase(value)}/templates/${Uri.encodeComponent(templateId)}',
    );
  }

  Future<List<Map<String, dynamic>>> workflowRevisions(
    String id, {
    int limit = 50,
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow revisions');
    final resp = await _api.get<Map<String, dynamic>>(
      '${_workflowBase(value)}/${Uri.encodeComponent(id)}/revisions',
      queryParameters: {'limit': limit.clamp(1, 100)},
    );
    final items = resp?['items'];
    if (items is! List) return const <Map<String, dynamic>>[];
    return items
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList(growable: false);
  }

  Future<Map<String, dynamic>> createWorkflowRevision(
    String id, {
    String note = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow revisions');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/revisions',
          data: {'note': note},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> rollbackWorkflowRevision(
    String id,
    String revisionId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
    int? expectedRevision,
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow revisions');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/revisions/${Uri.encodeComponent(revisionId)}/rollback',
          queryParameters: expectedRevision != null && expectedRevision > 0
              ? {'expectedRevision': expectedRevision}
              : null,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> duplicateWorkflow(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow duplication');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/${Uri.encodeComponent(id)}/duplicate',
        ) ??
        <String, dynamic>{};
  }

  Future<void> deleteWorkflow(
    String id, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    await _api.delete('${_workflowBase(target)}/${Uri.encodeComponent(id)}');
  }

  Future<Map<String, dynamic>> setWorkflowEnabled(
    String id,
    bool enabled, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
    int? expectedRevision,
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(target)}/${Uri.encodeComponent(id)}/${enabled ? 'enable' : 'disable'}',
          queryParameters: expectedRevision != null && expectedRevision > 0
              ? {'expectedRevision': expectedRevision}
              : null,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> validateWorkflow(
    Map<String, dynamic> definition, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow validation');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/validate',
          data: definition,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> runWorkflow(
    String id, {
    Map<String, dynamic> input = const {},
    bool wait = false,
    String mode = 'live',
    List<Map<String, dynamic>> mocks = const <Map<String, dynamic>>[],
    List<String> approvedSideEffects = const <String>[],
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final payload = <String, dynamic>{
      'input': input,
      if (!target.isDevice) 'wait': wait,
      if (mode.isNotEmpty && mode != 'live') 'mode': mode,
      if (mocks.isNotEmpty) 'mocks': mocks,
      if (approvedSideEffects.isNotEmpty)
        'approvedSideEffects': approvedSideEffects,
    };
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(target)}/${Uri.encodeComponent(id)}/run',
          data: payload,
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> workflowRuns(
    String id, {
    int limit = 50,
    int offset = 0,
    String status = '',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.get<Map<String, dynamic>>(
          '${_workflowBase(target)}/${Uri.encodeComponent(id)}/runs',
          queryParameters: {
            'limit': limit.clamp(1, 200),
            'offset': offset < 0 ? 0 : offset,
            if (status.isNotEmpty) 'status': status,
          },
        ) ??
        <String, dynamic>{'items': <dynamic>[], 'total': 0};
  }

  Future<Map<String, dynamic>> getWorkflowRun(
    String runId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.get<Map<String, dynamic>>(
          '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}',
        ) ??
        <String, dynamic>{};
  }

  Future<void> cancelWorkflowRun(
    String runId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    await _api.post(
      '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/cancel',
    );
  }

  Future<void> pauseWorkflowRun(
    String runId, {
    String reason = 'Paused from Creative Workshop',
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    await _api.post(
      '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/pause',
      data: {'reason': reason},
    );
  }

  Future<void> resumeWorkflowRun(
    String runId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    await _api.post(
      '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/resume',
    );
  }

  Future<Map<String, dynamic>> confirmWorkflowRun(
    String runId,
    List<String> nodeIds, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/confirm',
          data: <String, dynamic>{'nodeIds': nodeIds},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> rerunWorkflowRun(
    String runId, {
    bool wait = false,
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/rerun',
          data: <String, dynamic>{'wait': wait},
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> recoverWorkflowRun(
    String runId, {
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    return await _api.post<Map<String, dynamic>>(
          '${_workflowRunBase(target)}/${Uri.encodeComponent(runId)}/recover',
        ) ??
        <String, dynamic>{};
  }

  Future<Map<String, dynamic>> dispatchWorkflowEvent(
    String eventType, {
    Map<String, dynamic> payload = const {},
    WorkflowApiTarget target = const WorkflowApiTarget.cloud(),
  }) async {
    final value = _kernelWorkflowTarget(target, 'workflow event dispatch');
    return await _api.post<Map<String, dynamic>>(
          '${_workflowBase(value)}/events/${Uri.encodeComponent(eventType)}',
          data: payload,
        ) ??
        <String, dynamic>{};
  }
}
