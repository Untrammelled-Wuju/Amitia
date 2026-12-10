import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/settings/rsi_status_models.dart';
import 'package:amitia_app/core/settings/rsi_status_service.dart';
import 'package:amitia_app/features/chat/presentation/widgets/rsi_task_tray.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

class FakeRsiTaskService implements RsiStatusService {
  FakeRsiTaskService({
    required this.status,
    required this.campaigns,
  });

  RsiStatusSnapshot status;
  List<RsiCampaignRecord> campaigns;

  int statusCalls = 0;
  int campaignsCalls = 0;
  final List<Map<String, dynamic>> controls = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> decisions = <Map<String, dynamic>>[];
  Object? controlError;

  @override
  Future<RsiStatusSnapshot> fetchStatus() async {
    statusCalls += 1;
    return status;
  }

  @override
  Future<RsiCampaignPage> fetchCampaigns({int limit = 100, int offset = 0}) async {
    campaignsCalls += 1;
    return RsiCampaignPage(
      campaigns: campaigns,
      total: campaigns.length,
      limit: limit,
      offset: offset,
    );
  }

  @override
  Future<RsiCampaignRecord> controlCampaign({
    required String campaignId,
    required String action,
  }) async {
    controls.add(<String, dynamic>{
      'campaignId': campaignId,
      'action': action,
    });
    if (controlError != null) throw controlError!;
    final index = campaigns.indexWhere((item) => item.id == campaignId);
    if (index < 0) throw StateError('campaign not found: $campaignId');
    final current = campaigns[index];
    final nextStatus = switch (action) {
      'pause' => 'paused',
      'resume' => 'queued',
      'cancel' => 'cancelled',
      'retry' => 'queued',
      _ => current.status,
    };
    final updated = RsiCampaignRecord.fromJson(<String, dynamic>{
      ...current.raw(),
      'status': nextStatus,
    });
    campaigns[index] = updated;
    return updated;
  }

  @override
  Future<Map<String, dynamic>> decideApproval({
    required String id,
    required bool approved,
  }) async {
    decisions.add(<String, dynamic>{'id': id, 'approved': approved});
    status = RsiStatusSnapshot.fromJson(<String, dynamic>{
      ...status.raw,
      'pendingApprovals': status.pendingApprovals
          .where((approval) => approval.id != id)
          .map((approval) => <String, dynamic>{
              'id': approval.id,
              'action': approval.action,
              'target': approval.target,
              'summary': approval.summary,
              'status': approval.status,
              'promotionState': approval.promotionState,
              'promotionError': approval.promotionError,
            })
          .toList(),
    });
    return <String, dynamic>{};
  }

  @override
  Future<Map<String, dynamic>> executeSelfControl({
    required String key,
    required String value,
    String utterance = '',
  }) async =>
      <String, dynamic>{};

  @override
  Future<Map<String, dynamic>> reflect({String utterance = ''}) async =>
      <String, dynamic>{};
}

extension on RsiCampaignRecord {
  Map<String, dynamic> raw() => <String, dynamic>{
    'id': id,
    'goalId': goalId,
    'spaceId': spaceId,
    'targetKind': targetKind,
    'targetId': targetId,
    'objective': objective,
    'phase': phase,
    'status': status,
    'attempt': attempt,
    'maxAttempts': maxAttempts,
    'consecutiveFailures': consecutiveFailures,
    'lastError': lastError,
    'revision': revision,
    'createdAt': createdAt,
    'updatedAt': updatedAt,
  };
}

RsiStatusSnapshot buildStatus({List<Map<String, dynamic>> approvals = const []}) =>
    RsiStatusSnapshot.fromJson(<String, dynamic>{
      'ready': true,
      'championRevision': 7,
      'stateRevision': 12,
      'autoEvolveEnabled': true,
      'persistenceError': '',
      'pendingApprovals': approvals,
      'selfSettings': const <Map<String, dynamic>>[],
    });

RsiCampaignRecord buildCampaign({
  String id = 'campaign-1',
  String goalId = 'goal-1',
  String status = 'running',
  String lastError = '',
  Map<String, dynamic>? unknownReconciliation,
  String updatedAt = '2026-12-08T10:00:00Z',
}) =>
    RsiCampaignRecord.fromJson(<String, dynamic>{
      'id': id,
      'goalId': goalId,
      'spaceId': 'space-1',
      'targetKind': 'agent.kernel.prompt',
      'targetId': 'target-1',
      'objective': '调整内核提示词',
      'phase': 'trial',
      'status': status,
      'attempt': 1,
      'maxAttempts': 3,
      'consecutiveFailures': 0,
      'lastError': lastError,
      'unknownReconciliation': unknownReconciliation,
      'revision': 2,
      'createdAt': '2026-12-08T09:00:00Z',
      'updatedAt': updatedAt,
    });

Future<FakeRsiTaskService> pumpTray(
  WidgetTester tester,
  FakeRsiTaskService service,
) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: <Override>[
        rsiStatusServiceProvider.overrideWithValue(service),
      ],
      child: MaterialApp(
        home: Scaffold(body: Center(child: RsiTaskTray())),
      ),
    ),
  );
  await tester.pumpAndSettle();
  tester.view.physicalSize = const Size(800, 2400);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpAndSettle();
  return service;
}

Future<void> expandTray(WidgetTester tester) async {
  await tester.tap(find.byTooltip('展开'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('展示任务引用与阶段；promoted 不得显示为已核验', (tester) async {
    final service = FakeRsiTaskService(
      status: buildStatus(),
      campaigns: <RsiCampaignRecord>[
        buildCampaign(id: 'campaign-1', status: 'running'),
        buildCampaign(
          id: 'campaign-2',
          goalId: 'goal-2',
          status: 'promoted',
        ),
      ],
    );
    await pumpTray(tester, service);
    await expandTray(tester);

    expect(find.text('目标 goal-1　任务 campaign-1　尝试 1/3'), findsOneWidget);
    expect(find.text('执行中'), findsOneWidget);
    expect(
      find.byKey(const ValueKey<String>('rsi-task-card-campaign-2')),
      findsNothing,
      reason: 'promoted 与 Web 同口径不进托盘，且绝不能当作已核验展示',
    );
    expect(find.text('已写入待核验'), findsNothing);
    expect(find.text('已核验'), findsNothing);
  });

  testWidgets('unverifiable 禁用重试但允许取消，原始错误可见', (tester) async {
    const rawError = 'kernel container unavailable: cause=EHOSTUNREACH';
    final service = FakeRsiTaskService(
      status: buildStatus(),
      campaigns: <RsiCampaignRecord>[
        buildCampaign(
          id: 'campaign-unknown',
          goalId: 'goal-unknown',
          status: 'unknown',
          lastError: rawError,
          unknownReconciliation: <String, dynamic>{
            'verdict': 'unverifiable',
            'reason': 'kernel container unavailable',
            'allowedActions': <String>['inspect', 'cancel'],
          },
        ),
      ],
    );
    await pumpTray(tester, service);
    await expandTray(tester);

    expect(find.textContaining('EHOSTUNREACH'), findsOneWidget);
    expect(find.textContaining('待核实：无法核实'), findsOneWidget);
    expect(find.text('无法核实真实副作用，仅可查看或取消'), findsOneWidget);
    expect(find.text('重试'), findsNothing, reason: 'unverifiable 不允许盲重试');

    await tester.tap(find.text('取消任务'));
    await tester.pumpAndSettle();

    expect(service.controls.single['action'], 'cancel');
    expect(service.controls.single['campaignId'], 'campaign-unknown');
  });

  testWidgets('failed 开放重试且原文逐字展示', (tester) async {
    const rawError = 'gate rejected: evidence incomplete\ncause=missing receipt';
    final service = FakeRsiTaskService(
      status: buildStatus(),
      campaigns: <RsiCampaignRecord>[
        buildCampaign(
          id: 'campaign-failed',
          goalId: 'goal-failed',
          status: 'failed',
          lastError: rawError,
        ),
      ],
    );
    await pumpTray(tester, service);
    await expandTray(tester);

    final selectable = tester.widgetList<SelectableText>(
      find.byType(SelectableText),
    );
    expect(selectable.any((widget) => (widget.data ?? '') == rawError), isTrue);

    await tester.tap(find.text('重试'));
    await tester.pumpAndSettle();
    expect(service.controls.single['action'], 'retry');
  });

  testWidgets('刷新后按服务端最新状态恢复，页面重建同样恢复', (tester) async {
    final service = FakeRsiTaskService(
      status: buildStatus(),
      campaigns: <RsiCampaignRecord>[buildCampaign(status: 'running')],
    );
    await pumpTray(tester, service);
    await expandTray(tester);
    expect(find.text('执行中'), findsOneWidget);

    service.campaigns = <RsiCampaignRecord>[
      buildCampaign(status: 'paused', updatedAt: '2026-12-08T11:00:00Z'),
    ];
    await tester.tap(find.byTooltip('刷新'));
    await tester.pumpAndSettle();
    expect(find.text('已暂停'), findsOneWidget);
    expect(service.campaignsCalls, greaterThan(1));

    await tester.pumpWidget(
      ProviderScope(
        overrides: <Override>[
          rsiStatusServiceProvider.overrideWithValue(service),
        ],
        child: MaterialApp(
          home: Scaffold(
            body: Center(
              child: RsiTaskTray(key: const ValueKey<String>('reentered')),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await expandTray(tester);
    expect(find.text('已暂停'), findsOneWidget);
  });

  testWidgets('待审批展示并可批准/拒绝，动作走 decision 端点', (tester) async {
    final service = FakeRsiTaskService(
      status: buildStatus(
        approvals: <Map<String, dynamic>>[
          <String, dynamic>{
            'id': 'approval-1',
            'action': 'evolve',
            'target': 'agent.kernel.prompt',
            'summary': '调整内核提示词',
            'status': 'waiting_human',
            'promotionState': 'pending_review',
            'promotionError': 'gate rejected: evidence incomplete',
          },
        ],
      ),
      campaigns: <RsiCampaignRecord>[
        buildCampaign(status: 'waiting_approval'),
      ],
    );
    await pumpTray(tester, service);
    await expandTray(tester);

    expect(find.text('待审批：evolve'), findsOneWidget);
    expect(find.text('任务正在等待审批；批准或拒绝后才会继续。'), findsOneWidget);
    expect(find.text('重试'), findsNothing);

    await tester.tap(find.text('批准'));
    await tester.pumpAndSettle();

    expect(service.decisions.single, <String, dynamic>{
      'id': 'approval-1',
      'approved': true,
    });
    expect(find.text('待审批：evolve'), findsNothing);
  });

  testWidgets('控制失败时原样展示后端错误文本', (tester) async {
    final service = FakeRsiTaskService(
      status: buildStatus(),
      campaigns: <RsiCampaignRecord>[buildCampaign(status: 'running')],
    );
    service.controlError =
        StateError('rsi campaign: cannot pause status completed');
    await pumpTray(tester, service);
    await expandTray(tester);

    await tester.tap(find.text('暂停'));
    await tester.pumpAndSettle();

    expect(
      find.textContaining('rsi campaign: cannot pause status completed'),
      findsOneWidget,
    );
  });
}
