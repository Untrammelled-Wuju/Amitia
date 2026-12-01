import 'dart:convert';
import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:amitia_app/core/services/device_owned_chat_service.dart';
import 'package:amitia_app/core/backend_transport/backend_service_api.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:dio/dio.dart';
import 'package:amitia_app/core/services/owned_conversation_reference.dart';
import 'package:amitia_app/core/services/chat_service.dart';
import 'package:amitia_app/core/services/device_owned_attachments.dart';

class _OwnedApi implements BackendServiceApi {
  String core = 'core-b';
  Map<String, dynamic> resource = {
    'kind': 'message',
    'id': 'message',
    'ownerId': 'device-a',
    'roleId': 'role-a',
    'revision': 7,
    'deleted': false,
    'body': {'content': 'old'},
  };
  Map<String, dynamic>? editRequest;
  Map<String, dynamic>? editAck;
  Map<String, dynamic>? projectionResponse;
  Map<String, dynamic>? managementResponse;
  String postPath = '';
  bool wrongAck = false;
  bool summaryMode = false;
  Map<String, dynamic>? dataExecutionScope;
  Map<String, dynamic>? chatExecutionScope;
  Completer<Map<String, dynamic>>? deferred;
  Completer<Map<String, dynamic>>? conversationDeferred;
  void Function()? postCallback;
  final pages = <Map<String, dynamic>>[];
  final queries = <Map<String, dynamic>>[];
  final resourceQueries = <Map<String, dynamic>>[];
  Map<String, dynamic>? streamRequest;
  Stream<List<int>> Function(Map<String, dynamic> request)? streamHandler;
  String queryPath = '';
  List<Map<String, dynamic>> streamEvents = [];

  @override
  Future<T?> get<T>(
    String path, {
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    T Function(dynamic)? fromJson,
  }) async {
    queryPath = path;
    if (path.endsWith('/historical-scope')) {
      final owner = queryParameters?['targetDeviceId']?.toString() ?? 'old';
      return {
            'executionScope': {
              ...scope(),
              'coordinated': true,
              'targetDeviceId': owner,
              'roleOwnerId': owner,
              'resourceOwnerId': owner,
            },
          }
          as T;
    }
    if (path.endsWith('/projections') && projectionResponse != null)
      return projectionResponse as T;
    if (path.endsWith('/coordination/me'))
      return {
            'coreId': core,
            'coordinationAvailable': true,
            'policy': {
              'coordinated': false,
              'modeRevision': 1,
              'providerEpoch': 1,
              'permissionRevision': 1,
              'selectedRole': 'role-a',
            },
          }
          as T;
    if (path.endsWith('/roles'))
      return {
            'roles': [
              {'id': 'role-a', 'name': 'A', 'revision': 1},
            ],
            'executionScope': chatExecutionScope ?? scope(),
          }
          as T;
    if (path.endsWith('/resources')) {
      resourceQueries.add(Map<String, dynamic>.from(queryParameters ?? {}));
      return {
            'resource': summaryMode ? null : resource,
            'executionScope': scope(),
          }
          as T;
    }
    if (conversationDeferred != null &&
        path.contains('/business/conversations/')) {
      return await conversationDeferred!.future as T;
    }
    if (deferred != null) return await deferred!.future as T;
    queries.add(Map<String, dynamic>.from(queryParameters ?? {}));
    if (pages.isNotEmpty) return pages.removeAt(0) as T;
    if (path.endsWith('/data'))
      return {
            'executionScope': dataExecutionScope ?? scope(),
            'snapshot': {
              'ownerId': 'a',
              'resources': [
                {...resource, 'ownerId': 'a'},
              ],
            },
          }
          as T;
    return {
          'executionScope': scope(),
          'snapshot': {
            'ownerId': 'device-a',
            'resources': [resource],
          },
        }
        as T;
  }

  @override
  Future<T?> post<T>(
    String path, {
    Object? data,
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    T Function(dynamic)? fromJson,
  }) async {
    editRequest = Map<String, dynamic>.from(data as Map);
    postPath = path;
    if (path.contains('/chat-management/') || path.contains('/chat-runtime/')) {
      return (managementResponse ?? {'executionScope': scope(), 'items': []})
          as T;
    }
    if (summaryMode && path.endsWith('/summary/generate')) {
      final requestId = editRequest!['requestId'];
      return {
            'saved': true,
            'summaryText': 'generated',
            'sourceResourceId': 'chat/summary',
            'sourceOwnerId': 'a',
            'sourceRevision': 1,
            'executionScope': {...scope(), 'requestId': requestId},
            'acknowledgement': {
              'ownerId': wrongAck ? 'another-owner' : 'a',
              'requestId': '$requestId|summary-result',
              'versions': {'summary/chat/summary': 1},
            },
          }
          as T;
    }
    if (path.endsWith('/projections/rebuild') && projectionResponse != null)
      return projectionResponse as T;
    if (path.endsWith('/resources/edit')) postCallback?.call();
    if (editAck != null) {
      return {
            ...editAck!,
            if (editAck!['requestId'] == null)
              'requestId': editRequest?['requestId'],
          }
          as T;
    }
    return {
          'ownerId': wrongAck ? 'other-device' : 'device-a',
          'requestId': editRequest?['requestId'],
          'versions': {'message/message': 8},
        }
        as T;
  }

  @override
  Future<Stream<List<int>>> postStream(
    String path, {
    Object? data,
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    CancelToken? cancelToken,
  }) async {
    streamRequest = Map<String, dynamic>.from(data as Map);
    if (streamHandler != null) return streamHandler!(streamRequest!);
    return bytes(streamEvents);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

Map<String, dynamic> scope() => {
  'spaceId': 'core-b',
  'initiatorDeviceId': 'a',
  'targetDeviceId': 'a',
  'coreId': 'core-b',
  'providerEpoch': 1,
  'targetProviderEpoch': 1,
  'coordinated': false,
  'modeRevision': 1,
  'permissionRevision': 1,
  'targetPermissionRevision': 1,
  'roleId': 'role-a',
  'roleRevision': 1,
  'authorizationRealm': 'core-b',
  'turnId': 'turn',
  'executionId': 'execution',
  'roleOwnerId': 'a',
  'resourceOwnerId': 'a',
  'requestId': 'request',
};

Map<String, dynamic> preSendScope() {
  final value = scope();
  value.remove('turnId');
  value.remove('executionId');
  value.remove('requestId');
  return value;
}

Stream<List<int>> bytes(List<Map<String, dynamic>> events) {
  final encoded = utf8.encode(
    events
        .map((event) => 'event: message\ndata: ${jsonEncode(event)}\n\n')
        .join(),
  );
  return Stream.fromIterable(encoded.map((byte) => [byte]));
}

void main() {
  test('读取完整引用快照', () {
    final original = '原始消息' * 60;
    final service = DeviceOwnedChatService(_OwnedApi());
    final messages = service.messages({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {
            'kind': 'message',
            'revision': 1,
            'body': {
              'id': 'reply',
              'role': 'user',
              'content': '回复',
              'createdAt': '2026-11-23T00:00:00Z',
              'quote': {'messageId': 'source', 'content': original},
            },
          },
        ],
      },
    });
    expect(messages.single.replyToMessageId, 'source');
    expect(messages.single.replyToExcerpt, original);
  });
  test('读取文件引用的文件名', () {
    final service = DeviceOwnedChatService(_OwnedApi());
    final messages = service.messages({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {'kind': 'message', 'revision': 1, 'body': {'id': 'source', 'role': 'user', 'content': '[文件]', 'fileName': '报告.pdf', 'createdAt': '2026-11-23T00:00:00Z'}},
          {'kind': 'message', 'revision': 1, 'body': {'id': 'reply', 'role': 'user', 'content': '回复', 'createdAt': '2026-11-23T00:00:01Z', 'quote': {'ownerId': 'a', 'messageId': 'source', 'content': '[文件]'}}},
        ],
      },
    });
    expect(messages.last.replyToExcerpt, '[文件] 报告.pdf');
  });
  test('群聊流按投递身份接收多个角色并校验最终保存确认', () async {
    final first = {
      ...scope(),
      'requestId': 'request/reply/a',
      'conversationRoleId': 'role-a',
    };
    final second = {
      ...scope(),
      'roleId': 'role-b',
      'requestId': 'request/reply/b',
      'conversationRoleId': 'role-a',
    };
    final events = await decodeOwnedGroupChatStream(
      bytes([
        {
          'type': 'started',
          'conversationId': 'chat',
          'groupRoundId': 'round',
          'deliveryId': 'delivery-a',
          'executionScope': first,
        },
        {
          'type': 'delta',
          'conversationId': 'chat',
          'groupRoundId': 'round',
          'deliveryId': 'delivery-a',
          'executionScope': first,
          'text': 'A',
        },
        {
          'type': 'group.delivery.completed',
          'conversationId': 'chat',
          'groupRoundId': 'round',
          'deliveryId': 'delivery-a',
          'executionScope': first,
        },
        {
          'type': 'started',
          'conversationId': 'chat',
          'groupRoundId': 'round',
          'deliveryId': 'delivery-b',
          'executionScope': second,
        },
        {
          'type': 'delta',
          'conversationId': 'chat',
          'groupRoundId': 'round',
          'deliveryId': 'delivery-b',
          'executionScope': second,
          'text': 'B',
        },
        {
          'type': 'group.completed',
          'data': {
            'conversationId': 'chat',
            'requestId': 'request',
            'groupRoundId': 'round',
            'saved': true,
            'deliveries': [
              {
                'requestId': 'request/reply/a',
                'conversationId': 'chat',
                'groupRoundId': 'round',
                'executionScope': first,
                'saved': true,
                'deliveryId': 'delivery-a',
              },
              {
                'requestId': 'request/reply/b',
                'conversationId': 'chat',
                'groupRoundId': 'round',
                'executionScope': second,
                'saved': true,
                'deliveryId': 'delivery-b',
              },
            ],
          },
        },
      ]),
      'request',
    ).toList();
    expect(events.map((event) => event['type']), [
      'started',
      'delta',
      'group.delivery.completed',
      'started',
      'delta',
      'group.completed',
    ]);
  });

  test('群聊流拒绝复用其他投递的执行范围', () async {
    final first = {
      ...scope(),
      'requestId': 'request/reply/a',
      'conversationRoleId': 'role-a',
    };
    final foreign = {
      ...first,
      'roleId': 'role-b',
      'requestId': 'request/reply/b',
    };
    await expectLater(
      decodeOwnedGroupChatStream(
        bytes([
          {
            'type': 'started',
            'conversationId': 'chat',
            'groupRoundId': 'round',
            'deliveryId': 'delivery-a',
            'executionScope': first,
          },
          {
            'type': 'delta',
            'conversationId': 'chat',
            'groupRoundId': 'round',
            'deliveryId': 'delivery-a',
            'executionScope': foreign,
            'text': '越权',
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('群聊流拒绝同一投递更换执行范围', () async {
    final first = {
      ...scope(),
      'requestId': 'request/reply/a',
      'conversationRoleId': 'role-a',
    };
    final foreign = {...first, 'roleId': 'role-b'};
    await expectLater(
      decodeOwnedGroupChatStream(
        bytes([
          {
            'type': 'started',
            'conversationId': 'chat',
            'groupRoundId': 'round',
            'deliveryId': 'delivery-a',
            'executionScope': first,
          },
          {
            'type': 'started',
            'conversationId': 'chat',
            'groupRoundId': 'round',
            'deliveryId': 'delivery-a',
            'executionScope': foreign,
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('群聊流拒绝最终回复冒充其他轮次', () async {
    final first = {
      ...scope(),
      'requestId': 'request/reply/a',
      'conversationRoleId': 'role-a',
    };
    await expectLater(
      decodeOwnedGroupChatStream(
        bytes([
          {
            'type': 'started',
            'conversationId': 'chat',
            'groupRoundId': 'round',
            'deliveryId': 'delivery-a',
            'executionScope': first,
          },
          {
            'type': 'group.completed',
            'data': {
              'conversationId': 'chat',
              'requestId': 'request',
              'groupRoundId': 'other-round',
              'saved': true,
              'deliveries': [
                {
                  'requestId': 'request/reply/a',
                  'conversationId': 'chat',
                  'groupRoundId': 'other-round',
                  'executionScope': first,
                  'saved': true,
                  'deliveryId': 'delivery-a',
                },
              ],
            },
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('阶段结束事件校验归属，正文结束不能代替保存确认', () async {
    final phases = [
      {'type': 'started', 'executionScope': scope()},
      {'type': 'reasoning-completed', 'executionScope': scope()},
      {'type': 'output-completed', 'executionScope': scope()},
    ];
    await expectLater(
      decodeOwnedChatStream(bytes(phases), 'request').toList(),
      throwsStateError,
    );
    final events = await decodeOwnedChatStream(
      bytes([
        ...phases,
        {
          'type': 'completed',
          'data': {
            'requestId': 'request',
            'executionScope': scope(),
            'saved': true,
          },
        },
      ]),
      'request',
    ).toList();
    expect(events.map((e) => e['type']), [
      'started',
      'reasoning-completed',
      'output-completed',
      'completed',
    ]);
    await expectLater(
      decodeOwnedChatStream(
        bytes([
          phases.first,
          {
            'type': 'output-completed',
            'executionScope': {...scope(), 'roleId': 'foreign'},
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('完成回执空引用统一为空数组，错误类型仍拒绝', () async {
    for (final citation in [
      <String, dynamic>{},
      {'citationSnapshot': null},
      {'citationSnapshot': <dynamic>[]},
    ]) {
      final events = await decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {'type': 'delta', 'executionScope': scope(), 'text': '状态诊断完成'},
          {
            'type': 'completed',
            'data': {
              'requestId': 'request',
              'executionScope': scope(),
              'saved': true,
              'userRevision': 1,
              ...citation,
            },
          },
        ]),
        'request',
      ).toList();
      expect(events.last['type'], 'completed');
      expect((events.last['data'] as Map)['citationSnapshot'], isEmpty);
    }
    await expectLater(
      decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {
            'type': 'completed',
            'data': {
              'requestId': 'request',
              'executionScope': scope(),
              'saved': true,
              'citationSnapshot': 'invalid',
            },
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('Owner聊天管理和控制使用POST并拒绝迟到或越权回执', () async {
    SharedPreferences.setMockInitialValues({});
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(api);
    await service.management('stats');
    expect(api.postPath, endsWith('/chat-management/stats'));
    expect(api.editRequest!['expectedExecutionScope'], scope());
    await service.runtime(
      'retry',
      body: {'conversationId': 'meshconv1:a:chat', 'turnId': 'turn'},
    );
    expect(api.postPath, endsWith('/chat-runtime/retry'));
    expect(api.editRequest!['conversationId'], 'chat');
    expect(api.editRequest!['conversationOwnerId'], 'a');
    api.managementResponse = {
      'executionScope': {...scope(), 'resourceOwnerId': 'other'},
    };
    await expectLater(service.management('stats'), throwsStateError);
    await expectLater(
      service.management(
        'cleanup/confirm',
        body: {
          'expectedExecutionScope': {...scope(), 'providerEpoch': 2},
        },
      ),
      throwsStateError,
    );
  });

  test('消息管理和运行快照使用目标消息或会话的设备归属', () async {
    SharedPreferences.setMockInitialValues({});
    final api = _OwnedApi();
    api.dataExecutionScope = {
      ...scope(),
      'roleOwnerId': 'core-b',
      'resourceOwnerId': 'core-b',
    };
    final service = DeviceOwnedChatService(api);

    await service.management(
      'feedback/list',
      body: {'messageId': 'message', 'expectedExecutionScope': scope()},
    );
    expect(api.postPath, endsWith('/chat-management/feedback/list'));
    expect(api.editRequest?['expectedExecutionScope'], scope());

    await service.runtime('snapshot', body: {'conversationId': 'chat'});
    expect(api.postPath, endsWith('/chat-runtime/snapshot'));
    expect(api.editRequest?['expectedExecutionScope'], scope());
  });

  test('手机从所有者原附件恢复文件和视频，不生成本地镜像文件', () {
    final service = DeviceOwnedChatService(
      _OwnedApi(),
      providerKey: () => 'https://provider',
    );
    for (final kind in ['file', 'video']) {
      final attachment = {
        'artifactId': 'art-$kind',
        'ownerDeviceId': 'a',
        'storageDeviceId': 'core',
        'kind': kind,
        'name': kind == 'file' ? 'notes.txt' : 'clip.mp4',
        'mimeType': kind == 'file' ? 'text/plain' : 'video/mp4',
        'sha256': 'a' * 64,
        'sizeBytes': 1048577,
      };
      final rows = service.messages({
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [
            {
              'kind': 'message',
              'id': 'message',
              'revision': 3,
              'body': {
                'id': 'message',
                'conversationId': 'chat',
                'role': 'user',
                'content': '附件',
                'attachments': [attachment],
              },
            },
          ],
        },
      });
      expect(rows, hasLength(1));
      expect(rows.single.msgType, kind);
      expect(
        rows.single.resourceUri,
        contains('/api/device-mesh/v1/business/attachments/art-$kind/content?'),
      );
      expect(rows.single.fileSizeBytes, 1048577);
      expect(rows.single.fileName, attachment['name']);
      expect(rows.single.sourceOwnerId, 'a');
      expect(rows.single.sourceRevision, 3);
      expect(rows.single.sourceConversationId, 'chat');
    }
  });
  test('手机发送引用冻结原权限且保留实际Owner会话编号', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.streamEvents = [
      {
        'type': 'started',
        'executionScope': scope(),
        'conversationId': 'continuation/hash',
      },
      {
        'type': 'completed',
        'data': {
          'requestId': 'request',
          'saved': true,
          'executionScope': scope(),
          'conversationId': 'continuation/hash',
        },
      },
    ];
    final quote = {
      'ownerId': 'a',
      'characterId': 'role-a',
      'conversationId': 'same',
      'messageId': 'original',
      'expectedRevision': 0,
      'contentHash': 'a' * 64,
      'expectedExecutionScope': scope(),
    };
    final events = await service
        .send(
          requestId: 'request',
          message: '回应引用',
          conversationId: 'meshconv1:a:same',
          quote: quote,
        )
        .toList();
    expect(api.streamRequest?['quote'], quote);
    expect(api.streamRequest?['expectedExecutionScope'], scope());
    expect(events.first['sourceConversationId'], 'continuation/hash');
    expect(events.last['data']['sourceConversationId'], 'continuation/hash');
  });
  test('旧引用权限不得刷新成新权限继续发送', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await expectLater(
      service
          .send(
            requestId: 'request',
            message: '旧引用',
            quote: {
              'expectedExecutionScope': {...scope(), 'permissionRevision': 3},
            },
          )
          .toList(),
      throwsStateError,
    );
    expect(api.streamRequest, isNull);
  });
  test('手机发送前不要求尚未生成的轮次标识', () async {
    final api = _OwnedApi();
    api.chatExecutionScope = preSendScope();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.streamEvents = [
      {'type': 'started', 'executionScope': scope(), 'conversationId': 'chat'},
      {
        'type': 'completed',
        'data': {
          'requestId': 'request',
          'saved': true,
          'executionScope': scope(),
          'conversationId': 'chat',
        },
      },
    ];
    final events = await service
        .send(requestId: 'request', message: 'hello')
        .toList();
    expect(api.streamRequest?['expectedExecutionScope'], preSendScope());
    expect(events.last['type'], 'completed');
  });
  test('新会话发送从角色目录补全通用执行范围', () async {
    final api = _OwnedApi();
    api.chatExecutionScope = {
      ...preSendScope(),
      'roleId': '',
      'roleRevision': 0,
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.streamEvents = [
      {'type': 'started', 'executionScope': scope(), 'conversationId': 'chat'},
      {
        'type': 'completed',
        'data': {
          'requestId': 'request',
          'saved': true,
          'executionScope': scope(),
          'conversationId': 'chat',
        },
      },
    ];
    await service.send(requestId: 'request', message: 'hello').toList();
    final expected =
        api.streamRequest?['expectedExecutionScope'] as Map<String, dynamic>;
    expect(expected['roleId'], 'role-a');
    expect(expected['roleRevision'], 1);
  });
  test('手机发送使用设备会话归属而不是中心记忆归属', () async {
    final api = _OwnedApi();
    api.dataExecutionScope = {...preSendScope(), 'resourceOwnerId': 'core-b'};
    api.chatExecutionScope = preSendScope();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.streamEvents = [
      {'type': 'started', 'executionScope': scope(), 'conversationId': 'chat'},
      {
        'type': 'completed',
        'data': {
          'requestId': 'request',
          'saved': true,
          'executionScope': scope(),
          'conversationId': 'chat',
        },
      },
    ];
    await service.send(requestId: 'request', message: 'hello').toList();
    expect(api.streamRequest?['expectedExecutionScope'], preSendScope());
  });
  test('聊天运行快照同时携带原始会话来源', () async {
    final api = _OwnedApi();
    api.managementResponse = {
      'executionScope': scope(),
      'messages': <Map<String, dynamic>>[],
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await service.runtime(
      'snapshot',
      body: {
        'conversationId': 'meshconv1:device-a:chat',
        'expectedExecutionScope': scope(),
      },
    );
    expect(api.editRequest?['conversationId'], 'chat');
    expect(api.editRequest?['conversationOwnerId'], 'device-a');
    expect(api.editRequest?['conversationOrigin'], {
      'ownerId': 'device-a',
      'id': 'chat',
    });
  });
  test('手机发送前仍拒绝缺少稳定数据归属的响应', () async {
    final api = _OwnedApi();
    api.chatExecutionScope = preSendScope()..remove('roleOwnerId');
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await expectLater(
      service.send(requestId: 'request', message: 'hello').toList(),
      throwsStateError,
    );
    expect(api.streamRequest, isNull);
  });
  test('手机明确导出时只读取选定所有者会话，不调用旧导出写入接口', () async {
    final api = _OwnedApi();
    final chat = ChatService(api, providerKey: () => 'https://provider');
    api.pages.add({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {
            'kind': 'message',
            'id': 'message',
            'revision': 1,
            'body': {
              'id': 'message',
              'role': 'user',
              'content': 'exported',
              'createdAt': 'now',
            },
          },
        ],
      },
    });
    final value =
        jsonDecode(
              await chat.exportConversation('meshconv1:a:chat', format: 'json'),
            )
            as Map;
    expect(value['conversationId'], 'meshconv1:a:chat');
    expect(value['messages'], [
      {
        'id': 'message',
        'ownerId': 'a',
        'role': 'user',
        'content': 'exported',
        'createdAt': 'now',
      },
    ]);
    expect(api.editRequest, isNull);
    expect(api.queryPath, '/api/device-mesh/v1/business/conversations/chat');
  });
  test('手机归档详情通过所有者接口读取完整历史', () async {
    final api = _OwnedApi();
    final chat = ChatService(api, providerKey: () => 'https://provider');
    api.pages.add({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {
            'kind': 'message',
            'id': 'message',
            'revision': 1,
            'body': {
              'id': 'message',
              'role': 'user',
              'content': 'owned',
              'createdAt': 'now',
            },
          },
        ],
      },
    });
    final rows = await chat.getMessages(
      'meshconv1:a:chat',
      characterId: 'role-a',
    );
    expect(rows.single.content, 'owned');
    expect(rows.single.conversationId, 'meshconv1:a:chat');
    expect(api.queryPath, '/api/device-mesh/v1/business/conversations/chat');
  });
  test('手机摘要编辑使用展示时的所有者版本和真实资源编号', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    final summary = {
      'kind': 'summary',
      'id': 'continuation/actual/summary',
      'ownerId': 'a',
      'roleId': 'role-a',
      'revision': 7,
      'body': {
        'content': {'summary': 'shown'},
      },
    };
    api.pages.add({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [summary],
      },
    });
    final displayed = await service.conversationSummary('meshconv1:a:chat');
    expect(displayed?['summaryText'], 'shown');
    expect(displayed?['editable'], isTrue);
    api.pages.add({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {...summary, 'revision': 9},
        ],
      },
    });
    await service.query('meshconv1:a:chat');
    api.editAck = {
      'ownerId': 'a',
      'versions': {'summary/continuation/actual/summary': 8},
    };
    await service.editConversationSummary(
      'meshconv1:a:chat',
      text: 'edited',
      displayedViewId: displayed?['summaryViewId'] as String?,
    );
    expect(api.editRequest?['id'], 'continuation/actual/summary');
    expect(api.editRequest?['expectedRevision'], 7);
    expect(api.editRequest?['expectedExecutionScope'], scope());
    await expectLater(
      service.editConversationSummary('meshconv1:a:chat', text: 'again'),
      throwsStateError,
    );
  });
  test('手机拒绝摘要刷新后旧编辑页面的提交', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    Map<String, dynamic> page(int version) => {
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {
            'kind': 'summary',
            'id': 'chat/summary',
            'ownerId': 'a',
            'revision': version,
            'body': {
              'content': {'summary': 'version $version'},
            },
          },
        ],
      },
    };
    api.pages.add(page(1));
    final previous = await service.conversationSummary('meshconv1:a:chat');
    api.pages.add(page(2));
    await service.conversationSummary('meshconv1:a:chat');
    await expectLater(
      service.editConversationSummary(
        'meshconv1:a:chat',
        text: 'old dialog',
        displayedViewId: previous?['summaryViewId'] as String?,
      ),
      throwsStateError,
    );
    expect(api.editRequest, isNull);
  });
  test('手机摘要生成调用 Core 并校验所有者保存确认', () async {
    final api = _OwnedApi()..summaryMode = true;
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    final result = await service.generateConversationSummary(
      'meshconv1:a:chat',
    );
    expect(result['summaryText'], 'generated');
    expect(result['summaryViewId'], isNotEmpty);
    expect(api.editRequest?['expectedRevision'], 0);
    expect(api.editRequest?['expectedExecutionScope'], scope());
    expect(api.editRequest?['conversationOrigin'], {
      'ownerId': 'a',
      'id': 'chat',
    });
    api.wrongAck = true;
    await expectLater(
      service.generateConversationSummary('meshconv1:a:chat'),
      throwsStateError,
    );
  });
  test('手机历史摘要通过原设备范围修改', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.add({
      'executionScope': {
        ...scope(),
        'coordinated': true,
        'targetDeviceId': 'a',
        'roleOwnerId': 'core-b',
        'resourceOwnerId': 'core-b',
      },
      'snapshot': {'ownerId': 'core-b', 'resources': []},
      'historicalSnapshot': {
        'ownerId': 'old',
        'resources': [
          {
            'kind': 'summary',
            'id': 'chat/summary',
            'ownerId': 'old',
            'revision': 3,
            'body': {
              'content': {'summary': 'history'},
            },
          },
        ],
      },
    });
    final displayed = await service.conversationSummary('meshconv1:a:chat');
    expect(displayed?['editable'], isTrue);
    api.editAck = {
      'ownerId': 'old',
      'versions': {'summary/chat/summary': 4},
    };
    await service.editConversationSummary(
      'meshconv1:a:chat',
      text: 'edited',
      displayedViewId: displayed?['summaryViewId'] as String,
    );
    expect(
      (api.editRequest?['expectedExecutionScope'] as Map)['resourceOwnerId'],
      'old',
    );
    expect(api.editRequest?['expectedRevision'], 3);
    expect(api.editRequest?['id'], 'chat/summary');
  });
  test('手机完整历史分别读取所有者页面，保留同名来源消息', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.addAll([
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'nextCursors': {'message': 'next'},
          'resources': [
            {
              'kind': 'message',
              'id': 'same',
              'revision': 1,
              'body': {
                'id': 'same',
                'conversationId': 'chat',
                'role': 'user',
                'content': 'current',
                'createdAt': '2026-10-04T00:00:00Z',
              },
            },
          ],
        },
        'historicalSnapshot': {
          'ownerId': 'old-device',
          'resources': [
            {
              'kind': 'message',
              'id': 'same',
              'ownerId': 'old-device',
              'roleId': 'role-a',
              'revision': 0,
              'origin': 'legacy',
              'readOnly': true,
              'conversationId': 'chat',
              'body': {
                'id': 'same',
                'conversationId': 'chat',
                'role': 'user',
                'content': 'old',
                'createdAt': '2026-10-03T00:00:00Z',
              },
            },
          ],
        },
      },
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [
            {
              'kind': 'message',
              'id': 'second',
              'revision': 1,
              'body': {
                'id': 'second',
                'conversationId': 'chat',
                'role': 'assistant',
                'content': 'later',
                'createdAt': '2026-10-04T00:00:01Z',
              },
            },
          ],
        },
      },
    ]);
    final rows = await service.allMessages('meshconv1:a:chat');
    expect(rows.map((row) => row.content), ['old', 'current', 'later']);
    expect(
      rows.every((row) => row.conversationId == 'meshconv1:a:chat'),
      isTrue,
    );
    expect(api.queries.last['cursor'], 'next');
  });
  test('手机同名会话按所有者隔离，只合并明确关联的接续会话', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.add({
      'executionScope': {...scope(), 'resourceOwnerId': 'core-b'},
      'historicalConversations': [
        {'id': 'same', 'ownerId': 'a', 'title': 'old'},
      ],
      'snapshot': {
        'ownerId': 'core-b',
        'resources': [
          {
            'kind': 'conversation',
            'id': 'same',
            'body': {'id': 'same', 'title': 'independent'},
          },
          {
            'kind': 'conversation',
            'id': 'continuation/hash',
            'body': {
              'id': 'continuation/hash',
              'title': 'continued',
              'conversationOrigin': {'ownerId': 'a', 'id': 'same'},
            },
          },
        ],
      },
    });
    final rows = await service.conversations();
    expect(rows.length, 2);
    expect(
      rows.singleWhere((row) => row.id == 'meshconv1:a:same').title,
      'continued',
    );
    expect(
      rows.singleWhere((row) => row.id == 'meshconv1:core-b:same').title,
      'independent',
    );
    final origin = {'ownerId': '设备:a', 'id': '对话/id:1'};
    expect(parseConversationReference(conversationReference(origin)), origin);
  });

  test('手机查询与发送明确来源，确认结果保留相同页面会话标识', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await service.query('meshconv1:a:same');
    expect(api.queryPath, '/api/device-mesh/v1/business/conversations/same');
    expect(api.queries.last['conversationOwnerId'], 'a');
    api.streamEvents = [
      {
        'type': 'started',
        'executionScope': scope(),
        'conversationId': 'continuation/hash',
      },
      {
        'type': 'completed',
        'data': {
          'requestId': 'request',
          'saved': true,
          'executionScope': scope(),
          'conversationId': 'continuation/hash',
          'conversationOrigin': {'ownerId': 'a', 'id': 'same'},
        },
      },
    ];
    final events = await service
        .send(
          requestId: 'request',
          message: 'hello',
          conversationId: 'meshconv1:a:same',
          context: {
            'previousCoreId': 'former-core',
            'conversationId': 'meshconv1:a:same',
            'messages': [],
          },
        )
        .toList();
    expect(api.streamRequest?['conversationId'], 'same');
    expect(api.streamRequest?['conversationOrigin'], {
      'ownerId': 'a',
      'id': 'same',
    });
    expect((api.streamRequest?['context'] as Map)['conversationId'], 'same');
    expect(events.first['conversationId'], 'meshconv1:a:same');
    expect(events.last['data']['conversationId'], 'meshconv1:a:same');
  });
  test('手机展示永久保存冲突的只读提示并隔离其他设备失败状态', () {
    final service = DeviceOwnedChatService(
      _OwnedApi(),
      providerKey: () => 'https://provider',
    );
    final rows = service.messages({
      'executionScope': scope(),
      'snapshot': {'ownerId': 'a', 'resources': []},
      'deliveryFailures': [
        {
          'ownerId': 'a',
          'requestId': 'rejected',
          'conversationId': 'chat',
          'errorCode': 'mesh.owned_resource_version',
          'failedAt': '2026-10-04T00:00:00Z',
        },
        {
          'ownerId': 'other',
          'requestId': 'hidden',
          'errorCode': 'mesh.owned_resource_version',
          'failedAt': '2026-10-04T00:00:00Z',
        },
      ],
    });
    expect(rows, hasLength(1));
    expect(rows.first.role, 'system');
    expect(rows.first.content, contains('有 1 项保存请求'));
    expect(rows.first.sourceRevision, isNull);
  });
  test('手机语音转写事件必须沿用已确认范围，重复与迟到转写拒绝', () async {
    final events = await decodeOwnedChatStream(
      bytes([
        {'type': 'started', 'executionScope': scope()},
        {'type': 'transcribed', 'executionScope': scope(), 'text': '喝茶'},
        {
          'type': 'completed',
          'data': {
            'requestId': 'request',
            'executionScope': scope(),
            'saved': true,
            'transcription': '喝茶',
            'userRevision': 2,
          },
        },
      ]),
      'request',
    ).toList();
    expect(events[1]['text'], '喝茶');
    await expectLater(
      decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {
            'type': 'transcribed',
            'executionScope': {...scope(), 'providerEpoch': 2},
            'text': 'late',
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
    await expectLater(
      decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {'type': 'transcribed', 'executionScope': scope(), 'text': 'first'},
          {'type': 'transcribed', 'executionScope': scope(), 'text': 'second'},
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });
  test('手机转写完成必须匹配保存文字及版本，缓存结果无需重复转写事件', () async {
    final result = {
      'requestId': 'request',
      'executionScope': scope(),
      'saved': true,
      'transcription': '喝茶',
      'userRevision': 2,
    };
    for (final change in [
      {'transcription': 'changed'},
      {'userRevision': 1},
      {'transcription': null},
      {'transcription': ' '},
    ]) {
      await expectLater(
        decodeOwnedChatStream(
          bytes([
            {'type': 'started', 'executionScope': scope()},
            {'type': 'transcribed', 'executionScope': scope(), 'text': '喝茶'},
            {
              'type': 'completed',
              'data': {...result, ...change},
            },
          ]),
          'request',
        ).toList(),
        throwsStateError,
      );
    }
    final cached = await decodeOwnedChatStream(
      bytes([
        {'type': 'completed', 'data': result},
      ]),
      'request',
    ).toList();
    expect(cached.single['data']['transcription'], '喝茶');
  });
  test('手机索引状态校验所有者，重建携带原始权限快照', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    final expected = scope();
    api.projectionResponse = {
      'executionScope': expected,
      'status': {
        'ownerId': expected['resourceOwnerId'],
        'roleId': 'role-a',
        'layers': [],
      },
    };
    await service.projections('role-a');
    await service.projections('role-a', expectedScope: expected);
    expect(api.editRequest?['expectedExecutionScope'], expected);
    api.projectionResponse!['status']['ownerId'] = 'another-device';
    await expectLater(service.projections('role-a'), throwsStateError);
  });
  test('手机消息保留数据所有者、权限快照与原始版本，历史消息不可原地写入', () {
    final service = DeviceOwnedChatService(
      _OwnedApi(),
      providerKey: () => 'https://provider',
    );
    final originalScope = scope();
    final messages = service.messages({
      'executionScope': originalScope,
      'historicalSnapshot': {
        'ownerId': 'old-device',
        'resources': [
          {
            'kind': 'message',
            'id': 'legacy',
            'ownerId': 'old-device',
            'roleId': 'role-a',
            'revision': 0,
            'origin': 'legacy',
            'readOnly': true,
            'body': {
              'id': 'legacy',
              'role': 'user',
              'content': '历史',
              'createdAt': '2026-10-01T00:00:00Z',
            },
          },
        ],
      },
      'snapshot': {
        'ownerId': 'device-a',
        'resources': [
          {
            'kind': 'message',
            'revision': 7,
            'body': {
              'id': 'message',
              'role': 'assistant',
              'content': '当前',
              'createdAt': '2026-10-02T00:00:00Z',
            },
          },
        ],
      },
    });
    expect(messages.first.sourceOwnerId, 'old-device');
    expect(messages.first.sourceRevision, isNull);
    expect(messages.last.sourceOwnerId, 'device-a');
    expect(messages.last.sourceRevision, 7);
    originalScope['permissionRevision'] = 99;
    expect(messages.last.sourceScope?['permissionRevision'], 1);
  });

  test('编辑手机消息必须提交页面读取时的版本，不能用刷新后的版本覆盖', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await service.query('conversation');
    final pageScope = {...scope(), 'permissionRevision': 1};
    api.resource['revision'] = 9;
    await service.query('conversation');
    await service.edit(
      'message',
      'message',
      changes: {'content': 'edit'},
      expectedOwnerId: 'device-a',
      expectedScope: pageScope,
      expectedRevision: 7,
    );
    expect(api.editRequest?['expectedRevision'], 7);
    expect(api.editRequest?['expectedExecutionScope'], pageScope);
    api.editRequest = null;
    await expectLater(
      service.edit(
        'message',
        'message',
        changes: {'content': 'edit'},
        expectedOwnerId: 'old-device',
        expectedScope: pageScope,
        expectedRevision: 7,
      ),
      throwsStateError,
    );
    expect(api.editRequest, isNull);
  });
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('会话缓存清空后按原始归属重新加载并归档', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 7,
      'deleted': false,
      'body': {'id': 'chat', 'title': '对话'},
    };
    api.editAck = {
      'ownerId': 'device-a',
      'versions': {'conversation/chat': 8},
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    final id = conversationReference({'ownerId': 'device-a', 'id': 'chat'});
    await service.edit('conversation', id, changes: {'archived': true});
    expect(api.editRequest?['id'], 'chat');
    expect(api.editRequest?['expectedRevision'], 7);
    expect(api.resourceQueries.last['targetDeviceId'], 'device-a');
    await service.edit('conversation', id, changes: {'archived': true});
    expect(api.editRequest?['changes'], {'archived': true});
  });

  test('已加载的本地会话标记已读时不再重复读取资源', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 7,
      'deleted': false,
      'body': {'id': 'chat', 'title': '对话'},
    };
    api.editAck = {
      'ownerId': 'device-a',
      'versions': {'conversation/chat': 8},
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    final id = conversationReference({'ownerId': 'device-a', 'id': 'chat'});
    await service.query(id);
    expect(api.resourceQueries, isEmpty);
    await service.edit(
      'conversation',
      id,
      changes: {'lastReadTurnSequence': 4},
    );
    expect(api.resourceQueries, isEmpty);
    expect(api.editRequest?['expectedRevision'], 7);
    expect(api.editRequest?['expectedExecutionScope'], scope());
  });

  test('删除会话不受并发历史查询覆盖上下文影响', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 7,
      'deleted': false,
      'body': {'id': 'chat', 'title': '对话'},
    };
    api.editAck = {
      'ownerId': 'device-a',
      'versions': {'conversation/chat': 8},
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.conversationDeferred = Completer<Map<String, dynamic>>();
    final activeQuery = service.query('meshconv1:device-a:chat');
    final deletion = service.edit(
      'conversation',
      'meshconv1:device-a:chat',
      deleted: true,
    );
    api.conversationDeferred!.complete({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'device-a',
        'resources': [api.resource],
      },
    });
    await deletion;
    await activeQuery;
    expect(api.editRequest?['deleted'], isTrue);
    expect(api.editRequest?['id'], 'chat');
    expect(api.resourceQueries.last['targetDeviceId'], 'device-a');
  });

  test('删除获得后端确认后不因轮询状态变化误报失败', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 7,
      'deleted': false,
      'body': {'id': 'chat', 'title': '对话'},
    };
    api.editAck = {
      'ownerId': 'device-a',
      'versions': {'conversation/chat': 8},
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.postCallback = () => service.stopLocal('provider changed');
    await service.edit(
      'conversation',
      'meshconv1:device-a:chat',
      deleted: true,
    );
    expect(api.editRequest?['deleted'], isTrue);
    expect(service.revision, greaterThan(0));
  });

  test('已删除会话的重复删除按成功处理', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 8,
      'deleted': true,
      'body': null,
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    await service.edit(
      'conversation',
      'meshconv1:device-a:chat',
      deleted: true,
    );
    expect(api.editRequest, isNull);
  });

  test('归档与恢复会话携带对应角色', () async {
    final api = _OwnedApi();
    api.resource = {
      'kind': 'conversation',
      'id': 'chat',
      'ownerId': 'device-a',
      'roleId': 'role-a',
      'revision': 7,
      'deleted': false,
      'body': {'id': 'chat', 'title': '对话'},
    };
    api.editAck = {
      'ownerId': 'device-a',
      'versions': {'conversation/chat': 8},
    };
    final owned = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    final service = ChatService(api, owned: owned);
    await service.archiveConversation(
      'meshconv1:device-a:chat',
      characterId: 'role-a',
    );
    expect(api.editRequest?['characterId'], 'role-a');
    expect(api.editRequest?['changes'], {'archived': true});

    await service.restoreArchivedConversation(
      'meshconv1:device-a:chat',
      characterId: 'role-a',
    );
    expect(api.editRequest?['characterId'], 'role-a');
    expect(api.editRequest?['changes'], {'archived': false});
  });

  test('Core 与历史设备分别分页，已结束的数据源不会重新开启', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.addAll([
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [],
          'nextCursors': {'message': 'core-1', 'legacyMessage': 'local-1'},
        },
        'historicalSnapshot': {
          'ownerId': 'old-device',
          'resources': [],
          'nextCursors': {'message': 'old-1', 'legacyMessage': 'old-local-1'},
        },
      },
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [],
          'nextCursors': {'legacyMessage': 'local-2'},
        },
        'historicalSnapshot': {'ownerId': 'old-device', 'resources': []},
      },
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [],
          'nextCursors': {'message': 'unrequested-duplicate'},
        },
      },
    ]);
    await service.query('conversation');
    expect(service.hasMore('conversation'), true);
    await service.query('conversation', older: true);
    expect(api.queries.last, containsPair('cursor', 'core-1'));
    expect(api.queries.last, containsPair('historicalCursor', 'old-1'));
    expect(
      api.queries.last,
      containsPair('historicalLegacyCursor', 'old-local-1'),
    );
    await service.query('conversation', older: true);
    expect(api.queries.last, {
      'characterId': 'role-a',
      'resourceKind': 'message',
      'legacyCursor': 'local-2',
    });
    expect(service.hasMore('conversation'), false);
  });

  test('分页期间角色版本变化，拒绝混入历史', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.addAll([
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [],
          'nextCursors': {'message': 'cursor'},
        },
      },
      {
        'executionScope': {...scope(), 'roleRevision': 2},
        'snapshot': {'ownerId': 'a', 'resources': []},
      },
    ]);
    await service.query('conversation');
    await expectLater(
      service.query('conversation', older: true),
      throwsStateError,
    );
  });

  test('搜索关键词传递到每一页且保留正文匹配的普通标题', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.addAll([
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [
            {
              'kind': 'conversation',
              'body': {'id': 'first', 'title': '普通标题'},
            },
          ],
          'nextCursors': {'conversation': 'search-page'},
        },
      },
      {
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [
            {
              'kind': 'conversation',
              'body': {'id': 'second', 'title': '普通标题'},
            },
          ],
        },
      },
    ]);
    final rows = await service.conversations(keyword: ' NEEDLE ');
    expect(rows.length, 2);
    expect(api.queries.first, {'characterId': 'role-a', 'keyword': 'needle'});
    expect(api.queries.last, {
      'characterId': 'role-a',
      'keyword': 'needle',
      'resourceKind': 'conversation',
      'cursor': 'search-page',
    });
    await service.conversations(keyword: 'different');
    expect(api.queries.last, {'characterId': 'role-a', 'keyword': 'different'});
  });

  test('会话头像角色保留显式关联并补齐资源和历史归属', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.add({
      'executionScope': scope(),
      'historicalConversations': [
        {'id': 'legacy', 'characterId': ''},
        {'id': 'legacy-role', 'roleId': 'historical-role'},
      ],
      'snapshot': {
        'ownerId': 'a',
        'resources': [
          {
            'kind': 'conversation',
            'roleId': 'resource-role',
            'body': {'id': 'resource', 'characterId': ''},
          },
          {
            'kind': 'conversation',
            'roleId': '',
            'body': {'id': 'scoped', 'characterId': ''},
          },
          {
            'kind': 'conversation',
            'roleId': 'resource-role',
            'body': {'id': 'explicit', 'characterId': 'explicit-role'},
          },
        ],
      },
    });
    final rows = await service.conversations();
    final roles = {
      for (final row in rows) row.sourceResourceId: row.characterId,
    };
    expect(roles, {
      'legacy': 'role-a',
      'legacy-role': 'historical-role',
      'resource': 'resource-role',
      'scoped': 'role-a',
      'explicit': 'explicit-role',
    });
  });

  test('会话列表分别读完 Core 和原设备历史分页', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.pages.addAll([
      {
        'executionScope': scope(),
        'snapshot': {'ownerId': 'a', 'resources': []},
        'historicalConversations': [
          {'id': 'old-first', 'title': 'first'},
        ],
        'nextHistoricalListCursor': 'device-page-two',
      },
      {
        'executionScope': scope(),
        'snapshot': {'ownerId': 'a', 'resources': []},
        'historicalConversations': [
          {'id': 'old-second', 'title': 'second'},
        ],
      },
    ]);
    final rows = await service.conversations();
    expect(rows.map((row) => row.id).toSet(), {
      'meshconv1:a:old-first',
      'meshconv1:a:old-second',
    });
    expect(api.queries.last, {
      'characterId': 'role-a',
      'resourceKind': 'conversation',
      'historicalListCursor': 'device-page-two',
    });
  });

  test('会话列表重复游标时停止并提示错误', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    for (var i = 0; i < 2; i++) {
      api.pages.add({
        'executionScope': scope(),
        'snapshot': {
          'ownerId': 'a',
          'resources': [],
          'nextCursors': {'conversation': 'repeated'},
        },
      });
    }
    await expectLater(service.conversations(), throwsStateError);
    expect(api.queries.length, 2);
  });

  test('等待新 Core 批准时中断并持久保留切换提示', () async {
    final api = _OwnedApi();
    Map<String, dynamic>? transition;
    final service = DeviceOwnedChatService(
      api,
      providerTransition: () async => transition,
    );
    await service.refresh();
    final previousRevision = service.revision;
    transition = {
      'providerChangePending': true,
      'coreId': 'core-b',
      'successorCoreId': 'core-c',
    };
    await expectLater(service.refresh(), throwsStateError);
    expect(service.revision, greaterThan(previousRevision));
    expect(service.notice, contains('core-b'));
    expect(service.notice, contains('core-c'));
    expect(service.notice, contains('批准'));
  });

  test('编辑使用实际归属及版本，错误保存确认不允许成功', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://core-b',
    );
    await service.refresh();
    await service.query('conversation');
    await service.edit('message', 'message', changes: {'content': 'new'});
    expect(api.editRequest!['expectedRevision'], 7);
    expect(api.editRequest!['characterId'], 'role-a');
    expect(api.editRequest!['changes'], {'content': 'new'});
    api.wrongAck = true;
    expect(
      () => service.edit('message', 'message', deleted: true),
      throwsStateError,
    );
  });

  test('提供者切换提示在当前实例显示，重新创建后不恢复陈旧中断提示', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.core = 'core-c';
    await service.refresh();
    expect(service.notice, contains('core-b'));
    expect(service.notice, contains('core-c'));
    await Future<void>.delayed(Duration.zero);
    final restored = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await restored.refresh();
    expect(restored.coreId, 'core-c');
    expect(restored.notice, isEmpty);
  });

  test('首次绑定远程中心后重启不恢复本地到云端的陈旧中断提示', () async {
    SharedPreferences.setMockInitialValues({
      'amitia.mesh.provider-state': jsonEncode({
        'coreId': 'core-c',
        'notice': '云端服务提供者已从「local」切换为「core-c」，当前回复已中断。',
        'changeId': 'initial-bind',
      }),
    });
    final api = _OwnedApi()..core = 'core-c';
    final transition = {
      'coreId': 'core-c',
      'previousCoreId': 'core-c',
      'providerChangeId': 'initial-bind',
    };
    final restored = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
      providerTransition: () async => transition,
    );
    await restored.refresh();
    expect(restored.coreId, 'core-c');
    expect(restored.notice, isEmpty);
    await Future<void>.delayed(Duration.zero);
    final preferences = await SharedPreferences.getInstance();
    final persisted =
        jsonDecode(preferences.getString('amitia.mesh.provider-state')!)
            as Map<String, dynamic>;
    expect(persisted['notice'], isEmpty);
  });

  test('没有前端历史时显示一次切换提示且重启后不重复中断', () async {
    final api = _OwnedApi()..core = 'core-c';
    final transition = {
      'coreId': 'core-c',
      'previousCoreId': 'core-b',
      'providerChangeId': 'cold-start-switch',
    };
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
      providerTransition: () async => transition,
    );
    await service.refresh();
    expect(service.notice, contains('已从「core-b」切换为「core-c」'));
    final revision = service.revision;
    await service.refresh();
    expect(service.revision, revision);
    await Future<void>.delayed(Duration.zero);
    final restored = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
      providerTransition: () async => transition,
    );
    await restored.refresh();
    expect(restored.notice, isEmpty);
    expect(restored.revision, 0);
  });

  test('数据查询等待期间切换服务，迟到历史被丢弃', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.deferred = Completer<Map<String, dynamic>>();
    final query = service.query('conversation');
    final assertion = expectLater(query, throwsStateError);
    service.stopLocal('provider changed');
    api.deferred!.complete({
      'snapshot': {'ownerId': 'device-a', 'resources': []},
    });
    await assertion;
  });

  test('同一会话并发查询复用同一读取结果', () async {
    final api = _OwnedApi();
    final service = DeviceOwnedChatService(
      api,
      providerKey: () => 'https://provider',
    );
    await service.refresh();
    api.conversationDeferred = Completer<Map<String, dynamic>>();
    final first = service.query('chat');
    final second = service.query('chat');
    await Future<void>.delayed(Duration.zero);
    api.conversationDeferred!.complete({
      'executionScope': scope(),
      'snapshot': {
        'ownerId': 'device-a',
        'resources': [api.resource],
      },
    });
    final results = await Future.wait([first, second]);
    expect(results[0], same(results[1]));
  });

  test('按 UTF-8 字节分块接收，保存确认后才完成', () async {
    final events = await decodeOwnedChatStream(
      bytes([
        {
          'type': 'started',
          'executionScope': scope(),
          'conversationId': 'conversation',
        },
        {'type': 'delta', 'executionScope': scope(), 'text': '你好'},
        {
          'type': 'completed',
          'data': {
            'saved': true,
            'requestId': 'request',
            'executionScope': scope(),
            'reply': '你好',
          },
        },
      ]),
      'request',
    ).toList();
    expect(events[1]['text'], '你好');
    expect(events.last['type'], 'completed');
  });

  test('工具生命周期事件不会中断回复流', () async {
    final events = await decodeOwnedChatStream(
      bytes([
        {'type': 'started', 'executionScope': scope()},
        {
          'type': 'tool-started',
          'executionScope': scope(),
          'progress': {
            'toolCallId': 'call-1',
            'toolName': 'android.display.status',
          },
        },
        {
          'type': 'tool-progress',
          'executionScope': scope(),
          'progress': {
            'toolCallId': 'call-1',
            'toolName': 'android.display.status',
          },
        },
        {
          'type': 'tool-completed',
          'executionScope': scope(),
          'progress': {
            'toolCallId': 'call-1',
            'toolName': 'android.display.status',
            'result': '{"supported":true}',
          },
        },
        {'type': 'delta', 'executionScope': scope(), 'text': '已完成'},
        {
          'type': 'completed',
          'data': {
            'saved': true,
            'requestId': 'request',
            'executionScope': scope(),
            'reply': '已完成',
          },
        },
      ]),
      'request',
    ).toList();

    expect(events.map((event) => event['type']), [
      'started',
      'tool-started',
      'tool-progress',
      'tool-completed',
      'delta',
      'completed',
    ]);
  });

  test('拦截来自新提供者的混入增量', () async {
    expect(
      () => decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {
            'type': 'delta',
            'executionScope': {...scope(), 'coreId': 'core-c'},
            'text': '迟到',
          },
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('任务事件不结束聊天且必须匹配当前归属和真实会话', () async {
    final task = {
      'type': 'task',
      'executionScope': scope(),
      'conversationId': 'conversation',
      'task': {'coordinationId': 'task-a', 'status': 'running'},
    };
    final events = await decodeOwnedChatStream(
      bytes([
        {
          'type': 'started',
          'executionScope': scope(),
          'conversationId': 'conversation',
        },
        task,
        {'type': 'delta', 'executionScope': scope(), 'text': '回复'},
        {
          'type': 'completed',
          'data': {
            'saved': true,
            'requestId': 'request',
            'executionScope': scope(),
            'reply': '回复',
          },
        },
      ]),
      'request',
    ).toList();
    expect(events.map((event) => event['type']), [
      'started',
      'task',
      'delta',
      'completed',
    ]);
    for (final change in [
      {'conversationId': 'other'},
      {
        'executionScope': {...scope(), 'coreId': 'other'},
      },
      {
        'executionScope': {...scope(), 'resourceOwnerId': 'other'},
      },
      {
        'executionScope': {...scope(), 'roleId': 'other'},
      },
      {
        'task': {'coordinationId': 'task-a', 'status': 'invented'},
      },
      {
        'task': {'status': 'running'},
      },
    ]) {
      await expectLater(
        decodeOwnedChatStream(
          bytes([
            {
              'type': 'started',
              'executionScope': scope(),
              'conversationId': 'conversation',
            },
            {...task, ...change},
          ]),
          'request',
        ).toList(),
        throwsStateError,
      );
    }
  });

  test('连接截断不能当作回复成功', () async {
    expect(
      () => decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {'type': 'delta', 'executionScope': scope(), 'text': '部分'},
        ]),
        'request',
      ).toList(),
      throwsStateError,
    );
  });

  test('失败终态抛出包含全部服务端原始字段的错误', () async {
    try {
      await decodeOwnedChatStream(
        bytes([
          {'type': 'started', 'executionScope': scope()},
          {
            'type': 'failed',
            'message': 'tool execution cancelled',
            'errorCode': 'task_execution_failed',
            'internalMessage':
                'tool execution cancelled: device_authority_expired',
            'error': 'tool execution cancelled: device_authority_expired',
            'detail': 'tool execution cancelled: device_authority_expired',
            'cause': 'device_authority_expired',
            'rawError': 'tool execution cancelled: device_authority_expired',
            'data': {'saved': false},
          },
        ]),
        'request',
      ).toList();
      fail('失败终态必须抛出错误');
    } catch (error) {
      expect(error, isA<StateError>());
      expect(error.toString(), contains('tool execution cancelled'));
      expect(error.toString(), contains('device_authority_expired'));
    }
  });

  test('未确认保存和结束后额外事件均被拒绝', () async {
    for (final saved in [false, true]) {
      expect(
        () => decodeOwnedChatStream(
          bytes([
            {'type': 'started', 'executionScope': scope()},
            {
              'type': 'completed',
              'data': {
                'saved': saved,
                'requestId': 'request',
                'executionScope': scope(),
              },
            },
            if (saved)
              {'type': 'delta', 'executionScope': scope(), 'text': '额外'},
          ]),
          'request',
        ).toList(),
        throwsStateError,
      );
    }
  });

  test('创建群聊时将项目归属写入请求', () async {
    final api = _OwnedApi();
    api.editAck = {
      'saved': true,
      'group': {
        'conversationId': 'conversation-project-group',
        'conversationRoleId': 'role-a',
        'roleOwnerId': 'a',
        'title': '新群聊',
        'membershipRevision': 1,
        'settingsRevision': 1,
        'groupSettings': {'allowCharacterMentions': false, 'maxAutoReplies': 6},
        'members': <Map<String, dynamic>>[],
      },
      'acknowledgement': {'ownerId': 'a'},
    };
    final service = DeviceOwnedChatService(api);

    final group = await service.createGroupConversation(
      characterId: 'role-a',
      projectId: 'project-a',
      members: [
        {'characterId': 'role-b', 'shareHistory': false},
      ],
    );

    expect(api.postPath, '/api/device-mesh/v1/business/conversations/group');
    expect(api.editRequest?['projectId'], 'project-a');
    expect(group.conversationId, contains('conversation-project-group'));
  });

  test('不同会话的 Owned 消息流可以同时执行', () async {
    final api = _OwnedApi();
    api.streamHandler = (request) {
      final requestId = request['requestId'].toString();
      final conversationId = (request['conversationId'] ?? 'chat').toString();
      final streamScope = {...scope(), 'requestId': requestId};
      return bytes([
        {
          'type': 'started',
          'conversationId': conversationId,
          'executionScope': streamScope,
        },
        {
          'type': 'completed',
          'data': {
            'saved': true,
            'requestId': requestId,
            'conversationId': conversationId,
            'executionScope': streamScope,
            'reply': request['message'],
          },
        },
      ]);
    };
    final service = DeviceOwnedChatService(api);
    await service.refresh();

    final results = await Future.wait([
      service
          .send(
            requestId: 'request-a',
            message: 'A',
            conversationId: 'conversation-a',
            characterId: 'role-a',
          )
          .toList(),
      service
          .send(
            requestId: 'request-b',
            message: 'B',
            conversationId: 'conversation-b',
            characterId: 'role-a',
          )
          .toList(),
    ]);

    expect(results, hasLength(2));
    expect(
      results.every((events) => events.last['type'] == 'completed'),
      isTrue,
    );
  });


  group('role selection defaults', () {
    DeviceOwnedChatService build() => DeviceOwnedChatService(_OwnedApi());

    test('multiple roles resolve to the default role', () {
      final service = build()
        ..roles = [
          {'id': 'role-a', 'name': 'A'},
          {'id': 'role-b', 'name': 'B', 'isDefault': true},
          {'id': 'role-c', 'name': 'C'},
        ];
      expect(service.selectRole(null), 'role-b');
      expect(service.roles, hasLength(3));
    });

    test('multiple roles without a default fall back to the first role', () {
      final service = build()
        ..roles = [
          {'id': 'role-a', 'name': 'A'},
          {'id': 'role-b', 'name': 'B'},
        ];
      expect(service.selectRole(null), 'role-a');
    });

    test('policy selection wins over the default role', () {
      final service = build()
        ..policy = {'selectedRole': 'role-c'}
        ..roles = [
          {'id': 'role-a', 'name': 'A'},
          {'id': 'role-b', 'name': 'B', 'isDefault': true},
          {'id': 'role-c', 'name': 'C'},
        ];
      expect(service.selectRole(null), 'role-c');
    });

    test('stale policy selection falls back to the default role', () {
      final service = build()
        ..policy = {'selectedRole': 'role-removed'}
        ..roles = [
          {'id': 'role-a', 'name': 'A'},
          {'id': 'role-b', 'name': 'B', 'isDefault': true},
        ];
      expect(service.selectRole(null), 'role-b');
    });

    test('explicit role still wins and invalid explicit role is rejected', () {
      final service = build()
        ..roles = [
          {'id': 'role-a', 'name': 'A'},
          {'id': 'role-b', 'name': 'B', 'isDefault': true},
        ];
      expect(service.selectRole('role-a'), 'role-a');
      expect(() => service.selectRole('role-missing'), throwsA(isA<StateError>()));
    });

    test('single role without a default is used directly', () {
      final service = build()..roles = [
        {'id': 'role-only', 'name': 'Only'},
      ];
      expect(service.selectRole(null), 'role-only');
    });

    test('empty role catalog is rejected', () {
      final service = build()..roles = [];
      expect(() => service.selectRole(null), throwsA(isA<StateError>()));
    });
  });


}
