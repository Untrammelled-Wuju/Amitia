import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;
import 'dart:math';

import 'package:dio/dio.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../backend_transport/backend_service_api.dart';
import '../errors/original_error.dart';
import '../models/conversation.dart';
import '../models/project.dart';
import 'device_owned_attachments.dart';
import 'owned_conversation_reference.dart';
import 'owned_memory_scope.dart';

const _preSendScopeFields = [
  'spaceId',
  'initiatorDeviceId',
  'targetDeviceId',
  'coreId',
  'providerEpoch',
  'targetProviderEpoch',
  'coordinated',
  'modeRevision',
  'permissionRevision',
  'targetPermissionRevision',
  'roleId',
  'roleRevision',
  'authorizationRealm',
  'roleOwnerId',
  'resourceOwnerId',
];
const _authorityFields = [
  ..._preSendScopeFields,
  'conversationRoleId',
  'memoryRoleId',
  'memoryViewAll',
  'continuityRoleId',
];

Map<String, dynamic> _resourceScope(Map scope, Map resource) =>
    isMemoryKind((resource['kind'] ?? '').toString())
    ? memoryRecordScope(scope, (resource['roleId'] ?? '').toString())
    : Map<String, dynamic>.from(scope);

String _recordStamp(Map scope) => jsonEncode(
  _authorityFields
      .where((key) => key != 'memoryViewAll')
      .map((key) => scope[key])
      .toList(),
);

String _scopeStamp(Map<String, dynamic> scope, String requestId) {
  if (scope['requestId'] != requestId ||
      const [
        'coreId',
        'roleId',
        'resourceOwnerId',
        'roleOwnerId',
        'turnId',
        'executionId',
      ].any((key) => (scope[key] ?? '').toString().isEmpty) ||
      const [
        'providerEpoch',
        'modeRevision',
        'roleRevision',
      ].any((key) => scope[key] is! int || (scope[key] as int) < 1)) {
    throw StateError('回复缺少有效的服务提供者和数据归属信息');
  }
  return jsonEncode(_authorityFields.map((key) => scope[key]).toList());
}

Stream<Map<String, dynamic>> decodeOwnedChatStream(
  Stream<List<int>> source,
  String requestId,
) async* {
  var buffer = '';
  var scopeStamp = '';
  var terminal = false;
  var failureTerminal = false;
  var saved = false;
  var total = 0;
  String? transcription;
  String conversationId = '';
  await for (final chunk in source.transform(utf8.decoder)) {
    total += utf8.encode(chunk).length;
    if (total > 4 * 1024 * 1024) throw StateError('回复数据超出接收上限');
    buffer += chunk;
    while (true) {
      final boundary = RegExp(r'\r?\n\r?\n').firstMatch(buffer);
      if (boundary == null) break;
      final frame = buffer.substring(0, boundary.start);
      buffer = buffer.substring(boundary.end);
      final lines = frame
          .split(RegExp(r'\r?\n'))
          .where((line) => line.startsWith('data:'))
          .map((line) => line.substring(5).trimLeft())
          .toList();
      if (lines.isEmpty) continue;
      if (terminal) throw StateError('回复结束后仍收到数据，已拦截');
      final raw = jsonDecode(lines.join('\n'));
      if (raw is! Map) throw StateError('回复事件格式无效');
      final event = Map<String, dynamic>.from(raw);
      final type = event['type'];
      if (!const [
        'started',
        'transcribed',
        'delta',
        'task',
        'tool-started',
        'tool-progress',
        'tool-completed',
        'reasoning-completed',
        'output-completed',
        'completed',
        'interrupted',
        'failed',
      ].contains(type))
        throw StateError('未知的回复事件');
      if (type == 'started' ||
          type == 'delta' ||
          type == 'transcribed' ||
          type == 'task' ||
          type == 'tool-started' ||
          type == 'tool-progress' ||
          type == 'tool-completed' ||
          type == 'reasoning-completed' ||
          type == 'output-completed') {
        final rawScope = event['executionScope'];
        if (rawScope is! Map) throw StateError('回复缺少执行范围');
        final current = _scopeStamp(
          Map<String, dynamic>.from(rawScope),
          requestId,
        );
        if (type == 'started') {
          if (scopeStamp.isNotEmpty) throw StateError('重复的回复开始事件');
          scopeStamp = current;
          conversationId = (event['conversationId'] ?? '').toString();
        } else if (scopeStamp.isEmpty || current != scopeStamp) {
          throw StateError('服务提供者、角色或数据归属已变化，迟到回复已拦截');
        }
        if (type == 'transcribed') {
          final text = event['text'];
          if (transcription != null ||
              text is! String ||
              text.trim().isEmpty ||
              utf8.encode(text).length > 65536)
            throw StateError('语音转写事件无效');
          transcription = text;
        }
        if (type == 'task') {
          final task = event['task'];
          if (conversationId.isEmpty ||
              event['conversationId'] != conversationId ||
              task is! Map ||
              task['coordinationId'] is! String ||
              !RegExp(
                r'^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$',
              ).hasMatch(task['coordinationId'] as String) ||
              !const {
                'planning',
                'running',
                'waiting',
                'aggregating',
                'succeeded',
                'failed',
                'cancelled',
                'paused',
              }.contains(task['status'])) {
            throw StateError('任务事件归属或状态无效');
          }
        }
      } else {
        final result = event['data'];
        if (result is Map && result['executionScope'] is Map) {
          final current = _scopeStamp(
            Map<String, dynamic>.from(result['executionScope'] as Map),
            requestId,
          );
          if (scopeStamp.isNotEmpty && current != scopeStamp)
            throw StateError('回复结果与当前服务提供者不一致');
        }
        if (type == 'completed') {
          if (result is! Map ||
              result['saved'] != true ||
              result['requestId'] != requestId ||
              result['executionScope'] is! Map)
            throw StateError('回复尚未确认保存');
          _scopeStamp(
            Map<String, dynamic>.from(result['executionScope'] as Map),
            requestId,
          );
          if (result['citationSnapshot'] != null &&
              result['citationSnapshot'] is! List) {
            throw StateError('引用快照格式无效');
          }
          result['citationSnapshot'] ??= <dynamic>[];
          if (transcription != null || result.containsKey('transcription')) {
            final text = result['transcription'];
            if (text is! String ||
                text.trim().isEmpty ||
                utf8.encode(text).length > 65536 ||
                result['userRevision'] != 2 ||
                (transcription != null && text != transcription)) {
              throw StateError('语音转写结果与保存确认不一致');
            }
          } else if (result.containsKey('userRevision') &&
              result['userRevision'] != 1) {
            throw StateError('消息版本与保存确认不一致');
          }
          saved = true;
        }
        terminal = true;
        if (type == 'failed' || type == 'interrupted') {
          failureTerminal = true;
        }
      }
      yield event;
      if (failureTerminal) {
        throw StateError(originalErrorMapText(event));
      }
    }
    if (buffer.length > 512 * 1024) throw StateError('回复事件超出接收上限');
  }
  if (buffer.trim().isNotEmpty || !terminal || (!saved && !failureTerminal))
    throw StateError('回复连接已断开，结果尚未确认；不会自动重新发送');
}

class OwnedGroupMember {
  const OwnedGroupMember({
    required this.memberId,
    required this.characterId,
    required this.roleOwnerId,
    required this.characterName,
    required this.characterAvatar,
    required this.status,
    required this.orderIndex,
    required this.joinedSequence,
    required this.historyStartSequence,
    required this.leftSequence,
    required this.characterRevision,
  });

  factory OwnedGroupMember.fromJson(Map<String, dynamic> json) {
    return OwnedGroupMember(
      memberId: (json['memberId'] ?? '').toString(),
      characterId: (json['characterId'] ?? '').toString(),
      roleOwnerId: (json['roleOwnerId'] ?? '').toString(),
      characterName: (json['characterName'] ?? '').toString(),
      characterAvatar: (json['characterAvatar'] ?? '').toString(),
      status: (json['status'] ?? '').toString(),
      orderIndex: (json['orderIndex'] as num?)?.toInt() ?? 0,
      joinedSequence: (json['joinedSequence'] as num?)?.toInt() ?? 0,
      historyStartSequence:
          (json['historyStartSequence'] as num?)?.toInt() ?? 0,
      leftSequence: (json['leftSequence'] as num?)?.toInt() ?? 0,
      characterRevision: (json['characterRevision'] as num?)?.toInt() ?? 0,
    );
  }

  final String memberId;
  final String characterId;
  final String roleOwnerId;
  final String characterName;
  final String characterAvatar;
  final String status;
  final int orderIndex;
  final int joinedSequence;
  final int historyStartSequence;
  final int leftSequence;
  final int characterRevision;

  Map<String, dynamic> toJson() => <String, dynamic>{
    'memberId': memberId,
    'characterId': characterId,
    'roleOwnerId': roleOwnerId,
  };
}

class OwnedGroupState {
  const OwnedGroupState({
    required this.conversationId,
    required this.conversationRoleId,
    required this.roleOwnerId,
    required this.title,
    required this.membershipRevision,
    required this.settingsRevision,
    required this.allowCharacterMentions,
    required this.maxAutoReplies,
    required this.members,
  });

  factory OwnedGroupState.fromJson(Map<String, dynamic> json) {
    final settings = json['groupSettings'] is Map
        ? Map<String, dynamic>.from(json['groupSettings'] as Map)
        : const <String, dynamic>{};
    return OwnedGroupState(
      conversationId: (json['conversationId'] ?? '').toString(),
      conversationRoleId: (json['conversationRoleId'] ?? '').toString(),
      roleOwnerId: (json['roleOwnerId'] ?? '').toString(),
      title: (json['title'] ?? '').toString(),
      membershipRevision: (json['membershipRevision'] as num?)?.toInt() ?? 1,
      settingsRevision: (json['settingsRevision'] as num?)?.toInt() ?? 1,
      allowCharacterMentions: settings['allowCharacterMentions'] == true,
      maxAutoReplies: (settings['maxAutoReplies'] as num?)?.toInt() ?? 6,
      members: (json['members'] as List? ?? [])
          .whereType<Map>()
          .map(
            (row) => OwnedGroupMember.fromJson(Map<String, dynamic>.from(row)),
          )
          .toList(growable: false),
    );
  }

  final String conversationId;
  final String conversationRoleId;
  final String roleOwnerId;
  final String title;
  final int membershipRevision;
  final int settingsRevision;
  final bool allowCharacterMentions;
  final int maxAutoReplies;
  final List<OwnedGroupMember> members;

  List<OwnedGroupMember> get activeMembers {
    final result =
        members
            .where((member) => member.status == 'active')
            .toList(growable: true)
          ..sort((left, right) => left.orderIndex.compareTo(right.orderIndex));
    return result;
  }
}

Stream<Map<String, dynamic>> decodeOwnedGroupChatStream(
  Stream<List<int>> source,
  String requestId,
) async* {
  var buffer = '';
  var total = 0;
  var terminal = false;
  var completed = false;
  String? roundId;
  String? conversationId;
  final deliveryScopes = <String, String>{};
  await for (final chunk in source.transform(utf8.decoder)) {
    total += utf8.encode(chunk).length;
    if (total > 8 * 1024 * 1024) throw StateError('群聊数据超出接收上限');
    buffer += chunk;
    while (true) {
      final boundary = RegExp(r'\r?\n\r?\n').firstMatch(buffer);
      if (boundary == null) break;
      final frame = buffer.substring(0, boundary.start);
      buffer = buffer.substring(boundary.end);
      final lines = frame
          .split(RegExp(r'\r?\n'))
          .where((line) => line.startsWith('data:'))
          .map((line) => line.substring(5).trimLeft())
          .toList();
      if (lines.isEmpty) continue;
      if (terminal) throw StateError('群聊结束后仍收到数据，已拦截');
      final raw = jsonDecode(lines.join('\n'));
      if (raw is! Map) throw StateError('群聊事件格式无效');
      final event = Map<String, dynamic>.from(raw);
      final type = event['type'];
      if (type == 'group.completed') {
        final data = event['data'];
        if (data is! Map ||
            data['saved'] != true ||
            data['requestId'] != requestId ||
            data['deliveries'] is! List) {
          throw StateError('群聊结果尚未确认保存');
        }
        final completedConversation = (data['conversationId'] ?? '').toString();
        final completedRound = (data['groupRoundId'] ?? '').toString();
        if (completedConversation.isEmpty ||
            completedRound.isEmpty ||
            (conversationId != null &&
                conversationId != completedConversation) ||
            (roundId != null && roundId != completedRound)) {
          throw StateError('群聊结果归属不一致');
        }
        final deliveryIds = <String>{};
        for (final item in data['deliveries'] as List) {
          if (item is! Map) throw StateError('群成员回复归属无效');
          final delivery = Map<String, dynamic>.from(item);
          final deliveryId = (delivery['deliveryId'] ?? '').toString();
          final deliveryRequest = (delivery['requestId'] ?? '').toString();
          final scope = delivery['executionScope'];
          if (deliveryId.isEmpty ||
              deliveryIds.contains(deliveryId) ||
              delivery['saved'] != true ||
              (delivery['conversationId'] ?? '').toString() !=
                  completedConversation ||
              (delivery['groupRoundId'] ?? '').toString() != completedRound ||
              deliveryRequest.isEmpty ||
              scope is! Map) {
            throw StateError('群成员回复归属无效');
          }
          final current = _scopeStamp(
            Map<String, dynamic>.from(scope),
            deliveryRequest,
          );
          final expected = deliveryScopes[deliveryId];
          if (expected != null && expected != current) {
            throw StateError('群成员最终回复与流式投递身份不一致');
          }
          deliveryIds.add(deliveryId);
        }
        completed = true;
        terminal = true;
        yield event;
        continue;
      }
      if (type == 'failed' || type == 'interrupted') {
        terminal = true;
        yield event;
        throw StateError(originalErrorMapText(event));
      }
      final currentRound = (event['groupRoundId'] ?? '').toString();
      if (currentRound.isNotEmpty) {
        if (roundId != null && roundId != currentRound) {
          throw StateError('群聊轮次归属已变化');
        }
        roundId = currentRound;
      }
      final currentConversation = (event['conversationId'] ?? '').toString();
      if (currentConversation.isNotEmpty) {
        if (conversationId != null && conversationId != currentConversation) {
          throw StateError('群聊会话归属已变化');
        }
        conversationId = currentConversation;
      }
      if (type == 'started') {
        final deliveryId = (event['deliveryId'] ?? '').toString();
        final scope = event['executionScope'];
        if (deliveryId.isEmpty || scope is! Map) {
          throw StateError('群成员回复缺少投递身份');
        }
        final request = (scope['requestId'] ?? '').toString();
        final current = _scopeStamp(Map<String, dynamic>.from(scope), request);
        final expected = deliveryScopes[deliveryId];
        if (expected != null && expected != current) {
          throw StateError('群成员投递身份在流中发生变化');
        }
        deliveryScopes[deliveryId] = current;
      } else if (const {
        'delta',
        'transcribed',
        'task',
        'reasoning-completed',
        'output-completed',
        'group.delivery.completed',
      }.contains(type)) {
        final deliveryId = (event['deliveryId'] ?? '').toString();
        final scope = event['executionScope'];
        final expected = deliveryScopes[deliveryId];
        if (scope is! Map || expected == null) {
          throw StateError('群成员流事件缺少投递身份');
        }
        final current = _scopeStamp(
          Map<String, dynamic>.from(scope),
          (scope['requestId'] ?? '').toString(),
        );
        if (current != expected) {
          throw StateError('群成员流事件与投递身份不一致');
        }
      }
      yield event;
    }
    if (buffer.length > 512 * 1024) throw StateError('群聊事件超出接收上限');
  }
  if (buffer.trim().isNotEmpty || !terminal || !completed) {
    throw StateError('群聊连接已断开，结果尚未确认；不会自动重新发送');
  }
}

class ConversationListFilter {
  const ConversationListFilter({
    this.archive = '',
    this.projectId = '',
    this.channel = '',
  });

  final String archive;
  final String projectId;
  final String channel;

  Map<String, String> get parameters => {
    if (archive.isNotEmpty) 'archive': archive,
    if (projectId.isNotEmpty) 'projectId': projectId,
    if (channel.isNotEmpty) 'channel': channel,
  };
}

class ConversationListCursor {
  final String scope;
  final Map<String, String> parameters;

  const ConversationListCursor(this.scope, this.parameters);
}

typedef OwnedConversationPage = ({
  List<ConversationDto> rows,
  ConversationListCursor? cursor,
});

class DeviceOwnedChatService {
  DeviceOwnedChatService(
    this._api, {
    String Function()? providerKey,
    Future<Map<String, dynamic>?> Function()? providerTransition,
    String providerStateKey = 'amitia.mesh.provider-state',
  }) : _providerKey = providerKey ?? (() => 'device-local'),
       _providerTransition = providerTransition,
       _providerStateKey = providerStateKey;

  final BackendServiceApi _api;
  final String _providerStateKey;
  Future<bool>? _refreshInFlight;
  final String Function() _providerKey;
  final Future<Map<String, dynamic>?> Function()? _providerTransition;
  bool enabled = false;
  String coreId = '';
  String notice = '';
  String _providerChangeId = '';
  Map<String, dynamic>? policy;
  List<Map<String, dynamic>> roles = [];
  int revision = 0;
  final Map<String, CancelToken> _activeRequests = <String, CancelToken>{};
  String _binding = '';
  String _selectedRole = '';
  bool _refreshing = false;
  final _resources = <String, Map<String, dynamic>>{};
  final _summaryViews = <String, Map<String, dynamic>>{};
  final _summaries = <String, String>{};
  final _historyCursors = <String, Map<String, String>>{};
  final _historyScopes = <String, String>{};
  final _historyRequests = <String, Object>{};
  final _queryFlights = <String, Future<Map<String, dynamic>>>{};
  final _conversationLoads = <String, Future<List<ConversationDto>>>{};
  bool _providerStateLoaded = false;

  Future<void> _loadProviderState() async {
    if (_providerStateLoaded) return;
    _providerStateLoaded = true;
    try {
      final preferences = await SharedPreferences.getInstance();
      final state = jsonDecode(
        preferences.getString(_providerStateKey) ?? '{}',
      );
      if (state is Map) {
        coreId = (state['coreId'] ?? '').toString();
        notice = (state['notice'] ?? '').toString();
        _providerChangeId = (state['changeId'] ?? '').toString();
      }
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
    }
  }

  Future<void> _saveProviderState() async {
    try {
      final preferences = await SharedPreferences.getInstance();
      await preferences.setString(
        _providerStateKey,
        jsonEncode({
          'coreId': coreId,
          'notice': notice,
          'changeId': _providerChangeId,
        }),
      );
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
    }
  }

  String? previousSummary(String previousCore, String conversationId) =>
      _summaries['$previousCore/$conversationId'];

  String _stamp(String core, Map<String, dynamic>? state) =>
      '$core:${state?['providerEpoch']}:${state?['modeRevision']}:${state?['permissionRevision']}';

  Future<bool> refresh() {
    final active = _refreshInFlight;
    if (active != null) return active;
    late final Future<bool> pending;
    pending = _refreshState().whenComplete(() {
      if (identical(_refreshInFlight, pending)) _refreshInFlight = null;
    });
    _refreshInFlight = pending;
    return pending;
  }

  Future<bool> _refreshState() async {
    final transition = await _providerTransition?.call();
    if (transition?['providerChangePending'] == true) {
      enabled = true;
      roles = [];
      stopLocal(
        '云端服务提供者正在从「${transition?['coreId'] ?? coreId}」切换至「${transition?['successorCoreId'] ?? '新 Core'}」，当前回复已中断，等待新服务批准并连接。',
      );
      throw StateError(notice);
    }
    final binding = _providerKey();
    if (binding.isEmpty) {
      if (enabled || _activeRequests.isNotEmpty)
        stopLocal('云端服务连接已停止，当前回复已中断。');
      enabled = false;
      return false;
    }
    if (_binding.isNotEmpty && _binding != binding)
      stopLocal('云端服务地址已变化，当前回复已中断；连接就绪后再继续发送。');
    _binding = binding;
    await _loadProviderState();
    if (_activeRequests.isEmpty) notice = '';
    final current = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/coordination/me',
    );
    if (_providerKey() != binding) throw StateError('服务提供者已变化，旧状态已丢弃');
    if (current == null || current['policy'] is! Map)
      throw StateError('设备服务状态无效');
    final nextPolicy = Map<String, dynamic>.from(current['policy'] as Map);
    final nextCore = (current['coreId'] ?? '').toString();
    final activeProviderState = enabled || _activeRequests.isNotEmpty;
    if (activeProviderState &&
        (_stamp(coreId, policy) != _stamp(nextCore, nextPolicy) ||
            (coreId.isNotEmpty && coreId != nextCore))) {
      stopLocal(
        coreId != nextCore
            ? '云端服务提供者已从「$coreId」切换为「$nextCore」，当前回复已中断。'
            : '数据归属或调用权限已变化，当前回复已中断；继续发送时使用当前 Core。',
      );
    }
    final changeId = (transition?['providerChangeId'] ?? '').toString();
    final previousCore = (transition?['previousCoreId'] ?? '').toString();
    if (transition?['coreId'] == nextCore &&
        changeId.isNotEmpty &&
        previousCore.isNotEmpty &&
        previousCore != nextCore &&
        _providerChangeId != changeId) {
      _providerChangeId = changeId;
      stopLocal('云端服务提供者已从「$previousCore」切换为「$nextCore」，当前回复已中断。');
    }
    coreId = nextCore;
    unawaited(_saveProviderState());
    policy = nextPolicy;
    enabled = current['coordinationAvailable'] == true;
    if (!enabled) {
      stopLocal('绑定的 Core 服务尚未就绪，当前请求已中断，请恢复连接后重试。');
      throw StateError(notice);
    }
    final available = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/roles',
    );
    if (_providerKey() != binding) throw StateError('服务提供者已变化，旧角色已丢弃');
    roles = (available?['roles'] as List? ?? [])
        .whereType<Map>()
        .map((role) => Map<String, dynamic>.from(role))
        .toList();
    return true;
  }

  Future<void> poll() async {
    if (_refreshing) return;
    _refreshing = true;
    try {
      await refresh();
    } finally {
      _refreshing = false;
    }
  }

  String _rememberRole(String value) {
    if (_selectedRole != value) {
      _selectedRole = value;
      unawaited(_saveProviderState());
    }
    return value;
  }

  String selectRole(String? requested) {
    final explicit = requested?.trim() ?? '';
    if (explicit.isNotEmpty) {
      if (!roles.any((role) => role['id'] == explicit))
        throw StateError('所选角色不存在或已停用，请重新选择角色');
      return _rememberRole(explicit);
    }
    for (final candidate in [
      policy?['selectedRole'],
      _selectedRole,
    ]) {
      final value = (candidate ?? '').toString().trim();
      if (value.isNotEmpty && roles.any((role) => role['id'] == value)) {
        return _rememberRole(value);
      }
    }
    if (roles.isEmpty) throw StateError('没有可用角色，拒绝调用');
    final defaults = roles.where((role) => role['isDefault'] == true).toList();
    final fallback = defaults.length == 1 ? defaults.single : roles.first;
    return _rememberRole(fallback['id'].toString());
  }

  String _localRequestId() =>
      'group-${DateTime.now().microsecondsSinceEpoch}-${Random().nextInt(1 << 32)}';

  Future<Map<String, dynamic>> _loadChatExecutionScope({
    required String role,
    String? conversationId,
  }) async {
    final response = conversationId != null && conversationId.isNotEmpty
        ? await query(conversationId, characterId: role)
        : await _api.get<Map<String, dynamic>>(
            '/api/device-mesh/v1/business/roles',
          );
    var scope = response?['executionScope'];
    if (scope is Map) {
      final selected = (response?['roles'] as List? ?? [])
          .whereType<Map>()
          .where((item) => item['id'] == role)
          .firstOrNull;
      final revision = selected?['revision'];
      if (selected != null && revision is int && revision > 0) {
        scope = {
          ...Map<String, dynamic>.from(scope),
          'roleId': role,
          'roleRevision': revision,
        };
      }
    }
    if (scope is! Map ||
        scope['coreId'] != coreId ||
        scope['roleId'] != role ||
        _preSendScopeFields.any((key) => scope[key] == null)) {
      throw StateError('发送前无法确认当前角色、权限与数据归属');
    }
    return Map<String, dynamic>.from(scope);
  }

  String _historyKey(
    String conversationId,
    String role, [
    String keyword = '',
  ]) => jsonEncode([conversationId, role, keyword]);

  Future<Map<String, dynamic>> query(
    String conversationId, {
    String? characterId,
    bool older = false,
    String keyword = '',
    ConversationListCursor? listPage,
    ConversationListFilter listFilter = const ConversationListFilter(),
  }) async {
    final role = selectRole(characterId);
    final key = _historyKey(conversationId, role, keyword);
    final cursors = older
        ? listPage?.parameters ?? _historyCursors[key] ?? <String, String>{}
        : <String, String>{};
    final flightKey = jsonEncode([
      key,
      older,
      cursors,
      listPage?.scope,
      listFilter.parameters,
    ]);
    final active = _queryFlights[flightKey];
    if (active != null) return active;
    late final Future<Map<String, dynamic>> pending;
    pending =
        _queryOnce(
          conversationId,
          characterId: characterId,
          older: older,
          keyword: keyword,
          listPage: listPage,
          listFilter: listFilter,
        ).whenComplete(() {
          if (identical(_queryFlights[flightKey], pending))
            _queryFlights.remove(flightKey);
        });
    _queryFlights[flightKey] = pending;
    return pending;
  }

  Future<Map<String, dynamic>> _queryOnce(
    String conversationId, {
    String? characterId,
    bool older = false,
    String keyword = '',
    ConversationListCursor? listPage,
    ConversationListFilter listFilter = const ConversationListFilter(),
  }) async {
    final origin = parseConversationReference(conversationId);
    final role = selectRole(characterId);
    final captured = revision;
    final key = _historyKey(conversationId, role, keyword);
    final cursors = older
        ? listPage?.parameters ?? _historyCursors[key] ?? <String, String>{}
        : <String, String>{};
    final requestKey = jsonEncode([key, older, cursors]);
    final ticket = Object();
    if (listPage == null) {
      _historyRequests[requestKey] = ticket;
      if (_historyRequests.length > 128) {
        _historyRequests.remove(_historyRequests.keys.first);
      }
    }
    final kind = conversationId.isEmpty ? 'conversation' : 'message';
    final result = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations${conversationId.isEmpty ? '' : '/${Uri.encodeComponent(origin?['id'] ?? conversationId)}'}',
      queryParameters: {
        'characterId': role,
        if (keyword.isNotEmpty) 'keyword': keyword,
        if (origin != null) 'conversationOwnerId': origin['ownerId'],
        if (older || listPage != null) 'resourceKind': kind,
        if (listPage != null) 'limit': 24,
        ...listFilter.parameters,
        ...cursors,
      },
    );
    if (captured != revision ||
        result == null ||
        (listPage == null && !identical(_historyRequests[requestKey], ticket)))
      throw StateError('服务状态已变化，旧上下文已丢弃');
    final scope = result['executionScope'];
    if (scope is! Map) throw StateError('聊天历史缺少数据归属信息');
    final scopeStamp = jsonEncode(
      [
        'spaceId',
        'initiatorDeviceId',
        'targetDeviceId',
        'coreId',
        'providerEpoch',
        'targetProviderEpoch',
        'coordinated',
        'modeRevision',
        'permissionRevision',
        'targetPermissionRevision',
        'roleOwnerId',
        'resourceOwnerId',
        'roleId',
        'roleRevision',
        'conversationRoleId',
      ].map((field) => scope[field]).toList(),
    );
    if (older && (listPage?.scope ?? _historyScopes[key]) != scopeStamp)
      throw StateError('服务或角色已变化，请重新加载当前对话');
    final next = <String, String>{};
    for (final source in [
      ['cursor', 'snapshot', kind],
      ['legacyCursor', 'snapshot', 'legacyMessage'],
      ['historicalCursor', 'historicalSnapshot', kind],
      ['historicalLegacyCursor', 'historicalSnapshot', 'legacyMessage'],
    ]) {
      if (older && !cursors.containsKey(source[0])) continue;
      final snapshot = result[source[1]];
      if (snapshot is! Map || snapshot['nextCursors'] is! Map) continue;
      final value =
          (snapshot['nextCursors'] as Map)[source[2]]?.toString() ?? '';
      if (value.isNotEmpty) next[source[0]] = value;
    }
    if (conversationId.isEmpty &&
        (!older || cursors.containsKey('historicalListCursor'))) {
      final historicalCursor =
          result['nextHistoricalListCursor']?.toString() ?? '';
      if (historicalCursor.isNotEmpty)
        next['historicalListCursor'] = historicalCursor;
    }
    if (conversationId.isEmpty &&
        (!older || cursors.containsKey('coreCursor'))) {
      final coreCursor = result['nextCoreCursor']?.toString() ?? '';
      if (coreCursor.isNotEmpty) next['coreCursor'] = coreCursor;
    }
    if (listPage == null) {
      _historyCursors[key] = next;
      _historyScopes[key] = scopeStamp;
      if (_historyScopes.length > 64) {
        final oldest = _historyScopes.keys.first;
        _historyScopes.remove(oldest);
        _historyCursors.remove(oldest);
        _historyRequests.remove(oldest);
      }
    } else if (older && jsonEncode(cursors) == jsonEncode(next)) {
      throw StateError('会话分页游标未推进');
    }
    final snapshot = result['snapshot'];
    if (snapshot is Map) {
      for (final row
          in (snapshot['resources'] as List? ?? []).whereType<Map>()) {
        _resources['${row['kind']}/${row['id']}'] = Map<String, dynamic>.from(
          row,
        )..['executionScope'] = result['executionScope'];
        if (row['kind'] == 'conversation' && row['body'] is Map) {
          final reference = ownedConversationRow(
            row['body'] as Map,
            snapshot['ownerId'].toString(),
          )['id'];
          _resources['conversation/$reference'] =
              _resources['conversation/${row['id']}']!;
        }
        if (conversationId.isNotEmpty &&
            row['kind'] == 'summary' &&
            row['body'] is Map) {
          final content = (row['body'] as Map)['content'];
          final text =
              (content is Map
                      ? content['summary'] ?? content['text'] ?? ''
                      : content?.toString() ?? '')
                  .toString();
          if (text.isNotEmpty) {
            _summaries['$coreId/$conversationId'] = text.length > 16000
                ? text.substring(0, 16000)
                : text;
            if (_summaries.length > 32)
              _summaries.remove(_summaries.keys.first);
          }
        }
      }
    }
    return {
      ...result,
      if (listPage != null && next.isNotEmpty)
        'nextListPage': ConversationListCursor(
          scopeStamp,
          Map.unmodifiable(next),
        ),
      if (conversationId.isNotEmpty) 'conversationReference': conversationId,
    };
  }

  bool hasMore(
    String conversationId, {
    String? characterId,
    String keyword = '',
  }) {
    final role = selectRole(characterId);
    return _historyCursors[_historyKey(conversationId, role, keyword)]
            ?.isNotEmpty ==
        true;
  }

  Future<Map<String, dynamic>> data(
    String kind, {
    required String characterId,
    String conversationId = '',
    String cursor = '',
    String historicalRoleId = '',
    String historicalCursor = '',
    String memoryView = '',
  }) async {
    if (!enabled) throw StateError('设备数据服务尚未就绪');
    final captured = revision;
    final result = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/data',
      queryParameters: {
        'kind': kind,
        'characterId': selectRole(characterId),
        'conversationId': conversationId,
        'cursor': cursor,
        'historicalRoleId': historicalRoleId,
        'historicalCursor': historicalCursor,
        if (memoryView.isNotEmpty) 'memoryView': memoryView,
      },
    );
    if (captured != revision ||
        result == null ||
        result['executionScope'] is! Map ||
        result['executionScope']['coreId'] != coreId ||
        result['snapshot'] is! Map ||
        result['snapshot']['ownerId'] !=
            result['executionScope']['resourceOwnerId'])
      throw StateError('服务状态已变化，请重新加载记忆');
    for (final row
        in (result['snapshot']['resources'] as List? ?? []).whereType<Map>()) {
      final scope = result['executionScope'] as Map;
      final shared =
          scope['memoryViewAll'] == true ||
          scope['memoryRoleId'] != globalMemoryRole;
      if (row['ownerId'] != scope['resourceOwnerId'] ||
          (!shared &&
                  row['roleId'] !=
                      memoryStorageRole(scope, row['kind'].toString()) ||
              shared &&
                  row['roleId'] !=
                      memoryStorageRole(scope, row['kind'].toString()) &&
                  row['roleId'] != globalMemoryRole))
        throw StateError('记忆数据归属无效');
      _resources['${row['kind']}/${row['id']}'] = Map<String, dynamic>.from(row)
        ..['executionScope'] = _resourceScope(scope, row);
    }
    return result;
  }

  Future<List<Map<String, dynamic>>> historicalRoles(String characterId) async {
    final captured = revision;
    final result = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/historical-roles',
      queryParameters: {'characterId': selectRole(characterId)},
    );
    if (captured != revision ||
        result?['executionScope'] is! Map ||
        result?['executionScope']['coreId'] != coreId ||
        result?['roles'] is! List)
      throw StateError('服务状态已变化，旧记忆目录已丢弃');
    return (result!['roles'] as List)
        .whereType<Map>()
        .map((row) => Map<String, dynamic>.from(row))
        .toList();
  }

  final Map<String, Map<String, dynamic>> _historicalScopes = {};

  Future<Map<String, dynamic>?> _resolveHistoricalScope(
    String ownerId,
    String roleId,
  ) async {
    final key = '$ownerId/$roleId';
    final cached = _historicalScopes[key];
    if (cached != null) return cached;
    try {
      final result = await _api.get<Map<String, dynamic>>(
        '/api/device-mesh/v1/business/historical-scope',
        queryParameters: {'targetDeviceId': ownerId, 'characterId': roleId},
      );
      final scope = result?['executionScope'];
      if (scope is! Map) return null;
      final value = Map<String, dynamic>.from(scope);
      _historicalScopes[key] = value;
      return value;
    } catch (error, stackTrace) {
      developer.log(
        '[original-error] $error',
        name: 'device-owned-chat.historical-scope',
        error: error,
        stackTrace: stackTrace,
      );
      return null;
    }
  }

  Future<void> edit(
    String kind,
    String id, {
    Map<String, dynamic> changes = const {},
    bool deleted = false,
    bool clear = false,
    String? characterId,
    Map<String, dynamic>? expectedScope,
    String? expectedOwnerId,
    int? expectedRevision,
  }) async {
    if (!enabled) throw StateError('设备数据服务尚未就绪');
    final captured = revision;
    var resource = _resources['$kind/$id'];
    final origin = kind == 'conversation'
        ? parseConversationReference(id)
        : null;
    final role = selectRole(characterId ?? resource?['roleId']?.toString());
    var scope = expectedScope;
    if (scope != null &&
        expectedOwnerId != null &&
        scope['coordinated'] == true &&
        expectedOwnerId != scope['resourceOwnerId']) {
      scope = await _resolveHistoricalScope(expectedOwnerId, role) ?? scope;
    }
    final historical =
        scope != null &&
        expectedOwnerId != null &&
        scope['coordinated'] == true &&
        scope['resourceOwnerId'] == expectedOwnerId &&
        scope['roleOwnerId'] == expectedOwnerId &&
        scope['targetDeviceId'] == expectedOwnerId &&
        scope['resourceOwnerId'] != scope['coreId'];
    if (historical) {
      if (expectedRevision == null) {
        throw StateError('历史数据缺少版本，请重新加载');
      }
      final requestId =
          'edit-${DateTime.now().microsecondsSinceEpoch}-${_editSequence++}';
      final ack = await _api.post<Map<String, dynamic>>(
        '/api/device-mesh/v1/business/resources/edit',
        data: {
          'requestId': requestId,
          'kind': kind,
          'id': id,
          'characterId': role,
          'expectedRevision': expectedRevision,
          'expectedExecutionScope': scope,
          'changes': changes,
          'deleted': deleted,
          'clear': clear,
        },
      );
      if (ack?['ownerId'] != expectedOwnerId ||
          ack?['versions'] is! Map ||
          (ack!['versions'] as Map)['$kind/$id'] != expectedRevision + 1) {
        throw StateError('数据所有者尚未确认操作结果');
      }
      if (captured != revision && !deleted) {
        throw StateError('服务状态已变化，请重新加载确认操作结果');
      }
      _resources.clear();
      return;
    }
    if (resource == null) {
      if (origin != null && kind != 'conversation') {
        throw StateError('请先加载该记录并确认当前数据来源后再修改');
      }
      final result = await _api.get<Map<String, dynamic>>(
        '/api/device-mesh/v1/business/resources',
        queryParameters: {
          'kind': kind,
          'id': origin?['id'] ?? id,
          'characterId': role,
          if (origin != null) 'targetDeviceId': origin['ownerId'],
          if (scope != null) 'memoryView': memoryViewForScope(scope),
        },
      );
      if (result?['resource'] is Map && result?['executionScope'] is Map) {
        resource = Map<String, dynamic>.from(result!['resource'] as Map);
        resource['executionScope'] = _resourceScope(
          result['executionScope'] as Map,
          resource,
        );
      }
    }
    if (captured != revision) throw StateError('服务状态已变化，请重新加载后再操作');
    if (resource?['deleted'] == true) {
      if (deleted) {
        _resources.clear();
        return;
      }
      throw StateError('该记录不在当前数据来源中，请在原设备管理历史数据');
    }
    if (resource == null) {
      throw StateError('该记录不在当前数据来源中，请在原设备管理历史数据');
    }
    if (resource['readOnly'] == true) {
      throw StateError('该记录只读');
    }
    final resourceId = resource['id'].toString();
    if (expectedOwnerId != null && resource['ownerId'] != expectedOwnerId) {
      throw StateError('记录所属设备已变化，请在原设备管理历史数据');
    }
    if (resource['executionScope'] is! Map) {
      throw StateError('记录缺少数据来源版本，请重新加载');
    }
    if (scope != null &&
        _recordStamp(scope) !=
            _recordStamp(resource['executionScope'] as Map)) {
      final refreshed = await _api.get<Map<String, dynamic>>(
        '/api/device-mesh/v1/business/resources',
        queryParameters: {
          'kind': kind,
          'id': id,
          'characterId': role,
          'memoryView': memoryViewForScope(scope),
        },
      );
      if (refreshed?['resource'] is Map &&
          refreshed?['executionScope'] is Map) {
        resource = Map<String, dynamic>.from(refreshed!['resource'] as Map)
          ..['executionScope'] = _resourceScope(
            refreshed['executionScope'] as Map,
            refreshed['resource'] as Map,
          );
      }
      if (resource['executionScope'] is! Map ||
          _recordStamp(scope) !=
              _recordStamp(resource['executionScope'] as Map)) {
        throw StateError('记录原始归属已变化，请重新加载后再修改');
      }
      if (captured != revision) throw StateError('服务状态已变化，请重新加载后再操作');
    }
    final requestId =
        'edit-${DateTime.now().microsecondsSinceEpoch}-${_editSequence++}';
    final ack = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/resources/edit',
      data: {
        'requestId': requestId,
        'kind': kind,
        'id': resourceId,
        'characterId': role,
        'expectedRevision': expectedRevision ?? resource['revision'],
        'expectedExecutionScope': scope ?? resource['executionScope'],
        'changes': changes,
        'deleted': deleted,
        'clear': clear,
      },
    );
    if ((deleted && ack?['requestId'] != requestId) ||
        ((kind == 'project' || changes.containsKey('projectId')) &&
            ack?['requestId'] != requestId) ||
        ack?['ownerId'] != resource['ownerId'] ||
        ack?['versions'] is! Map ||
        (ack!['versions'] as Map)['$kind/$resourceId'] !=
            (expectedRevision ?? resource['revision'] as int) + 1)
      throw StateError('数据所有者尚未确认操作结果');
    if (captured != revision && !deleted) {
      throw StateError('服务状态已变化，请重新加载确认操作结果');
    }
    _resources.clear();
  }

  static int _editSequence = 0;

  Future<Map<String, dynamic>> management(
    String operation, {
    Map<String, dynamic> body = const {},
    bool post = false,
    String characterId = '',
    String group = 'chat-management',
  }) async {
    if (!await refresh())
      throw StateError(notice.isEmpty ? '设备对话服务尚未就绪' : notice);
    final captured = revision;
    final role = selectRole(
      characterId.isNotEmpty ? characterId : body['characterId']?.toString(),
    );
    final origin = parseConversationReference(
      body['conversationId']?.toString() ?? '',
    );
    final supplied = body['expectedExecutionScope'] is Map
        ? Map<String, dynamic>.from(body['expectedExecutionScope'] as Map)
        : null;
    String conversation = (body['conversationId'] ?? '').toString().trim();
    Map<String, dynamic>? current;
    if (conversation.isNotEmpty) {
      final view = await query(conversation, characterId: role);
      current = Map<String, dynamic>.from(view['executionScope'] as Map);
    } else if (supplied == null) {
      final view = await data('working', characterId: role);
      current = Map<String, dynamic>.from(view['executionScope'] as Map);
    }
    final expected = supplied ?? current;
    if (expected == null) throw StateError('无法确认当前操作的数据归属');
    if (current != null &&
        _authorityStamp(expected) != _authorityStamp(current)) {
      throw StateError('服务或数据归属已变化，请重新预览后操作');
    }
    final payload = <String, dynamic>{
      'requestId':
          'chat-control-${DateTime.now().microsecondsSinceEpoch}-${Random.secure().nextInt(1 << 32)}',
      ...body,
      if (origin != null) 'conversationId': origin['id'],
      if (origin != null) 'conversationOwnerId': origin['ownerId'],
      if (origin != null) 'conversationOrigin': origin,
      'targetDeviceId': expected['targetDeviceId'],
      'characterId': role,
      'expectedExecutionScope': expected,
    };
    final path = '/api/device-mesh/v1/business/$group/$operation';
    final result = await _api.post<Map<String, dynamic>>(path, data: payload);
    if (captured != revision ||
        result?['executionScope'] is! Map ||
        _authorityStamp(result!['executionScope'] as Map) !=
            _authorityStamp(expected)) {
      throw StateError('服务或数据归属已变化，管理结果已丢弃');
    }
    return result;
  }

  Future<Map<String, dynamic>> runtime(
    String operation, {
    Map<String, dynamic> body = const {},
    String characterId = '',
  }) {
    return management(
      operation,
      body: body,
      characterId: characterId,
      group: 'chat-runtime',
    );
  }

  Future<Map<String, dynamic>> runtimeWithScope(
    String operation, {
    required Map<String, dynamic> expectedExecutionScope,
    Map<String, dynamic> body = const {},
    String characterId = '',
  }) async {
    if (!enabled) throw StateError('设备服务尚未就绪');
    final role = selectRole(characterId);
    if (_preSendScopeFields.any((key) => expectedExecutionScope[key] == null)) {
      throw StateError('排队消息缺少完整执行归属: ${jsonEncode(expectedExecutionScope)}');
    }
    final origin = parseConversationReference(
      body['conversationId']?.toString() ?? '',
    );
    final result = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/chat-runtime/$operation',
      data: {
        'requestId':
            'chat-control-${DateTime.now().microsecondsSinceEpoch}-${Random.secure().nextInt(1 << 32)}',
        ...body,
        if (origin != null) 'conversationId': origin['id'],
        if (origin != null) 'conversationOwnerId': origin['ownerId'],
        if (origin != null) 'conversationOrigin': origin,
        'targetDeviceId': expectedExecutionScope['targetDeviceId'],
        'characterId': role,
        'expectedExecutionScope': expectedExecutionScope,
      },
    );
    if (result?['executionScope'] is! Map ||
        _authorityStamp(result!['executionScope'] as Map) !=
            _authorityStamp(expectedExecutionScope)) {
      throw StateError('排队消息结果归属已变化，结果已丢弃: ${jsonEncode(result)}');
    }
    return result;
  }

  Stream<Map<String, dynamic>> runtimeEvents({
    required String conversationId,
    required int afterSequence,
    required CancelToken cancellation,
  }) async* {
    if (!await refresh()) throw StateError('设备对话服务尚未就绪');
    final captured = revision;
    final role = selectRole(null);
    final view = await data('working', characterId: role);
    final expected = Map<String, dynamic>.from(view['executionScope'] as Map);
    final origin = parseConversationReference(conversationId);
    final stream = await _api.postStream(
      '/api/device-mesh/v1/business/chat-runtime/events',
      data: {
        'requestId':
            'events-${DateTime.now().microsecondsSinceEpoch}-${Random.secure().nextInt(1 << 32)}',
        'conversationId': origin?['id'] ?? conversationId,
        if (origin != null) 'conversationOwnerId': origin['ownerId'],
        if (origin != null) 'conversationOrigin': origin,
        'characterId': role,
        'targetDeviceId': expected['targetDeviceId'],
        'expectedExecutionScope': expected,
        'afterSequence': afterSequence,
      },
      headers: {'Accept': 'text/event-stream'},
      cancelToken: cancellation,
    );
    var buffer = '';
    await for (final chunk in stream.transform(utf8.decoder)) {
      buffer += chunk;
      if (buffer.length > 4 * 1024 * 1024) throw StateError('运行事件数据超出接收上限');
      while (true) {
        final boundary = RegExp(r'\r?\n\r?\n').firstMatch(buffer);
        if (boundary == null) break;
        final frame = buffer.substring(0, boundary.start);
        buffer = buffer.substring(boundary.end);
        final lines = frame.split(RegExp(r'\r?\n'));
        final eventType = lines
            .where((line) => line.startsWith('event:'))
            .map((line) => line.substring(6).trim())
            .firstOrNull;
        final dataLines = lines
            .where((line) => line.startsWith('data:'))
            .map((line) => line.substring(5).trimLeft())
            .toList();
        if (dataLines.isEmpty) continue;
        final raw = jsonDecode(dataLines.join('\n'));
        if (raw is! Map ||
            raw['executionScope'] is! Map ||
            captured != revision ||
            _authorityStamp(raw['executionScope'] as Map) !=
                _authorityStamp(expected)) {
          throw StateError('运行事件的数据归属已变化');
        }
        yield {
          'event': eventType ?? 'agent_ui_event',
          'data': {
            ...Map<String, dynamic>.from(raw),
            'conversationId': conversationId,
          },
        };
      }
    }
  }

  static String _authorityStamp(Map scope) => jsonEncode(
    _authorityFields
        .where(
          (key) => !const ['requestId', 'turnId', 'executionId'].contains(key),
        )
        .map((key) => scope[key])
        .toList(),
  );

  Future<List<ProjectDto>> projects({String? characterId}) async {
    if (!enabled) throw StateError('设备数据服务尚未就绪');
    final role = selectRole(characterId);
    final captured = revision;
    final rows = <ProjectDto>[];
    final seen = <String>{};
    var cursor = '';
    var historicalCursor = '';
    final historyRoles = (await historicalRoles(role))
        .map((row) => (row['id'] ?? '').toString())
        .where((id) => id.isNotEmpty)
        .toList();
    var historyIndex = 0;
    var currentDone = false;
    final visitedCursors = <String>{};
    Map<String, dynamic>? originalScope;
    for (;;) {
      final result = await _api.get<Map<String, dynamic>>(
        '/api/device-mesh/v1/business/projects',
        queryParameters: {
          'characterId': role,
          'cursor': cursor,
          if (historyIndex < historyRoles.length)
            'historicalRoleId': historyRoles[historyIndex],
          if (historicalCursor.isNotEmpty) 'historicalCursor': historicalCursor,
        },
      );
      final rawScope = result?['executionScope'];
      if (captured != revision ||
          rawScope is! Map ||
          rawScope['coreId'] != coreId ||
          rawScope['roleId'] != role) {
        throw StateError('项目数据来源已变化，请重新加载');
      }
      final scope = Map<String, dynamic>.from(rawScope);
      if (originalScope != null &&
          _authorityStamp(scope) != _authorityStamp(originalScope)) {
        throw StateError('项目数据来源在分页期间变化，请重新加载');
      }
      originalScope = scope;
      for (final collection in ['projects', 'historicalProjects']) {
        if (collection == 'projects' && currentDone) continue;
        for (final row
            in (result![collection] as List? ?? []).whereType<Map>()) {
          if (row['id'] is! String ||
              row['ownerId'] is! String ||
              row['roleId'] is! String ||
              row['revision'] is! int ||
              row['revision'] < 1) {
            throw StateError('项目归属或版本无效');
          }
          final readOnly =
              collection == 'historicalProjects' || row['readOnly'] == true;
          if (!readOnly &&
              (row['ownerId'] != scope['resourceOwnerId'] ||
                  row['roleId'] != role)) {
            throw StateError('项目归属与当前服务不一致');
          }
          final key = '${row['ownerId']}/${row['roleId']}/${row['id']}';
          if (!seen.add(key)) continue;
          rows.add(
            ProjectDto.fromJson({
              ...Map<String, dynamic>.from(row),
              'readOnly': readOnly,
              'executionScope': scope,
            }),
          );
          if (!readOnly) {
            _resources['project/${row['id']}'] = {
              ...Map<String, dynamic>.from(row),
              'kind': 'project',
              'executionScope': scope,
            };
          }
        }
      }
      final next = currentDone ? '' : (result?['nextCursor'] ?? '').toString();
      if (next.isEmpty) currentDone = true;
      final nextHistorical = (result?['nextHistoricalCursor'] ?? '').toString();
      if (nextHistorical.isEmpty && historyIndex < historyRoles.length)
        historyIndex++;
      if (next.isEmpty &&
          nextHistorical.isEmpty &&
          historyIndex >= historyRoles.length)
        return rows;
      final cursorKey = '$historyIndex/$next/$nextHistorical';
      if (!visitedCursors.add(cursorKey) || rows.length > 32768)
        throw StateError('项目分页结果无效');
      cursor = next;
      historicalCursor = nextHistorical;
    }
  }

  Future<ProjectDto> createProject(
    String title, {
    String? characterId,
    Map<String, dynamic>? expectedScope,
    List<ProjectWorkspaceDto> workspaces = const <ProjectWorkspaceDto>[],
    String primaryWorkspaceId = '',
  }) async {
    final role = selectRole(characterId);
    final captured = revision;
    final source = await data('memory', characterId: role);
    final currentScope = Map<String, dynamic>.from(
      source['executionScope'] as Map,
    );
    if (expectedScope != null &&
        _authorityStamp(expectedScope) != _authorityStamp(currentScope))
      throw StateError('项目创建表单的数据归属已变化，请重新打开');
    final scope = expectedScope ?? currentScope;
    if (workspaces.isEmpty ||
        primaryWorkspaceId.isEmpty ||
        !workspaces.any((workspace) => workspace.id == primaryWorkspaceId)) {
      throw StateError('项目至少需要一个有效工作区');
    }
    final random = Random.secure();
    final requestId =
        'project-${List.generate(16, (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0')).join()}';
    final result = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/projects',
      data: {
        'requestId': requestId,
        'title': title.trim(),
        'characterId': role,
        'expectedExecutionScope': scope,
        'workspaces': workspaces
            .map((workspace) => workspace.toJson())
            .toList(),
        'primaryWorkspaceId': primaryWorkspaceId,
      },
    );
    final returned = result?['executionScope'];
    final project = result?['project'];
    final ack = result?['acknowledgement'];
    if (captured != revision ||
        result?['saved'] != true ||
        returned is! Map ||
        _authorityStamp(returned) != _authorityStamp(scope) ||
        returned['requestId'] != requestId ||
        project is! Map ||
        project['id'] is! String ||
        ack is! Map ||
        ack['requestId'] != requestId ||
        ack['ownerId'] != scope['resourceOwnerId'] ||
        ack['versions'] is! Map ||
        ack['versions']['project/${project['id']}'] != 1 ||
        ack['versions']['checkpoint/project/$requestId'] != 1) {
      throw StateError('项目所有者尚未确认保存或服务已切换');
    }
    return ProjectDto.fromJson({
      ...Map<String, dynamic>.from(project),
      'ownerId': scope['resourceOwnerId'],
      'roleId': role,
      'revision': 1,
      'executionScope': returned,
    });
  }

  Future<void> editProject(
    ProjectDto project, {
    Map<String, dynamic> changes = const {},
    bool deleted = false,
  }) async {
    final coordinated = project.executionScope?['coordinated'] == true;
    if ((project.readOnly && !coordinated) ||
        project.executionScope == null ||
        project.ownerId.isEmpty ||
        project.revision < 1) {
      throw StateError('历史项目只能在原设备管理，请重新加载当前项目');
    }
    await edit(
      'project',
      project.id,
      characterId: project.roleId,
      expectedOwnerId: project.ownerId,
      expectedScope: project.executionScope,
      expectedRevision: project.revision,
      changes: changes,
      deleted: deleted,
    );
  }

  Future<Map<String, dynamic>?> conversationSummary(
    String conversationId,
  ) async {
    final result = await query(conversationId);
    _summaryViews.remove(conversationId);
    for (final name in ['snapshot', 'historicalSnapshot']) {
      final snapshot = result[name];
      if (snapshot is! Map) continue;
      for (final row
          in (snapshot['resources'] as List? ?? []).whereType<Map>()) {
        if (row['kind'] != 'summary' ||
            row['deleted'] == true ||
            row['body'] is! Map)
          continue;
        final content = (row['body'] as Map)['content'];
        final value = <String, dynamic>{
          'summaryViewId': 'summary-view:${++_editSequence}',
          'summaryText': content is Map
              ? content['summary'] ?? content['text'] ?? ''
              : content?.toString() ?? '',
          'sourceOwnerId': snapshot['ownerId'],
          'sourceResourceId': row['id'],
          'sourceRevision': row['revision'],
          'sourceScope': Map<String, dynamic>.from(
            result['executionScope'] as Map,
          ),
          'editable': row['readOnly'] != true,
        };
        _summaryViews[conversationId] = value;
        if (_summaryViews.length > 64)
          _summaryViews.remove(_summaryViews.keys.first);
        return Map<String, dynamic>.from(jsonDecode(jsonEncode(value)) as Map);
      }
    }
    return null;
  }

  Future<void> editConversationSummary(
    String conversationId, {
    String? text,
    bool deleted = false,
    String? displayedViewId,
  }) async {
    final displayed = _summaryViews[conversationId];
    if (displayed == null ||
        displayed['editable'] != true ||
        displayed['sourceRevision'] is! int ||
        displayed['sourceScope'] is! Map) {
      throw StateError('请先加载摘要，数据来源可能已变化');
    }
    if (displayedViewId == null ||
        displayedViewId != displayed['summaryViewId']) {
      throw StateError('摘要视图已变化，请重新打开编辑');
    }
    await edit(
      'summary',
      displayed['sourceResourceId'].toString(),
      characterId: displayed['sourceScope']['roleId'].toString(),
      expectedOwnerId: displayed['sourceOwnerId'].toString(),
      expectedRevision: displayed['sourceRevision'] as int,
      expectedScope: Map<String, dynamic>.from(displayed['sourceScope'] as Map),
      changes: deleted
          ? const {}
          : {
              'content': {'summary': text?.trim() ?? ''},
            },
      deleted: deleted,
    );
    _summaryViews.remove(conversationId);
  }

  Future<Map<String, dynamic>> generateConversationSummary(
    String conversationId, {
    String? characterId,
  }) async {
    if (!enabled) throw StateError('设备摘要服务尚未就绪');
    final captured = revision;
    final result = await query(conversationId, characterId: characterId);
    final scope = Map<String, dynamic>.from(result['executionScope'] as Map);
    final origin = parseConversationReference(conversationId);
    final resourceId =
        '${result['conversationId'] ?? origin?['id'] ?? conversationId}/summary';
    final current = await _api.get<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/resources',
      queryParameters: {
        'kind': 'summary',
        'id': resourceId,
        'characterId': scope['roleId'],
      },
    );
    String stamp(Map value) => jsonEncode(
      _authorityFields
          .where(
            (key) =>
                !const ['requestId', 'turnId', 'executionId'].contains(key),
          )
          .map((key) => value[key])
          .toList(),
    );
    if (captured != revision ||
        current == null ||
        current['executionScope'] is! Map ||
        stamp(current['executionScope'] as Map) != stamp(scope))
      throw StateError('摘要数据来源已变化，请重新加载');
    final resource = current['resource'];
    if (resource != null &&
        (resource is! Map ||
            resource['ownerId'] != scope['resourceOwnerId'] ||
            resource['roleId'] != scope['roleId']))
      throw StateError('摘要数据来源不一致');
    final expectedRevision = resource is Map ? resource['revision'] : 0;
    if (expectedRevision is! int || expectedRevision < 0)
      throw StateError('摘要数据版本无效');
    final random = Random.secure();
    final requestId =
        'summary-${List.generate(16, (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0')).join()}';
    final generated = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/${Uri.encodeComponent(origin?['id'] ?? conversationId)}/summary/generate',
      data: {
        'requestId': requestId,
        'characterId': scope['roleId'],
        'expectedRevision': expectedRevision,
        'expectedExecutionScope': scope,
        if (origin != null) 'conversationOrigin': origin,
      },
    );
    if (captured != revision ||
        generated == null ||
        generated['executionScope'] is! Map ||
        stamp(generated['executionScope'] as Map) != stamp(scope))
      throw StateError('服务状态已变化，旧摘要已丢弃');
    final ack = generated['acknowledgement'];
    if (generated['saved'] != true ||
        generated['executionScope']['requestId'] != requestId ||
        generated['sourceResourceId'] != resourceId ||
        generated['sourceOwnerId'] != scope['resourceOwnerId'] ||
        generated['sourceRevision'] != expectedRevision + 1 ||
        ack is! Map ||
        ack['ownerId'] != scope['resourceOwnerId'] ||
        ack['requestId'] != '$requestId|summary-result' ||
        ack['versions'] is! Map ||
        ack['versions']['summary/$resourceId'] != expectedRevision + 1)
      throw StateError('摘要所有者尚未确认保存');
    final view = <String, dynamic>{
      'summaryViewId': 'summary-view:${++_editSequence}',
      'summaryText': generated['summaryText'],
      'sourceOwnerId': generated['sourceOwnerId'],
      'sourceResourceId': resourceId,
      'sourceRevision': generated['sourceRevision'],
      'sourceScope': Map<String, dynamic>.from(
        generated['executionScope'] as Map,
      ),
      'editable': true,
    };
    _summaryViews[conversationId] = view;
    if (_summaryViews.length > 64)
      _summaryViews.remove(_summaryViews.keys.first);
    return {
      ...generated,
      ...Map<String, dynamic>.from(jsonDecode(jsonEncode(view)) as Map),
    };
  }

  Future<Map<String, dynamic>> projections(
    String characterId, {
    Map<String, dynamic>? expectedScope,
    String memoryView = '',
  }) async {
    if (!enabled) throw StateError('设备索引服务尚未就绪');
    final captured = revision;
    final role = selectRole(characterId);
    final result = expectedScope == null
        ? await _api.get<Map<String, dynamic>>(
            '/api/device-mesh/v1/business/projections',
            queryParameters: {
              'characterId': role,
              if (memoryView.isNotEmpty) 'memoryView': memoryView,
            },
          )
        : await _api.post<Map<String, dynamic>>(
            '/api/device-mesh/v1/business/projections/rebuild',
            data: {
              'characterId': role,
              'expectedExecutionScope': expectedScope,
            },
          );
    if (captured != revision ||
        result?['executionScope'] is! Map ||
        result?['executionScope']['coreId'] != coreId ||
        result?['executionScope']['roleId'] != role ||
        result?['status'] is! Map ||
        result?['status']['ownerId'] !=
            result?['executionScope']['resourceOwnerId'] ||
        result?['status']['roleId'] !=
            memoryStorageRole(result!['executionScope'] as Map, 'memory') ||
        result['status']['layers'] is! List) {
      throw StateError('服务状态已变化，索引状态已丢弃');
    }
    return result;
  }

  List<MessageDto> messages(Map<String, dynamic> query) {
    final result = <MessageDto>[];
    final seen = <String>{};
    final quoteSources = <String, Map>{};
    for (final snapshot in [
      query['historicalSnapshot'],
      query['snapshot'],
    ].whereType<Map>()) {
      final owner = (snapshot['ownerId'] ?? '').toString();
      for (final resource
          in (snapshot['resources'] as List? ?? []).whereType<Map>()) {
        final body = resource['body'];
        if (resource['kind'] == 'message' &&
            body is Map &&
            body['id'] != null) {
          quoteSources['$owner:${body['id']}'] = body;
        }
      }
    }
    for (final snapshot in [
      query['historicalSnapshot'],
      query['snapshot'],
    ].whereType<Map>()) {
      final owner = (snapshot['ownerId'] ?? '').toString();
      final scope = query['executionScope'];
      final scopeRole = scope is Map ? (scope['roleId'] ?? '').toString() : '';
      final rows = (snapshot['resources'] as List? ?? [])
          .whereType<Map>()
          .where((row) => row['kind'] == 'message')
          .where((row) => row['body'] is Map)
          .map(
            (row) => {
              ...row['body'] as Map,
              'origin': row['origin'],
              'readOnly': row['readOnly'] == true,
              'sourceRevision': row['readOnly'] == true
                  ? null
                  : row['revision'],
            },
          );
      for (final row in rows) {
        final id = (row['id'] ?? '').toString();
        if (id.isEmpty ||
            !const ['user', 'assistant'].contains(row['role']) ||
            !seen.add('$owner:$id'))
          continue;
        final conversationId =
            (query['conversationReference'] ?? row['conversationId'] ?? '')
                .toString();
        final sourceConversationId = (row['conversationId'] ?? conversationId)
            .toString();
        final characterId = (row['characterId'] ?? scopeRole).toString();
        final historicalRoleId = (row['characterId'] ?? '').toString();
        final attachments = (row['attachments'] as List? ?? [])
            .map(ownedAttachment)
            .whereType<Map<String, dynamic>>()
            .map(
              (item) => {
                ...item,
                if (ownedAttachmentContentURI(
                      item,
                      conversationId: sourceConversationId,
                      messageId: id,
                      characterId: characterId,
                      conversationOwnerId: owner,
                      historicalRoleId: historicalRoleId,
                    )
                    case final uri?)
                  'url': uri,
              },
            )
            .toList(growable: false);
        final file = ownedFileMetadata(
          attachments,
          conversationId: sourceConversationId,
          messageId: id,
          characterId: characterId,
          conversationOwnerId: owner,
          historicalRoleId: historicalRoleId,
        );
        final quote = row['quote'] is Map ? row['quote'] as Map : null;
        final quoteContent = (quote?['content'] ?? '').toString();
        final source = quote == null
            ? null
            : quoteSources['${quote['ownerId']}:${quote['messageId']}'];
        final names = (source?['fileName'] ?? '').toString().isNotEmpty
            ? source!['fileName'].toString()
            : (source?['attachments'] as List? ?? [])
                  .whereType<Map>()
                  .map((item) => (item['name'] ?? '').toString())
                  .where((name) => name.isNotEmpty)
                  .join('、');
        final quoteDisplay =
            names.isNotEmpty &&
                (quoteContent.isEmpty ||
                    const [
                      '[文件]',
                      '[图片]',
                      '[视频]',
                      '[语音]',
                    ].contains(quoteContent))
            ? '${quoteContent.isEmpty ? '[附件]' : quoteContent} $names'
            : quoteContent;
        result.add(
          MessageDto.fromJson({
            ...Map<String, dynamic>.from(row),
            if (quote != null) ...{
              'replyToMessageId': quote['messageId'],
              'replyToExcerpt': quoteDisplay,
            },
            if (query['conversationReference'] != null)
              'conversationId': query['conversationReference'],
            'imageUrl':
                ownedImageURL(
                  attachments,
                  conversationId: sourceConversationId,
                  messageId: id,
                  characterId: characterId,
                  conversationOwnerId: owner,
                  historicalRoleId: historicalRoleId,
                ) ??
                row['imageUrl'] ??
                '',
            'content': ownedMessageText(row),
            'audioUrl':
                ownedAudioURL(
                  attachments,
                  conversationId: sourceConversationId,
                  messageId: id,
                  characterId: characterId,
                  conversationOwnerId: owner,
                  historicalRoleId: historicalRoleId,
                ) ??
                row['audioUrl'] ??
                '',
            'videoUrl':
                ownedVideoURL(
                  attachments,
                  conversationId: sourceConversationId,
                  messageId: id,
                  characterId: characterId,
                  conversationOwnerId: owner,
                  historicalRoleId: historicalRoleId,
                ) ??
                row['videoUrl'] ??
                '',
            'attachments': attachments,
            'sourceOwnerId': owner,
            'sourceConversationId': sourceConversationId,
            'sourceScope': query['executionScope'],
            if (file != null) ...{
              'msgType': file['kind'],
              'resourceUri': file['uri'],
              'fileName': file['name'],
              'mimeType': file['mimeType'],
              'fileSizeBytes': file['sizeBytes'],
              if (file['kind'] == 'video') 'videoUrl': file['uri'],
            },
          }),
        );
      }
    }
    final scope = query['executionScope'];
    if (scope is Map) {
      final failures = (query['deliveryFailures'] as List? ?? [])
          .whereType<Map>()
          .where(
            (row) =>
                row['ownerId'] == scope['resourceOwnerId'] &&
                const [
                  'mesh.owned_resource_version',
                  'mesh.owned_request_conflict',
                ].contains(row['errorCode']),
          )
          .toList();
      if (failures.isNotEmpty) {
        result.add(
          MessageDto.fromJson({
            'id':
                'save-failures:${scope['coreId']}:${scope['resourceOwnerId']}:${scope['roleId']}:${failures.first['conversationId'] ?? ''}',
            'role': 'system',
            'type': 'system_notice',
            'content':
                '有 ${failures.length} 项保存请求被数据所有者拒绝，未确认保存。请重新加载记录后处理版本或请求编号冲突；系统不会继续重试这些旧请求。',
            'createdAt': failures.first['failedAt'],
            'sourceOwnerId': scope['resourceOwnerId'],
            'sourceScope': scope,
          }),
        );
      }
    }
    result.sort((a, b) => a.createdAt.compareTo(b.createdAt));
    return result;
  }

  Future<List<ConversationDto>> conversations({
    String? characterId,
    String keyword = '',
  }) async {
    final role = selectRole(characterId);
    keyword = keyword.trim().toLowerCase();
    final key = _historyKey('', role, keyword);
    final previous = _conversationLoads[key];
    if (previous != null) return previous;
    final pending = _loadConversations(role, keyword);
    _conversationLoads[key] = pending;
    try {
      return await pending;
    } finally {
      if (identical(_conversationLoads[key], pending))
        _conversationLoads.remove(key);
    }
  }

  Future<List<MessageDto>> allMessages(
    String conversationId, {
    String? characterId,
  }) async {
    final role = selectRole(characterId);
    final captured = revision;
    final rows = <String, MessageDto>{};
    final sizes = <String, int>{};
    final visited = <String>{};
    var bytes = 0;
    var result = await query(conversationId, characterId: role);
    for (;;) {
      if (captured != revision) throw StateError('服务状态已变化，旧历史已丢弃');
      for (final row in messages(result)) {
        final key = '${row.sourceOwnerId}:${row.id}';
        final previous = rows[key];
        if (previous != null && previous.sourceRevision != row.sourceRevision) {
          throw StateError('历史记录在读取期间已变化，请重新加载');
        }
        final size = utf8
            .encode(
              row.content + row.reasoningContent + row.imageUrl + row.audioUrl,
            )
            .length;
        bytes += size - (sizes[key] ?? 0);
        sizes[key] = size;
        rows[key] = row;
      }
      if (rows.length > 4096 || bytes > 32 * 1024 * 1024)
        throw StateError('历史记录超过单次读取上限，请分段读取');
      if (!hasMore(conversationId, characterId: role)) {
        return rows.values.toList()
          ..sort((a, b) => a.createdAt.compareTo(b.createdAt));
      }
      final cursor = jsonEncode(
        _historyCursors[_historyKey(conversationId, role)],
      );
      if (!visited.add(cursor)) throw StateError('历史分页结果无效，请重新加载');
      result = await query(conversationId, characterId: role, older: true);
    }
  }

  Future<OwnedConversationPage> conversationPage({
    String? characterId,
    String keyword = '',
    ConversationListCursor? cursor,
    ConversationListFilter filter = const ConversationListFilter(),
  }) async {
    final role = selectRole(characterId);
    final result = await query(
      '',
      characterId: role,
      keyword: keyword.trim().toLowerCase(),
      older: cursor != null,
      listPage: cursor ?? const ConversationListCursor('', {}),
      listFilter: filter,
    );
    final rows = <String, ConversationDto>{};
    _mergeConversationRows(rows, result, role);
    return (
      rows: rows.values.toList()
        ..sort((a, b) => b.updatedAt.compareTo(a.updatedAt)),
      cursor: result['nextListPage'] as ConversationListCursor?,
    );
  }

  void _mergeConversationRows(
    Map<String, ConversationDto> rows,
    Map<String, dynamic> result,
    String role,
  ) {
    for (final row
        in (result['historicalConversations'] as List? ?? [])
            .whereType<Map>()) {
      final value = ConversationDto.fromJson(
        ownedConversationRow(
          row,
          (row['ownerId'] ??
                  (result['executionScope'] as Map)['targetDeviceId'])
              .toString(),
          characterId: role,
        ),
      );
      if (value.id.isNotEmpty) rows.putIfAbsent(value.id, () => value);
    }
    for (final snapshot in [
      result['historicalSnapshot'],
      result['snapshot'],
    ].whereType<Map>()) {
      final values = (snapshot['resources'] as List? ?? [])
          .whereType<Map>()
          .where((row) => row['kind'] == 'conversation' && row['body'] is Map);
      for (final resource in values) {
        final row = resource['body'] as Map;
        final resourceRole = (resource['roleId'] ?? '').toString().trim();
        final value = ConversationDto.fromJson(
          ownedConversationRow(
            row,
            snapshot['ownerId'].toString(),
            characterId: resourceRole.isEmpty ? role : resourceRole,
          ),
        );
        if (value.id.isNotEmpty) rows[value.id] = value;
      }
    }
  }

  Future<List<ConversationDto>> _loadConversations(
    String role,
    String keyword,
  ) async {
    var result = await query('', characterId: role, keyword: keyword);
    final rows = <String, ConversationDto>{};
    final visited = <String>{};
    for (;;) {
      _mergeConversationRows(rows, result, role);
      if (!hasMore('', characterId: role, keyword: keyword)) {
        return rows.values.toList()
          ..sort((a, b) => b.updatedAt.compareTo(a.updatedAt));
      }
      final cursor = jsonEncode(
        _historyCursors[_historyKey('', role, keyword)],
      );
      if (!visited.add(cursor) || rows.length > 32768) {
        throw StateError('会话分页结果无效，请重新加载');
      }
      result = await query(
        '',
        characterId: role,
        older: true,
        keyword: keyword,
      );
    }
  }

  Map<String, dynamic> _ownedResponseData(dynamic response) {
    if (response is Map && response['code'] == 200 && response['data'] is Map) {
      return Map<String, dynamic>.from(response['data'] as Map);
    }
    if (response is Map) return Map<String, dynamic>.from(response);
    throw StateError('群聊管理响应格式无效');
  }

  Future<OwnedGroupState?> groupState(
    String conversationId, {
    String? characterId,
  }) async {
    final id =
        parseConversationReference(conversationId)?['id']?.toString() ??
        conversationId;
    if (id.trim().isEmpty) return null;
    final role = selectRole(characterId);
    final result = await query(id, characterId: role);
    final snapshot = result['snapshot'];
    if (snapshot is Map && snapshot['group'] is Map) {
      return OwnedGroupState.fromJson(
        Map<String, dynamic>.from(snapshot['group'] as Map),
      );
    }
    return null;
  }

  Future<OwnedGroupState> inviteGroupMembers(
    String conversationId, {
    required String characterId,
    required int expectedMembershipRevision,
    required List<Map<String, dynamic>> members,
  }) async {
    final origin = parseConversationReference(conversationId);
    final response = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/${Uri.encodeComponent(origin?['id']?.toString() ?? conversationId)}/members',
      data: {
        'requestId': _localRequestId(),
        'characterId': characterId,
        'expectedMembershipRevision': expectedMembershipRevision,
        'members': members,
      },
    );
    final data = _ownedResponseData(response);
    if (data['saved'] != true || data['group'] is! Map) {
      throw StateError('群成员尚未获得数据所有者确认');
    }
    revision++;
    _resources.clear();
    return OwnedGroupState.fromJson(
      Map<String, dynamic>.from(data['group'] as Map),
    );
  }

  Future<OwnedGroupState> createGroupConversation({
    required String characterId,
    required List<Map<String, dynamic>> members,
    String projectId = '',
  }) async {
    final normalizedProjectId = projectId.trim();
    final response = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/group',
      data: {
        'requestId': _localRequestId(),
        'characterId': characterId,
        if (normalizedProjectId.isNotEmpty) 'projectId': normalizedProjectId,
        'members': members,
      },
    );
    final data = _ownedResponseData(response);
    final group = data['group'];
    final acknowledgement = data['acknowledgement'];
    if (data['saved'] != true ||
        group is! Map ||
        acknowledgement is! Map ||
        (acknowledgement['ownerId'] ?? '').toString().isEmpty) {
      throw StateError('群聊尚未获得数据所有者确认');
    }
    revision++;
    _resources.clear();
    final parsed = OwnedGroupState.fromJson(Map<String, dynamic>.from(group));
    return OwnedGroupState(
      conversationId: conversationReference({
        'ownerId': acknowledgement['ownerId'],
        'id': parsed.conversationId,
      }),
      conversationRoleId: parsed.conversationRoleId,
      roleOwnerId: parsed.roleOwnerId,
      title: parsed.title,
      membershipRevision: parsed.membershipRevision,
      settingsRevision: parsed.settingsRevision,
      allowCharacterMentions: parsed.allowCharacterMentions,
      maxAutoReplies: parsed.maxAutoReplies,
      members: parsed.members,
    );
  }

  Future<OwnedGroupState> removeGroupMember(
    String conversationId, {
    required String characterId,
    required String memberId,
    required int expectedMembershipRevision,
  }) async {
    final origin = parseConversationReference(conversationId);
    final response = await _api.deleteWithResponse<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/${Uri.encodeComponent(origin?['id']?.toString() ?? conversationId)}/members/${Uri.encodeComponent(memberId)}',
      data: {
        'requestId': _localRequestId(),
        'characterId': characterId,
        'expectedMembershipRevision': expectedMembershipRevision,
      },
    );
    final data = _ownedResponseData(response);
    if (data['saved'] != true || data['group'] is! Map) {
      throw StateError('群成员变更尚未获得数据所有者确认');
    }
    revision++;
    _resources.clear();
    return OwnedGroupState.fromJson(
      Map<String, dynamic>.from(data['group'] as Map),
    );
  }

  Future<OwnedGroupState> updateGroupSettings(
    String conversationId, {
    required String characterId,
    required int expectedSettingsRevision,
    String? name,
    bool? allowCharacterMentions,
    int? maxAutoReplies,
  }) async {
    final origin = parseConversationReference(conversationId);
    final response = await _api.patch<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/${Uri.encodeComponent(origin?['id']?.toString() ?? conversationId)}/group-settings',
      data: {
        'requestId': _localRequestId(),
        'characterId': characterId,
        'expectedSettingsRevision': expectedSettingsRevision,
        if (name != null) 'name': name,
        if (allowCharacterMentions != null)
          'allowCharacterMentions': allowCharacterMentions,
        if (maxAutoReplies != null) 'maxAutoReplies': maxAutoReplies,
      },
    );
    final data = _ownedResponseData(response);
    if (data['saved'] != true || data['group'] is! Map) {
      throw StateError('群设置尚未获得数据所有者确认');
    }
    revision++;
    _resources.clear();
    return OwnedGroupState.fromJson(
      Map<String, dynamic>.from(data['group'] as Map),
    );
  }

  Future<Map<String, dynamic>> requestGroupReplies(
    String conversationId, {
    required String characterId,
    required String sourceMessageId,
    required List<Map<String, dynamic>> members,
  }) async {
    final origin = parseConversationReference(conversationId);
    final response = await _api.post<Map<String, dynamic>>(
      '/api/device-mesh/v1/business/conversations/${Uri.encodeComponent(origin?['id']?.toString() ?? conversationId)}/reply-requests',
      data: {
        'requestId': _localRequestId(),
        'characterId': characterId,
        'sourceMessageId': sourceMessageId,
        'members': members,
      },
    );
    final data = _ownedResponseData(response);
    if (data['saved'] != true) {
      throw StateError('点名回复尚未获得数据所有者确认');
    }
    revision++;
    _resources.clear();
    return data;
  }

  Stream<Map<String, dynamic>> sendGroup({
    required String requestId,
    required String message,
    required String conversationId,
    required String characterId,
    required OwnedGroupState group,
    required List<Map<String, dynamic>> mentions,
    int? modelConfigId,
    String? reasoningEffort,
    bool? reasoningEnabled,
    String? permissionMode,
    String? messageStyle,
    Map<String, dynamic>? context,
    List<Map<String, dynamic>>? attachments,
    bool discussionMode = false,
  }) async* {
    if (!enabled) throw StateError('设备服务尚未就绪');
    if (_activeRequests.containsKey(requestId)) throw StateError('当前请求正在执行');
    final origin = parseConversationReference(conversationId);
    final role = selectRole(characterId);
    final view = await query(conversationId, characterId: role);
    final expectedScope = Map<String, dynamic>.from(
      view['executionScope'] as Map,
    );
    if (_preSendScopeFields.any((key) => expectedScope[key] == null) ||
        (expectedScope['conversationRoleId'] ?? '').toString().isEmpty) {
      throw StateError('发送前无法确认群聊角色、权限与数据归属');
    }
    final token = CancelToken();
    final captured = revision;
    _activeRequests[requestId] = token;
    try {
      final stream = await _api.postStream(
        '/api/device-mesh/v1/business/messages',
        data: {
          'requestId': requestId,
          'message': message,
          'characterId': role,
          if (modelConfigId != null) 'modelConfigId': modelConfigId,
          if (reasoningEffort != null) 'reasoningEffort': reasoningEffort,
          if (reasoningEnabled != null) 'reasoningEnabled': reasoningEnabled,
          if (permissionMode != null) 'permissionMode': permissionMode,
          if (messageStyle != null) 'messageStyle': messageStyle,
          'expectedExecutionScope': expectedScope,
          if (origin != null) 'conversationId': origin['id'],
          if (origin != null) 'conversationOrigin': origin,
          if (context != null)
            'context': {
              ...context,
              if (origin != null) 'conversationId': origin['id'],
            },
          if (attachments != null) 'attachments': attachments,
          'mentions': discussionMode
              ? const <Map<String, dynamic>>[]
              : mentions,
          'group': {
            'expectedMembershipRevision': group.membershipRevision,
            'expectedSettingsRevision': group.settingsRevision,
            'mode': discussionMode ? 'discussion' : 'standard',
          },
        },
        headers: {'Accept': 'text/event-stream'},
        cancelToken: token,
      );
      await for (final event in decodeOwnedGroupChatStream(stream, requestId)) {
        if (captured != revision || token.isCancelled)
          throw StateError('服务状态已变化，迟到群聊已拦截');
        final result = event['data'];
        if (event['type'] == 'group.completed' && result is Map) {
          final deliveries = (result['deliveries'] as List? ?? [])
              .whereType<Map>()
              .map((row) {
                final delivery = Map<String, dynamic>.from(row);
                final scope = delivery['executionScope'];
                final id = (delivery['conversationId'] ?? conversationId)
                    .toString();
                if (scope is Map) {
                  final reference = conversationReference(
                    origin ?? {'ownerId': scope['resourceOwnerId'], 'id': id},
                  );
                  delivery['sourceConversationId'] = id;
                  delivery['conversationId'] = reference;
                }
                return delivery;
              })
              .toList(growable: false);
          yield {
            ...event,
            'data': {
              ...Map<String, dynamic>.from(result),
              'conversationId': conversationReference(
                origin ??
                    {
                      'ownerId': expectedScope['resourceOwnerId'],
                      'id': result['conversationId'] ?? conversationId,
                    },
              ),
              'deliveries': deliveries,
            },
          };
          continue;
        }
        final id = (event['conversationId'] ?? '').toString();
        if (id.isNotEmpty && origin != null) {
          yield {
            ...event,
            'sourceConversationId': id,
            'conversationId': conversationReference(origin),
          };
          continue;
        }
        yield event;
      }
    } finally {
      if (identical(_activeRequests[requestId], token))
        _activeRequests.remove(requestId);
    }
  }

  Stream<Map<String, dynamic>> send({
    required String requestId,
    required String message,
    String? conversationId,
    String? projectId,
    String? characterId,
    int? modelConfigId,
    String? reasoningEffort,
    bool? reasoningEnabled,
    String? permissionMode,
    String? messageStyle,
    Map<String, dynamic>? context,
    List<Map<String, dynamic>>? attachments,
    Map<String, dynamic>? quote,
  }) async* {
    if (!enabled) throw StateError('设备服务尚未就绪');
    if (_activeRequests.containsKey(requestId)) throw StateError('当前请求正在执行');
    final origin = parseConversationReference(conversationId ?? '');
    final token = CancelToken();
    final captured = revision;
    _activeRequests[requestId] = token;
    try {
      final role = selectRole(characterId);
      final expectedScope = await _loadChatExecutionScope(
        role: role,
        conversationId: conversationId,
      );
      if (captured != revision || token.isCancelled) {
        throw StateError('发送前无法确认当前角色、权限与数据归属');
      }
      if (quote != null &&
          (quote['expectedExecutionScope'] is! Map ||
              _authorityStamp(quote['expectedExecutionScope'] as Map) !=
                  _authorityStamp(expectedScope))) {
        throw StateError('引用消息的 Core、角色或归属已变化，请重新选择');
      }
      final stream = await _api.postStream(
        '/api/device-mesh/v1/business/messages',
        data: {
          'requestId': requestId,
          'message': message,
          'characterId': role,
          if (modelConfigId != null) 'modelConfigId': modelConfigId,
          if (reasoningEffort != null) 'reasoningEffort': reasoningEffort,
          if (reasoningEnabled != null) 'reasoningEnabled': reasoningEnabled,
          if (permissionMode != null) 'permissionMode': permissionMode,
          if (messageStyle != null) 'messageStyle': messageStyle,
          'expectedExecutionScope': expectedScope,
          if (quote != null) 'quote': quote,
          if (quote != null &&
              quote['ownerId'] != expectedScope['resourceOwnerId'])
            'historicalRoleId': quote['characterId'],
          if (conversationId?.isNotEmpty == true)
            'conversationId': origin?['id'] ?? conversationId,
          if (projectId?.isNotEmpty == true) 'projectId': projectId,
          if (origin != null) 'conversationOrigin': origin,
          if (context != null)
            'context': {
              ...context,
              if (origin != null) 'conversationId': origin['id'],
            },
          if (attachments != null) 'attachments': attachments,
        },
        headers: {'Accept': 'text/event-stream'},
        cancelToken: token,
      );
      await for (final event in decodeOwnedChatStream(stream, requestId)) {
        if (captured != revision || token.isCancelled)
          throw StateError('服务状态已变化，迟到回复已拦截');
        final result = event['data'];
        final scope = result is Map
            ? result['executionScope']
            : event['executionScope'];
        final id = result is Map
            ? result['conversationId']
            : event['conversationId'];
        if (scope is Map && id is String && id.isNotEmpty) {
          final reference = conversationReference(
            result is Map && result['conversationOrigin'] is Map
                ? result['conversationOrigin'] as Map
                : origin ?? {'ownerId': scope['resourceOwnerId'], 'id': id},
          );
          yield {
            ...event,
            if (event['type'] == 'task') 'sourceApi': _api,
            'sourceConversationId': id,
            'conversationId': reference,
            if (result is Map)
              'data': {
                ...result,
                'sourceConversationId': id,
                'conversationId': reference,
              },
          };
        } else {
          yield event;
        }
      }
    } finally {
      if (identical(_activeRequests[requestId], token))
        _activeRequests.remove(requestId);
    }
  }

  Future<void> interrupt([String requestId = '']) async {
    final target = requestId.trim().isNotEmpty
        ? requestId.trim()
        : (_activeRequests.length == 1 ? _activeRequests.keys.first : '');
    if (target.isEmpty) return;
    await _api.post(
      '/api/device-mesh/v1/business/messages/${Uri.encodeComponent(target)}/interrupt',
    );
  }

  void stopRequest(String requestId, String message) {
    final token = _activeRequests.remove(requestId);
    if (token != null) {
      try {
        unawaited(
          _api
              .post(
                '/api/device-mesh/v1/business/messages/${Uri.encodeComponent(requestId)}/interrupt',
              )
              .catchError((Object error, StackTrace stackTrace) {
                print("[original-error] $error\n$stackTrace");
                return null;
              }),
        );
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
      }
    }
    token?.cancel(message);
    notice = message;
  }

  void stopLocal(String message) {
    revision++;
    _resources.clear();
    _historyCursors.clear();
    _summaryViews.clear();
    _historyScopes.clear();
    _historyRequests.clear();
    _queryFlights.clear();
    _conversationLoads.clear();
    for (final entry in _activeRequests.entries) {
      try {
        unawaited(
          _api
              .post(
                '/api/device-mesh/v1/business/messages/${Uri.encodeComponent(entry.key)}/interrupt',
              )
              .catchError((Object error, StackTrace stackTrace) {
                print("[original-error] $error\n$stackTrace");
                return null;
              }),
        );
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
      }
      final token = entry.value;
      token.cancel(message);
    }
    _activeRequests.clear();
    notice = message;
    unawaited(_saveProviderState());
  }
}
