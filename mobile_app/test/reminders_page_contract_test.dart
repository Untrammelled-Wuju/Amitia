import 'package:amitia_app/core/backend_transport/backend_service_api.dart';
import 'package:amitia_app/core/backend_transport/role_management_target.dart';
import 'package:amitia_app/core/models/attention.dart';
import 'package:amitia_app/core/models/reminder.dart';
import 'package:amitia_app/core/runtime/backend/mobile_backend_providers.dart';
import 'package:amitia_app/core/runtime/backend/mobile_deployment_config_repository.dart';
import 'package:amitia_app/core/runtime/backend/mobile_deployment_mode.dart';
import 'package:amitia_app/core/services/attention_service.dart';
import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/services/reminder_service.dart';
import 'package:amitia_app/features/reminders/presentation/pages/reminders_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class _NoopApi implements BackendServiceApi {
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeRepo implements MobileDeploymentConfigRepository {
  _FakeRepo(this.config);

  final MobileDeploymentConfig config;

  @override
  Future<MobileDeploymentConfig> load() async => config;

  @override
  Future<void> save(MobileDeploymentConfig config) async {}
}

class _CloudConfigNotifier extends MobileDeploymentConfigNotifier {
  _CloudConfigNotifier() : super(_FakeRepo(MobileDeploymentConfig.local)) {
    state = const MobileDeploymentConfig(mode: MobileDeploymentMode.cloud);
  }
}

class _FakeReminderService extends ReminderService {
  _FakeReminderService(this.tasks, {this.error}) : super(_NoopApi());

  List<ReminderDto> tasks;
  Object? error;
  int listCalls = 0;
  int statusCalls = 0;
  Map<String, dynamic>? created;
  Map<String, dynamic>? updated;

  @override
  Future<List<ReminderDto>> list({String? kind}) async {
    listCalls += 1;
    if (error != null) throw error!;
    return tasks;
  }

  @override
  Future<Map<String, dynamic>> status({String? kind}) async {
    statusCalls += 1;
    return {'schedulerRunning': true, 'total': tasks.length, 'dueNow': 0};
  }

  @override
  Future<List<String>> channels() async => const ['web'];

  @override
  Future<ReminderDto?> create(Map<String, dynamic> data) async {
    created = data;
    return ReminderDto.fromJson(<String, dynamic>{
      'id': 'new-task',
      'ownerId': 'core',
      'enabled': 1,
      'generation': 1,
      'saved': true,
      'kind': data['kind'],
      'title': data['title'],
    });
  }

  @override
  Future<ReminderDto?> update(String id, Map<String, dynamic> data) async {
    updated = data;
    return ReminderDto.fromJson(<String, dynamic>{
      'id': id,
      'ownerId': 'core',
      'enabled': 1,
      'generation': 2,
      'saved': true,
      'kind': data['kind'],
      'title': data['title'],
    });
  }
}

class _FakeAttentionService extends AttentionService {
  _FakeAttentionService() : super(_NoopApi());

  @override
  Future<List<AttentionItem>> items() async => const <AttentionItem>[];

  @override
  Future<AttentionBudgetStats> budget() async => throw StateError('预算不可用');

  @override
  Future<List<AgentSourcePolicy>> policies() async =>
      const <AgentSourcePolicy>[];
}

ReminderDto _task(String id, String kind, String title) => ReminderDto(
  id: id,
  ownerId: 'core',
  generation: 1,
  enabled: 1,
  kind: kind,
  title: title,
  content: '$title 内容',
  localRemindAt: '2030-12-31 09:00:00',
  timezone: 'Asia/Shanghai',
  repeatRule: 'none',
);

Future<void> _pumpPage(
  WidgetTester tester, {
  required _FakeReminderService reminders,
  RoleManagementTarget? target = RoleManagementTarget.center,
  MobileDeploymentMode mode = MobileDeploymentMode.local,
  Map<String, dynamic>? coordination,
}) async {
  final router = GoRouter(
    routes: <GoRoute>[
      GoRoute(
        path: '/',
        builder: (context, state) => const RemindersPage(),
      ),
    ],
  );
  await tester.pumpWidget(
    ProviderScope(
      overrides: <Override>[
        reminderServiceProvider.overrideWithValue(reminders),
        attentionServiceProvider.overrideWithValue(_FakeAttentionService()),
        taskManagementTargetProvider.overrideWith((ref) => target),
        mobileDeploymentConfigProvider.overrideWith(
          (ref) => mode == MobileDeploymentMode.cloud
              ? _CloudConfigNotifier()
              : MobileDeploymentConfigNotifier(
                  _FakeRepo(MobileDeploymentConfig.local),
                ),
        ),
        deviceCoordinationProvider.overrideWith(
          (ref) async => coordination ?? <String, dynamic>{},
        ),
        deviceMeshDevicesProvider.overrideWith(
          (ref) async => const <Map<String, dynamic>>[],
        ),
        localDeviceMeshIdentityProvider.overrideWith(
          (ref) async => <String, dynamic>{'deviceId': 'device-a'},
        ),
      ],
      child: MaterialApp.router(routerConfig: router),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('默认同屏展示两类任务且不再出现类型分段控件', (tester) async {
    final service = _FakeReminderService(<ReminderDto>[
      _task('task-a', 'user_reminder', '喝水'),
      _task('task-b', 'proactive_task', '晚间问候'),
    ]);
    await _pumpPage(tester, reminders: service);

    expect(service.listCalls, greaterThanOrEqualTo(1));
    expect(find.textContaining('喝水'), findsWidgets);
    expect(find.textContaining('晚间问候'), findsWidgets);
    expect(find.text('定时提醒'), findsOneWidget);
    expect(find.text('主动消息'), findsOneWidget);
    expect(find.text('定时任务'), findsNothing);
    expect(find.text('所属角色'), findsNothing);
    expect(find.text('来源会话'), findsNothing);
  });

  testWidgets('新建表单提交局部执行内容，不携带角色与频率字段', (tester) async {
    final service = _FakeReminderService(<ReminderDto>[]);
    await _pumpPage(tester, reminders: service);

    await tester.tap(find.byType(IconButton).last);
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).first, '站立提醒');
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('创建'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('创建'));
    await tester.pumpAndSettle();

    expect(service.created, isNotNull);
    expect(service.created?['kind'], 'user_reminder');
    expect(service.created?['title'], '站立提醒');
    expect(service.created?.containsKey('characterId'), isFalse);
    expect(service.created?.containsKey('policy'), isFalse);
    expect(service.created?.containsKey('conversationId'), isFalse);
    expect(service.created?.containsKey('activeLevel'), isFalse);
    expect(service.created?.containsKey('quietStart'), isFalse);
  });

  testWidgets('切换任务来源后列表重建且不按角色过滤', (tester) async {
    final service = _FakeReminderService(<ReminderDto>[
      _task('task-a', 'user_reminder', '喝水'),
      _task('task-b', 'proactive_task', '晚间问候'),
    ]);
    await _pumpPage(
      tester,
      reminders: service,
      mode: MobileDeploymentMode.cloud,
      coordination: <String, dynamic>{
        'coordinationAvailable': true,
        'policy': <String, dynamic>{'administrator': true},
      },
    );

    expect(find.text('任务来源'), findsOneWidget);
    final before = service.listCalls;
    await tester.tap(find.text('本机'));
    await tester.pumpAndSettle();

    expect(service.listCalls, greaterThan(before));
    expect(find.textContaining('喝水'), findsWidgets);
    expect(find.textContaining('晚间问候'), findsWidgets);
  });

  testWidgets('加载异常原样回显且不渲染空列表为成功', (tester) async {
    final service = _FakeReminderService(
      <ReminderDto>[],
      error: StateError('列表读取失败：owner 不可达'),
    );
    await _pumpPage(tester, reminders: service);

    expect(find.textContaining('列表读取失败：owner 不可达'), findsOneWidget);
    expect(find.text('暂无主动任务'), findsNothing);
  });
}
