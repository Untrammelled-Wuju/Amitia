import 'dart:async';

import 'package:amitia_app/core/backend_transport/backend_service_api.dart';
import 'package:amitia_app/core/models/conversation.dart';
import 'package:amitia_app/core/services/chat_service.dart';
import 'package:amitia_app/core/services/device_owned_chat_service.dart';
import 'package:amitia_app/core/settings/chat_permission_preferences.dart';
import 'package:amitia_app/core/settings/chat_appearance_preferences.dart';
import 'package:amitia_app/features/chat/runtime/conversation_runtime_controller.dart';
import 'package:amitia_app/shared/models/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _FakeBackendApi extends Fake implements BackendServiceApi {}

class _FakeOwnedService extends DeviceOwnedChatService {
  _FakeOwnedService() : super(_FakeBackendApi()) {
    enabled = true;
    coreId = 'core';
  }

  late _FakeChatService owner;

  Map<String, dynamic> scope() => {
    'coreId': coreId,
    'roleId': 'role',
    'resourceOwnerId': 'device',
    'roleOwnerId': 'device',
  };

  @override
  Future<bool> refresh() async => enabled;

  @override
  Future<void> poll() async {}

  @override
  Future<Map<String, dynamic>> runtime(
    String operation, {
    Map<String, dynamic> body = const {},
    String characterId = '',
  }) async {
    owner.runtimeOperations.add(operation);
    owner.runtimeBodies.add(Map<String, dynamic>.from(body));
    return <String, dynamic>{
      'items': operation == 'queue/list' ? owner.runtimeQueueItems : const [],
      'accepted': true,
      'status': 'queued',
    };
  }

  @override
  Future<Map<String, dynamic>> query(
    String conversationId, {
    String? characterId,
    bool older = false,
    String keyword = '',
    ConversationListCursor? listPage,
    ConversationListFilter listFilter = const ConversationListFilter(),
  }) async => {
    'conversationId': conversationId,
    'executionScope': scope(),
    if (owner.groupSnapshot != null) 'snapshot': {'group': owner.groupSnapshot},
  };

  @override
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
  }) {
    owner.submittedRequestId = requestId;
    owner.submittedGroupMentions = mentions;
    owner.submittedGroupDiscussionMode = discussionMode;
    return owner.groupStream!.stream;
  }

  @override
  List<MessageDto> messages(Map<String, dynamic> result) =>
      owner.snapshotMessages?.call(result['conversationId'].toString()) ?? [];

  @override
  bool hasMore(
    String conversationId, {
    String? characterId,
    String keyword = '',
  }) => false;

  @override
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
    if (owner.submitError != null) throw owner.submitError!;
    owner.submitCount++;
    owner.submittedMessage = message;
    owner.submittedStyle = messageStyle ?? '';
    owner.submittedRequestId = requestId;
    if (owner.streamed != null) {
      yield* owner.streamed!.stream;
      return;
    }
    final id = conversationId?.isNotEmpty == true
        ? conversationId!
        : 'conversation-1';
    yield {'type': 'started', 'conversationId': id, 'executionScope': scope()};
    yield {
      'type': 'completed',
      'data': {
        'conversationId': id,
        'executionScope': scope(),
        'reply': '回答',
        if (owner.completedCitationSnapshot.isNotEmpty)
          'citationSnapshot': owner.completedCitationSnapshot,
        'saved': true,
        'memoryStatus': 'completed',
      },
    };
    if (owner.failAfterCompleted) {
      throw StateError('connection closed after commit');
    }
  }
}

class _FakeChatService extends ChatService {
  _FakeChatService(this.events, {this.submitError})
    : super(_FakeBackendApi(), owned: _FakeOwnedService()) {
    (owned as _FakeOwnedService).owner = this;
  }

  final StreamController<ChatStreamEvent> events;
  final Object? submitError;
  String submittedMessage = '';
  String submittedRequestId = '';
  String submittedStyle = '';
  List<Map<String, dynamic>> submittedGroupMentions = const [];
  bool submittedGroupDiscussionMode = false;
  int submitCount = 0;
  final List<String> runtimeOperations = <String>[];
  final List<Map<String, dynamic>> runtimeBodies = <Map<String, dynamic>>[];
  List<Map<String, dynamic>> runtimeQueueItems = const [];
  Completer<void>? mutation;
  List<MessageDto> Function(String)? snapshotMessages;
  List<AssistantTurnDto> snapshotTurns = [];
  bool failAfterCompleted = false;
  StreamController<Map<String, dynamic>>? streamed;
  StreamController<Map<String, dynamic>>? groupStream;
  Map<String, dynamic>? groupSnapshot;
  bool moreTurns = false;
  String turnCursor = '';
  String requestedTurnCursor = '';
  int snapshotCount = 0;
  List<Map<String, dynamic>> completedCitationSnapshot =
      const <Map<String, dynamic>>[];
  Completer<AssistantTurnPageDto>? pendingTurnPage;

  @override
  Future<AssistantTurnPageDto> getAssistantTurnPage(
    String conversationId, {
    int before = 0,
    String cursor = '',
    int limit = 50,
  }) async {
    requestedTurnCursor = cursor;
    return pendingTurnPage?.future ??
        const AssistantTurnPageDto(items: [], nextBefore: 0, hasMore: false);
  }

  @override
  Future<void> deleteMessage(
    String messageId, {
    Map<String, dynamic>? expectedScope,
    String? expectedOwnerId,
    int? expectedRevision,
  }) async {
    await mutation?.future;
  }

  @override
  Future<void> updateMessage(
    String messageId,
    String content, {
    Map<String, dynamic>? expectedScope,
    String? expectedOwnerId,
    int? expectedRevision,
  }) async {
    await mutation?.future;
  }

  @override
  ChatStreamCancellation createStreamCancellation() => ChatStreamCancellation();

  @override
  Stream<ChatStreamEvent> conversationEvents({
    required String conversationId,
    required int afterSequence,
    required ChatStreamCancellation cancellation,
  }) {
    return events.stream;
  }

  @override
  Future<ConversationSnapshotDto> conversationSnapshot(
    String conversationId,
  ) async {
    snapshotCount++;
    return ConversationSnapshotDto(
      version: 1,
      revision: 1,
      lastEventSequence: 0,
      conversation: ConversationDto(
        id: conversationId,
        title: '测试会话',
        channel: 'web',
        source: 'mobile',
        reasoningEnabled: 1,
      ),
      workspace: null,
      messages: snapshotMessages?.call(conversationId) ?? const <MessageDto>[],
      turns: snapshotTurns,
      messageNextBefore: 0,
      hasMoreMessages: false,
      turnNextBefore: 0,
      turnNextCursor: turnCursor,
      hasMoreTurns: moreTurns,
      activeTurn: null,
      approvals: const <Map<String, dynamic>>[],
    );
  }
}

Map<String, dynamic> _event({
  required int sequence,
  required String id,
  required String type,
  String status = '',
  String requestId = 'request-1',
}) {
  return <String, dynamic>{
    'version': 1,
    'eventId': id,
    'eventSequence': sequence,
    'conversationId': 'conversation-1',
    'requestId': requestId,
    'executionId': 'execution-1',
    'turnId': 'turn-1',
    'turnSequence': 1,
    'type': type,
    'status': status,
    'payload': <String, dynamic>{},
    'createdAt': '2026-09-21T10:00:00Z',
  };
}

void main() {
  test('群成员并发流各自更新且分别完成', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final phases = StreamController<Map<String, dynamic>>();
    final service = _FakeChatService(events)
      ..groupStream = phases
      ..groupSnapshot = {
        'conversationId': 'conversation-1',
        'conversationRoleId': 'role',
        'roleOwnerId': 'device',
        'members': [
          {
            'memberId': 'a',
            'characterId': 'role-a',
            'characterName': '甲',
            'characterAvatar': 'avatar-a',
            'status': 'active',
          },
          {
            'memberId': 'b',
            'characterId': 'role-b',
            'characterName': '乙',
            'characterAvatar': 'avatar-b',
            'status': 'active',
          },
        ],
      };
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1', characterId: 'role');
    final sending = controller.sendText('@所有成员 你好');
    await Future<void>.delayed(Duration.zero);
    Future<void> emit(Map<String, dynamic> event) async {
      phases.add(event);
      await Future<void>.delayed(Duration.zero);
    }

    final scopeA = {
      ...(service.owned as _FakeOwnedService).scope(),
      'roleId': 'role-a',
      'requestId': 'child-a',
    };
    final scopeB = {
      ...(service.owned as _FakeOwnedService).scope(),
      'roleId': 'role-b',
      'requestId': 'child-b',
    };
    Map<String, dynamic> member(
      String type,
      String id,
      int index,
      Map<String, dynamic> scope,
    ) => {
      'type': type,
      'conversationId': 'conversation-1',
      'groupRoundId': 'round',
      'deliveryId': id,
      'childRequestId': scope['requestId'],
      'deliveryIndex': index,
      'characterId': scope['roleId'],
      'characterName': id == 'a' ? '甲' : '乙',
      'executionScope': scope,
    };
    await emit(member('group.delivery.started', 'a', 0, scopeA));
    await emit(member('group.delivery.started', 'b', 1, scopeB));
    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 1,
          id: 'start-a',
          type: 'turn.started',
          requestId: 'child-a',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(
      controller.messages
          .where((message) => message.role == MessageRole.assistant)
          .length,
      2,
    );
    await emit(member('started', 'a', 0, scopeA));
    await emit(member('started', 'b', 1, scopeB));
    await emit({...member('delta', 'a', 0, scopeA), 'text': '甲回复'});
    await emit({...member('delta', 'b', 1, scopeB), 'text': '乙回复'});
    await emit(member('group.delivery.completed', 'b', 1, scopeB));
    events.add(const ChatStreamEvent('snapshot.required', {}));
    await Future<void>.delayed(const Duration(milliseconds: 20));
    final rows = controller.messages
        .where((message) => message.deliveryId.isNotEmpty)
        .toList();
    expect(rows.map((message) => message.content), ['甲回复', '乙回复']);
    expect(rows.map((message) => message.characterAvatar), [
      'avatar-a',
      'avatar-b',
    ]);
    expect(rows.map((message) => message.status), [
      MessageStatus.streaming,
      MessageStatus.delivered,
    ]);
    expect(controller.sending, isTrue);
    await emit(member('group.delivery.completed', 'a', 0, scopeA));
    await emit({
      'type': 'group.completed',
      'data': {
        'conversationId': 'conversation-1',
        'userMessageId': '${service.submittedRequestId}/user',
        'deliveries': [
          {
            'requestId': 'child-a',
            'deliveryId': 'a',
            'groupRoundId': 'round',
            'executionScope': scopeA,
            'reply': '甲回复',
            'saved': true,
          },
          {
            'requestId': 'child-b',
            'deliveryId': 'b',
            'groupRoundId': 'round',
            'executionScope': scopeB,
            'reply': '乙回复',
            'saved': true,
          },
        ],
      },
    });
    await phases.close();
    await sending;
    expect(
      controller.messages
          .where((message) => message.deliveryId.isNotEmpty)
          .length,
      2,
    );
    expect(controller.sending, isFalse);
    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 1,
          id: 'late-group-start',
          type: 'turn.started',
          requestId: 'child-b',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(controller.sending, isFalse);
    controller.dispose();
    await events.close();
  });
  test('群聊讨论模式发送空点名并声明讨论调度', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final phases = StreamController<Map<String, dynamic>>();
    final service = _FakeChatService(events)
      ..groupStream = phases
      ..groupSnapshot = {
        'conversationId': 'conversation-1',
        'conversationRoleId': 'role',
        'roleOwnerId': 'device',
        'membershipRevision': 1,
        'settingsRevision': 2,
        'groupSettings': {'allowCharacterMentions': true, 'maxAutoReplies': 6},
        'members': [
          {
            'memberId': 'a',
            'characterId': 'role-a',
            'characterName': '甲',
            'status': 'active',
          },
          {
            'memberId': 'b',
            'characterId': 'role-b',
            'characterName': '乙',
            'status': 'active',
          },
        ],
      };
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1', characterId: 'role');
    controller.setGroupDiscussionMode(true);
    final sending = controller.sendText('讨论小商家服务方案');
    await Future<void>.delayed(Duration.zero);
    expect(service.submittedGroupDiscussionMode, isTrue);
    expect(service.submittedGroupMentions, isEmpty);
    phases.add({
      'type': 'group.completed',
      'data': {
        'conversationId': 'conversation-1',
        'userMessageId': '${service.submittedRequestId}/user',
        'deliveries': [],
      },
    });
    await phases.close();
    await sending;
    controller.dispose();
    await events.close();
  });
  test('发送立即显示占位，思考和正文分别结束且等待保存确认', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final phases = StreamController<Map<String, dynamic>>();
    final service = _FakeChatService(events)..streamed = phases;
    final controller = ConversationRuntimeController(service);
    final sending = controller.sendText('你好');
    await Future<void>.delayed(Duration.zero);
    ChatMessage assistant() => controller.messages
        .where((m) => m.role == MessageRole.assistant)
        .single;
    expect(assistant().status, MessageStatus.queued);
    Future<void> emit(Map<String, dynamic> event) async {
      phases.add(event);
      await Future<void>.delayed(Duration.zero);
    }

    await emit({
      'type': 'started',
      'conversationId': 'conversation-1',
      'executionScope': (service.owned as _FakeOwnedService).scope(),
    });
    expect(assistant().status, MessageStatus.streaming);
    await emit({'type': 'delta', 'reasoning': true, 'text': '思考内容'});
    expect(assistant().reasoningComplete, isFalse);
    await emit({'type': 'reasoning-completed'});
    await emit({'type': 'delta', 'text': '正文'});
    expect(assistant().reasoningComplete, isTrue);
    await emit({'type': 'output-completed'});
    expect(assistant().outputComplete, isTrue);
    expect(assistant().sourceRevision, isNull);
    expect(controller.sending, isTrue);
    await emit({
      'type': 'completed',
      'data': {'reply': '正文', 'reasoning': '思考内容', 'saved': true},
    });
    await phases.close();
    await sending;
    expect(assistant().status, MessageStatus.delivered);
    expect(controller.sending, isFalse);
    controller.dispose();
    await events.close();
  });

  test('直接回复流中的工具事件实时生成执行过程', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final phases = StreamController<Map<String, dynamic>>();
    final service = _FakeChatService(events)..streamed = phases;
    final controller = ConversationRuntimeController(service);
    final sending = controller.sendText('调用显示状态');
    await Future<void>.delayed(Duration.zero);
    final requestId = service.submittedRequestId;
    final scope = <String, dynamic>{
      ...(service.owned as _FakeOwnedService).scope(),
      'requestId': requestId,
      'turnId': 'turn-live',
      'executionId': 'execution-live',
    };
    phases.add({
      'type': 'started',
      'conversationId': 'conversation-1',
      'executionScope': scope,
    });
    phases.add({
      'type': 'tool-started',
      'executionScope': scope,
      'progress': {
        'toolCallId': 'call-live',
        'toolName': 'android.display.status',
        'arguments': '{}',
      },
    });
    phases.add({
      'type': 'tool-completed',
      'executionScope': scope,
      'progress': {
        'toolCallId': 'call-live',
        'toolName': 'android.display.status',
        'result': '{"state":"ready"}',
        'status': 'SUCCESS',
      },
    });
    await Future<void>.delayed(const Duration(milliseconds: 30));

    final duringTool = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    final toolItems =
        duringTool.assistantTurn?.items
            .where((item) => item.type == 'tool_call')
            .toList() ??
        const <AssistantTurnItemDto>[];
    expect(toolItems, hasLength(1));
    expect(toolItems.single.toolName, 'android.display.status');
    expect(toolItems.single.status, 'completed');
    expect(toolItems.single.resultJson, contains('"state":"ready"'));

    phases.add({'type': 'delta', 'executionScope': scope, 'text': '已完成'});
    phases.add({
      'type': 'completed',
      'data': {
        'saved': true,
        'requestId': requestId,
        'executionScope': scope,
        'reply': '已完成',
      },
    });
    await phases.close();
    await sending;
    final completed = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(completed.status, MessageStatus.delivered);
    expect(
      completed.assistantTurn?.items.any((item) => item.type == 'tool_call'),
      isTrue,
    );
    controller.dispose();
    await events.close();
  });

  test('保存成功后的连接异常不能把回复改回中断', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events)..failAfterCompleted = true;
    final controller = ConversationRuntimeController(service);
    await controller.sendText('你好');
    expect(
      controller.messages
          .where((message) => message.role == MessageRole.assistant)
          .single
          .status,
      MessageStatus.delivered,
    );
    expect(controller.lastError, isNull);
    controller.dispose();
    await events.close();
  });

  test('失败终态将完整原始错误投影到助手消息', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final phases = StreamController<Map<String, dynamic>>();
    final service = _FakeChatService(events)..streamed = phases;
    final controller = ConversationRuntimeController(service);
    final sending = controller.sendText('调用工具');
    await Future<void>.delayed(Duration.zero);
    phases.add({
      'type': 'started',
      'conversationId': 'conversation-1',
      'executionScope': (service.owned as _FakeOwnedService).scope(),
    });
    phases.add({
      'type': 'failed',
      'message': 'tool execution cancelled: device_authority_expired',
      'errorCode': 'task_execution_failed',
      'userMessage': 'tool execution cancelled: device_authority_expired',
      'internalMessage': 'tool execution cancelled: device_authority_expired',
      'error': 'tool execution cancelled: device_authority_expired',
      'detail': 'tool execution cancelled: device_authority_expired',
      'cause': 'device_authority_expired',
      'rawError': 'tool execution cancelled: device_authority_expired',
      'data': {'saved': false},
    });
    await phases.close();
    await sending;
    final assistant = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(assistant.status, MessageStatus.error);
    expect(assistant.runtimeErrorDetail, contains('rawError'));
    expect(assistant.runtimeErrorDetail, contains('device_authority_expired'));
    expect(controller.lastError, isNull);
    controller.dispose();
    await events.close();
  });

  test('已保存消息恢复为完成执行时同步清除中断状态', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    service.snapshotMessages = (_) => [
      MessageDto(
        id: 'reply',
        conversationId: 'conversation-1',
        role: 'assistant',
        content: '成功回复',
        status: 'interrupted',
        createdAt: '2026-10-24T00:00:00Z',
      ),
    ];
    service.snapshotTurns = [
      AssistantTurnDto(
        id: 'turn-1',
        conversationId: 'conversation-1',
        requestId: 'request-1',
        executionId: 'execution-1',
        status: 'completed',
        items: [
          AssistantTurnItemDto(
            id: 'text-1',
            turnId: 'turn-1',
            conversationId: 'conversation-1',
            type: 'text',
            status: 'completed',
            messageId: 'reply',
            content: '成功回复',
          ),
        ],
      ),
    ];
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1');
    expect(controller.messages.single.status, MessageStatus.delivered);
    expect(controller.messages.single.assistantTurn!.status, 'completed');
    controller.dispose();
    await events.close();
  });

  test('快照暂时缺少刚完成的 Turn 时保留工具执行流', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    service.snapshotMessages = (_) => [
      MessageDto(
        id: 'reply',
        conversationId: 'conversation-1',
        requestId: 'request-1',
        role: 'assistant',
        content: '工具执行完成',
        status: 'completed',
        createdAt: '2026-11-03T07:00:00Z',
      ),
    ];
    service.snapshotTurns = [
      const AssistantTurnDto(
        id: 'turn-1',
        conversationId: 'conversation-1',
        requestId: 'request-1',
        executionId: 'execution-1',
        status: 'completed',
        items: [
          AssistantTurnItemDto(
            id: 'call-1',
            turnId: 'turn-1',
            conversationId: 'conversation-1',
            sequence: 1,
            type: 'tool_call',
            status: 'completed',
            callId: 'call-1',
            toolName: 'android.display.status',
          ),
          AssistantTurnItemDto(
            id: 'result-1',
            turnId: 'turn-1',
            conversationId: 'conversation-1',
            sequence: 2,
            type: 'tool_result',
            status: 'completed',
            callId: 'call-1',
            toolName: 'android.display.status',
            resultJson: '{"state":"ready"}',
          ),
        ],
      ),
    ];
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1');
    expect(
      controller.messages.single.assistantTurn?.items
          .where((item) => item.type.startsWith('tool_'))
          .length,
      2,
    );

    service.snapshotTurns = [];
    events.add(const ChatStreamEvent('snapshot.required', {}));
    await Future<void>.delayed(const Duration(milliseconds: 50));

    final assistant = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(assistant.assistantTurn?.status, 'completed');
    expect(
      assistant.assistantTurn?.items
          .where((item) => item.type.startsWith('tool_'))
          .length,
      2,
    );
    controller.dispose();
    await events.close();
  });

  test('事件流异常结束立即读取快照校正', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1');
    final before = service.snapshotCount;

    events.addError(StateError('stream interrupted'));
    await Future<void>.delayed(const Duration(milliseconds: 80));

    expect(service.snapshotCount, greaterThan(before));
    expect(controller.lastError.toString(), contains('stream interrupted'));
    controller.dispose();
    await events.close();
  });

  test('执行历史分页使用服务端游标并在页面结束后停止', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events)
      ..moreTurns = true
      ..turnCursor = 'owner-bound-cursor';
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1');
    expect(controller.hasMoreHistory, isTrue);
    await controller.loadOlderMessages();
    expect(service.requestedTurnCursor, 'owner-bound-cursor');
    expect(controller.hasMoreHistory, isFalse);
    controller.dispose();
    await events.close();
  });

  test('切换会话后忽略延迟返回的执行历史页面', () async {
    SharedPreferences.setMockInitialValues({});
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events)
      ..moreTurns = true
      ..turnCursor = 'first-owner-page';
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('first');
    service.pendingTurnPage = Completer<AssistantTurnPageDto>();
    final pending = controller.loadOlderMessages();
    await Future<void>.delayed(Duration.zero);
    service.moreTurns = false;
    await controller.openConversation('second');
    service.pendingTurnPage!.complete(
      const AssistantTurnPageDto(
        items: [],
        nextBefore: 0,
        nextCursor: 'foreign-cursor',
        hasMore: true,
      ),
    );
    expect(await pending, isFalse);
    expect(controller.conversationId, 'second');
    expect(controller.hasMoreHistory, isFalse);
    controller.dispose();
    await events.close();
  });
  test('旧页面的编辑或删除确认不能修改后来打开的同名消息', () async {
    SharedPreferences.setMockInitialValues({});
    for (final edit in [true, false]) {
      final events = StreamController<ChatStreamEvent>.broadcast();
      final service = _FakeChatService(events);
      service.snapshotMessages = (conversationId) => [
        MessageDto(
          id: 'same-message',
          conversationId: conversationId,
          role: 'user',
          content: conversationId,
          createdAt: '2026-10-04T00:00:00Z',
        ),
      ];
      final controller = ConversationRuntimeController(service);
      await controller.openConversation('first');
      service.mutation = Completer<void>();
      final operation = edit
          ? controller.editMessage('same-message', 'edited')
          : controller.deleteMessage('same-message');
      await Future<void>.delayed(Duration.zero);
      await controller.openConversation('second');
      service.mutation!.complete();
      await operation;
      expect(controller.conversationId, 'second');
      expect(controller.messages.single.content, 'second');
      controller.dispose();
      await events.close();
    }
  });
  test('loads saved bubble mode before sending the request', () async {
    SharedPreferences.setMockInitialValues({
      chatMessageStyleStorageKey: 'bubble',
    });
    final appearance = ChatAppearancePreferencesNotifier();
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(
      service,
      appearancePreferences: appearance,
    );
    await controller.sendText('你好');
    expect(service.submittedStyle, 'bubble');
    controller.dispose();
    appearance.dispose();
    await events.close();
  });
  test('排队文字保留引用归属、正文校验和附件', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(service);
    await controller.openConversation('conversation-1', characterId: 'role');
    final scope = <String, dynamic>{
      'spaceId': 'space',
      'coreId': 'core',
      'initiatorDeviceId': 'device',
      'targetDeviceId': 'device',
      'roleOwnerId': 'device',
      'resourceOwnerId': 'device',
      'authorizationRealm': 'device',
      'roleId': 'role',
      'roleRevision': 1,
      'providerEpoch': 1,
      'targetProviderEpoch': 1,
      'modeRevision': 1,
      'permissionRevision': 1,
      'targetPermissionRevision': 1,
      'coordinated': false,
      'requestId': 'view',
      'turnId': '',
      'executionId': '',
    };
    final quoted = ChatMessage(
      id: 'original',
      sourceOwnerId: 'device',
      sourceScope: scope,
      sourceConversationId: 'conversation-1',
      sourceRevision: 3,
      characterId: 'role',
      role: MessageRole.assistant,
      type: MessageType.text,
      content: '原始回复',
      time: DateTime.now(),
      status: MessageStatus.sent,
    );
    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 1,
          id: 'queue-active-turn',
          type: 'turn.started',
          status: 'running',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(controller.isGenerating, isTrue);
    await controller.sendText(
      '按这个继续',
      replyToMessageId: quoted.id,
      replyToExcerpt: '原始回复',
      quotedMessage: quoted,
    );
    await controller.enqueueText(
      '附件消息',
      attachments: const [
        {
          'kind': 'file',
          'name': 'notes.txt',
          'mimeType': 'text/plain',
          'artifactId': 'artifact-1',
          'ownerDeviceId': 'device',
          'storageDeviceId': 'device',
          'sha256':
              'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          'sizeBytes': 10,
        },
      ],
    );
    final index = service.runtimeOperations.indexOf('queue/enqueue');
    final body = service.runtimeBodies[index];
    final quote = body['quote'] as Map;
    expect(quote['ownerId'], 'device');
    expect(quote['conversationId'], 'conversation-1');
    expect(quote['messageId'], 'original');
    expect(quote['expectedRevision'], 3);
    expect(quote['contentHash'], hasLength(64));
    final attachmentBody = service
        .runtimeBodies[service.runtimeOperations.lastIndexOf('queue/enqueue')];
    expect((attachmentBody['attachments'] as List).single['name'], 'notes.txt');
    controller.dispose();
    await events.close();
  });
  test('完成回执中的引用快照写入当前助手消息', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events)
      ..completedCitationSnapshot = const [
        {
          'marker': '[K1]',
          'kind': 'knowledge',
          'index': 1,
          'sourceId': 'source-a',
          'title': '项目资料',
          'excerpt': '项目代号是晨星。',
        },
      ];
    final controller = ConversationRuntimeController(service);
    await controller.sendText('请检索知识库资料');
    final assistant = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(assistant.citationSnapshot, service.completedCitationSnapshot);
    controller.dispose();
    await events.close();
  });
  test('自动化指示随工具事件更新，断线后按权威快照校正', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final controller = ConversationRuntimeController(_FakeChatService(events));
    await controller.openConversation('conversation-1');
    Future<void> emit(int sequence, String type, String status) async {
      events.add(
        ChatStreamEvent('agent_ui_event', {
          ..._event(
            sequence: sequence,
            id: 'automation-$sequence',
            type: type,
            status: status,
          ),
          'blockId': 'automation',
          'blockSequence': 1,
          'revision': sequence,
          'payload': {'toolName': 'android_interaction_click'},
        }),
      );
      await Future<void>.delayed(const Duration(milliseconds: 30));
    }

    await emit(1, 'turn.started', 'running');
    await emit(2, 'tool.running', 'running');
    expect(controller.automationStatus?.label, '正在点击');
    events.addError(StateError('disconnected'));
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(controller.automationStatus, isNull);
    controller.dispose();
    await events.close();
  });
  test('已中断回合不能继续作为排队消息引导目标', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final controller = ConversationRuntimeController(_FakeChatService(events));
    await controller.openConversation('conversation-1');
    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 1,
          id: 'turn-started-before-interrupt',
          type: 'turn.started',
          status: 'running',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(controller.isGenerating, isTrue);
    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 2,
          id: 'turn-interrupted',
          type: 'turn.interrupted',
          status: 'interrupted',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(controller.isGenerating, isFalse);
    controller.dispose();
    await events.close();
  });
  test('运行流接受后端 agent_event 并暴露完整审批参数', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final controller = ConversationRuntimeController(_FakeChatService(events));
    await controller.openConversation('conversation-1');

    events.add(
      ChatStreamEvent(
        'agent_event',
        _event(
            sequence: 1,
            id: 'approval-event-1',
            type: 'approval.requested',
            status: 'waiting_approval',
          )
          ..['callId'] = 'call-1'
          ..['payload'] = {
            'approvalId': 'approval-1',
            'tool': 'android_virtual_display_create',
            'risk': 'high',
            'arguments': '{"width":1080,"height":1920}',
            'expiresAt': '2026-11-03T08:20:00Z',
          },
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 80));

    expect(controller.pendingApprovals, hasLength(1));
    expect(controller.pendingApprovals.single, {
      'id': 'approval-1',
      'conversationId': 'conversation-1',
      'turnId': 'turn-1',
      'toolCallId': 'call-1',
      'toolName': 'android_virtual_display_create',
      'arguments': '{"width":1080,"height":1920}',
      'riskLevel': 'high',
      'expiresAt': '2026-11-03T08:20:00Z',
    });
    expect(controller.activeTurnId, 'turn-1');

    controller.dismissPendingApproval('approval-1');
    expect(controller.pendingApprovals, isEmpty);

    controller.dispose();
    await events.close();
  });
  test('Owned保存回执不伪造Turn状态，运行状态只接受服务端事件', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(service);

    await controller.sendText('你好');

    expect(service.submitCount, 1);
    expect(service.submittedMessage, '你好');
    expect(controller.conversationId, 'conversation-1');
    expect(controller.activeTurnId, isEmpty);
    expect(controller.messages, hasLength(2));
    expect(
      controller.messages
          .singleWhere((message) => message.role == MessageRole.user)
          .id,
      isNotEmpty,
    );
    final placeholder = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(placeholder.renderId, 'request:${service.submittedRequestId}');
    expect(placeholder.assistantTurn, isNull);
    expect(placeholder.status, MessageStatus.delivered);

    events.add(
      ChatStreamEvent(
        'agent_ui_event',
        _event(
          sequence: 1,
          id: 'evt-1',
          type: 'turn.queued',
          status: 'queued',
          requestId: service.submittedRequestId,
        ),
      ),
    );
    await Future<void>.delayed(Duration.zero);
    await Future<void>.delayed(Duration.zero);
    await Future<void>.delayed(const Duration(milliseconds: 60));

    expect(controller.activeTurnId, 'turn-1');
    expect(controller.sending, isTrue);
    final assistant = controller.messages.singleWhere(
      (message) => message.role == MessageRole.assistant,
    );
    expect(assistant.renderId, 'request:${service.submittedRequestId}');
    expect(assistant.assistantTurn?.id, 'turn-1');

    controller.dispose();
    await events.close();
  });

  test('发送失败时移除 AI 占位消息', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events, submitError: StateError('failed'));
    final controller = ConversationRuntimeController(service);

    await controller.sendText('失败消息');

    expect(
      controller.messages.where((message) => message.role == MessageRole.user),
      hasLength(1),
    );
    expect(
      controller.messages.where(
        (message) => message.role == MessageRole.assistant,
      ),
      isEmpty,
    );
    expect(controller.sending, isFalse);

    controller.dispose();
    await events.close();
  });

  test('Core解绑后原附件引用不能回退为本地模型请求', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    service.owned.enabled = false;
    final controller = ConversationRuntimeController(service);
    Map<String, dynamic> attachment(String kind, String name, String mime) => {
      'kind': kind,
      'artifactId': 'art-$kind',
      'ownerDeviceId': 'device',
      'storageDeviceId': 'device',
      'name': name,
      'mimeType': mime,
      'sha256': List.filled(64, 'a').join(),
      'sizeBytes': 3,
    };
    await controller.sendImage(
      resourceUri: 'amitia://artifacts/art-image',
      displayUrl: 'amitia://artifacts/art-image',
      fileName: 'picture.png',
      attachment: attachment('image', 'picture.png', 'image/png'),
    );
    await controller.sendVideo(
      resourceUri: 'amitia://artifacts/art-video',
      displayUrl: 'amitia://artifacts/art-video',
      fileName: 'clip.mp4',
      attachment: attachment('video', 'clip.mp4', 'video/mp4'),
    );
    await controller.sendFile(
      resourceUri: 'amitia://artifacts/art-file',
      fileName: 'notes.txt',
      sizeBytes: 3,
      attachment: attachment('file', 'notes.txt', 'text/plain'),
      mimeType: 'text/plain',
    );
    expect(service.submitCount, 0);
    expect(controller.messages, isEmpty);
    expect(controller.lastError.toString(), contains('设备对话服务尚未就绪'));
    controller.dispose();
    await events.close();
  });

  test('openConversation 只接受 v1 Snapshot 作为权威状态', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(service);

    await controller.openConversation('conversation-1');

    expect(controller.conversationId, 'conversation-1');
    expect(controller.conversationTitle, '测试会话');
    expect(controller.messages, isEmpty);
    expect(controller.activeTurnId, isEmpty);

    controller.dispose();
    await events.close();
  });

  test('新草稿恢复持久化的权限模式', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{
      chatPermissionModeStorageKey: chatPermissionFullAccess,
    });
    final preferences = ChatPermissionPreferencesNotifier();
    await preferences.init();
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final controller = ConversationRuntimeController(
      service,
      permissionPreferences: preferences,
    );

    expect(controller.permissionMode, chatPermissionFullAccess);

    await controller.updatePermissionMode(chatPermissionRequestApproval);
    controller.startDraft();

    expect(controller.permissionMode, chatPermissionRequestApproval);
    expect(preferences.state, chatPermissionRequestApproval);

    controller.dispose();
    await events.close();
  });

  test('不同会话运行实例可以并发发送并独立保留后台完成数', () async {
    final events = StreamController<ChatStreamEvent>.broadcast();
    final service = _FakeChatService(events);
    final registry = ConversationRuntimeRegistry(service);
    final first = registry.session('conversation-a');
    final second = registry.session('conversation-b');
    await first.openConversation('conversation-a');
    await second.openConversation('conversation-b');
    registry.setVisibleConversation('conversation-a');

    await Future.wait([first.sendText('第一条'), second.sendText('第二条')]);

    expect(identical(first, second), isFalse);
    expect(service.submitCount, 2);
    final completedConversation = second.conversationId!;
    expect(
      registry.activityFor(completedConversation)?.unreadCompletedCount,
      1,
    );
    expect(registry.collectionRevision, 1);

    registry.dispose();
    await events.close();
  });

  test('群聊手动输入和粘贴的成员名称直接生成提及元数据', () {
    final members = [
      OwnedGroupMember.fromJson({
        'memberId': 'member-a',
        'characterId': 'role-a',
        'roleOwnerId': 'owner',
        'characterName': '角色甲',
        'status': 'active',
      }),
      OwnedGroupMember.fromJson({
        'memberId': 'member-b',
        'characterId': 'role-b',
        'roleOwnerId': 'owner',
        'characterName': '角色乙',
        'status': 'active',
      }),
      OwnedGroupMember.fromJson({
        'memberId': 'member-left',
        'characterId': 'role-left',
        'roleOwnerId': 'owner',
        'characterName': '已离开',
        'status': 'left',
      }),
    ];

    expect(groupMentionsFromText('请 @角色甲 和 @角色乙 一起回答', members), [
      {'memberId': 'member-a', 'characterId': 'role-a', 'roleOwnerId': 'owner'},
      {'memberId': 'member-b', 'characterId': 'role-b', 'roleOwnerId': 'owner'},
    ]);
    expect(groupMentionsFromText('@所有成员 你好', members), [
      {'memberId': 'member-a', 'characterId': 'role-a', 'roleOwnerId': 'owner'},
      {'memberId': 'member-b', 'characterId': 'role-b', 'roleOwnerId': 'owner'},
    ]);
  });
}
