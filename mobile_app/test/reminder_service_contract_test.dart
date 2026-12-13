import 'package:amitia_app/core/backend_transport/backend_service_api.dart';
import 'package:amitia_app/core/services/reminder_service.dart';
import 'package:flutter_test/flutter_test.dart';

class _Api implements BackendServiceApi {
  dynamic response;
  Map<String, dynamic>? sent;
  Map<String, dynamic>? query;
  @override
  Future<T?> get<T>(
    String path, {
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    T Function(dynamic)? fromJson,
  }) async {
    query = queryParameters;
    return response as T?;
  }

  @override
  Future<T?> post<T>(
    String path, {
    dynamic data,
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    T Function(dynamic)? fromJson,
  }) async {
    query = queryParameters;
    sent = data as Map<String, dynamic>?;
    return response as T?;
  }

  @override
  Future<T?> put<T>(
    String path, {
    Object? data,
    Map<String, dynamic>? queryParameters,
    Map<String, String>? headers,
    T Function(dynamic)? fromJson,
  }) async {
    sent = data as Map<String, dynamic>?;
    return response as T?;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

Map<String, dynamic> _record(String id, String kind) => {
  'id': id,
  'generation': 1,
  'ownerId': 'core',
  'saved': true,
  'enabled': 1,
  'kind': kind,
};

void main() {
  test('列表默认返回全部类型且拒绝损坏记录', () async {
    final api = _Api()..response = [null];
    await expectLater(ReminderService(api).list(), throwsStateError);
    api.response = [
      _record('task-a', 'user_reminder'),
      _record('task-b', 'proactive_task'),
    ];
    final all = await ReminderService(api).list();
    expect(all.map((item) => item.kind), ['user_reminder', 'proactive_task']);
    expect(api.query?.containsKey('kind'), isFalse);
    final proactive = await ReminderService(api).list(kind: 'proactive_task');
    expect(api.query?['kind'], 'proactive_task');
    expect(proactive.map((item) => item.id), contains('task-b'));
  });

  test('创建与更新按表单局部执行内容提交，不带角色与频率字段', () async {
    final api = _Api()..response = _record('task', 'proactive_task');
    const payload = {
      'kind': 'proactive_task',
      'title': '晚间问候',
      'repeatRule': 'cron',
      'recurrence': {'type': 'cron', 'cron': '0 21 * * *'},
    };
    final created = await ReminderService(api).create(payload);
    expect(created?.kind, 'proactive_task');
    expect(api.sent, payload);
    expect(api.sent?.containsKey('characterId'), isFalse);
    expect(api.sent?.containsKey('policy'), isFalse);
    await ReminderService(api).update('task', payload);
    expect(api.sent, payload);
  });

  test('创建必须返回持久化确认与执行核心版本', () async {
    final api = _Api()..response = {'id': 'task'};
    await expectLater(ReminderService(api).create({}), throwsStateError);
  });

  test('手动执行发送版本并仅确认受理，拒绝空回执', () async {
    final api = _Api()
      ..response = {
        'accepted': true,
        'triggerId': 'trigger',
        'triggered': false,
      };
    final result = await ReminderService(api).trigger('task', 7);
    expect(api.sent, {'generation': 7});
    expect(result['triggered'], false);
    api.response = <String, dynamic>{};
    await expectLater(
      ReminderService(api).trigger('task', 7),
      throwsStateError,
    );
  });

  test('状态、渠道和历史默认覆盖全部类型且结构有效', () async {
    final api = _Api()..response = {'schedulerRunning': true, 'total': 2};
    expect((await ReminderService(api).status())['total'], 2);
    expect(api.query?.containsKey('kind'), isFalse);
    await ReminderService(api).status(kind: 'proactive_task');
    expect(api.query?['kind'], 'proactive_task');

    api.response = ['wechat', null];
    await expectLater(ReminderService(api).channels(), throwsStateError);
    api.response = {'items': [], 'total': 0};
    expect((await ReminderService(api).triggerHistory())['total'], 0);
    expect(api.query?.containsKey('kind'), isFalse);
    await ReminderService(api).triggerHistory(kind: 'proactive_task');
    expect(api.query?['kind'], 'proactive_task');
    api.response = <String, dynamic>{};
    await expectLater(
      ReminderService(api).triggerHistory(),
      throwsStateError,
    );
  });
}
