import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/settings/rsi_status_controller.dart';
import 'package:amitia_app/core/settings/rsi_status_models.dart';
import 'package:amitia_app/core/settings/rsi_status_service.dart';
import 'package:amitia_app/features/settings/presentation/pages/rsi_evolution_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class FakeRsiStatusService implements RsiStatusService {
  FakeRsiStatusService(this.snapshot);

  RsiStatusSnapshot snapshot;
  int statusCalls = 0;
  final List<Map<String, dynamic>> executed = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> decisions = <Map<String, dynamic>>[];

  @override
  Future<RsiStatusSnapshot> fetchStatus() async {
    statusCalls += 1;
    return snapshot;
  }

  @override
  Future<RsiCampaignPage> fetchCampaigns({int limit = 100, int offset = 0}) async =>
      RsiCampaignPage(
        campaigns: const <RsiCampaignRecord>[],
        total: 0,
        limit: limit,
        offset: offset,
      );

  @override
  Future<RsiCampaignRecord> controlCampaign({
    required String campaignId,
    required String action,
  }) async {
    throw UnimplementedError('本页不触发任务控制');
  }

  @override
  Future<Map<String, dynamic>> executeSelfControl({
    required String key,
    required String value,
    String utterance = '',
  }) async {
    executed.add(<String, dynamic>{'key': key, 'value': value});
    if (key == 'rsi.failing') {
      return <String, dynamic>{'error': 'backend refused: unauthorized'};
    }
    snapshot = _snapshotWithSetting(key, value);
    return <String, dynamic>{};
  }

  @override
  Future<Map<String, dynamic>> decideApproval({
    required String id,
    required bool approved,
  }) async {
    decisions.add(<String, dynamic>{'id': id, 'approved': approved});
    return <String, dynamic>{};
  }

  @override
  Future<Map<String, dynamic>> reflect({String utterance = ''}) async =>
      <String, dynamic>{};

  RsiStatusSnapshot _snapshotWithSetting(String key, String value) {
    return RsiStatusSnapshot.fromJson(<String, dynamic>{
      ...snapshot.raw,
      'selfSettings': snapshot.selfSettings
          .map(
            (setting) => <String, dynamic>{
              'key': setting.key,
              'value': setting.key == key ? value : setting.value,
              'writable': true,
              'valueType': 'bool',
              'description': setting.description,
              'risk': setting.risk,
            },
          )
          .toList(),
    });
  }
}

RsiStatusSnapshot buildSnapshot() => RsiStatusSnapshot.fromJson(<String, dynamic>{
      'ready': true,
      'championRevision': 7,
      'stateRevision': 12,
      'autoEvolveEnabled': true,
      'persistenceError': 'disk io failed: cause=ENOSPC',
      'pendingApprovals': <Map<String, dynamic>>[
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
      'selfSettings': <Map<String, dynamic>>[
        <String, dynamic>{
          'key': 'rsi.autoEvolve',
          'value': 'true',
          'writable': true,
          'valueType': 'bool',
          'description': '自动进化',
          'risk': 'high',
        },
        <String, dynamic>{
          'key': 'rsi.failing',
          'value': 'false',
          'writable': true,
          'valueType': 'bool',
          'description': '写入会失败的开关',
          'risk': 'medium',
        },
      ],
    });

void main() {
  Future<void> pumpPage(WidgetTester tester, FakeRsiStatusService service) async {
    final router = GoRouter(
      initialLocation: '/',
      routes: <GoRoute>[
        GoRoute(path: '/', builder: (_, __) => const RsiEvolutionPage()),
      ],
    );
    addTearDown(router.dispose);
    await tester.pumpWidget(
      ProviderScope(
        overrides: <Override>[
          rsiStatusServiceProvider.overrideWithValue(service),
        ],
        child: MaterialApp.router(routerConfig: router),
      ),
    );
    await tester.pumpAndSettle();
    tester.view.physicalSize = const Size(800, 2400);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpAndSettle();
  }

  testWidgets('P09-06 页面展示阶段、审批与原始错误，开关实际生效', (tester) async {
    final service = FakeRsiStatusService(buildSnapshot());
    await pumpPage(tester, service);

    expect(find.text('当前阶段：等待审批'), findsOneWidget);
    final rawTexts = tester
        .widgetList<SelectableText>(find.byType(SelectableText))
        .map((widget) => widget.data ?? '')
        .toList();
    expect(rawTexts.any((text) => text.contains('disk io failed: cause=ENOSPC')), isTrue);
    expect(
      rawTexts.any((text) => text.contains('gate rejected: evidence incomplete')),
      isTrue,
    );
    expect(find.text('调整内核提示词'), findsOneWidget);

    await tester.tap(find.byType(Switch).first);
    await tester.pumpAndSettle();

    expect(
      service.executed.first['key'],
      'rsi.autoEvolve',
      reason: '点击开关必须实际调用后端 self-control/execute',
    );
    expect(service.statusCalls, greaterThan(1), reason: '写入后必须重新拉取状态');
  });

  testWidgets('后端拒绝时原样显示 error 文本，不改写不吞掉', (tester) async {
    final service = FakeRsiStatusService(buildSnapshot());
    await pumpPage(tester, service);

    await tester.tap(find.text('写入会失败的开关'));
    await tester.pumpAndSettle();

    expect(find.textContaining('backend refused: unauthorized'), findsOneWidget);
    expect(service.executed.single['key'], 'rsi.failing');
  });

  testWidgets('刷新动作触发一次新状态拉取', (tester) async {
    final service = FakeRsiStatusService(buildSnapshot());
    await pumpPage(tester, service);

    await tester.tap(find.text('手动反思'));
    await tester.pumpAndSettle();

    expect(service.statusCalls, greaterThan(1));
  });
}
