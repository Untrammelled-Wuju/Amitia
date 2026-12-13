import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/settings/rsi_status_controller.dart';
import 'package:amitia_app/core/settings/rsi_status_models.dart';
import 'package:amitia_app/core/settings/rsi_status_service.dart';
import 'package:amitia_app/features/settings/presentation/pages/rsi_evolution_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

class FakeRsiHistoryService implements RsiStatusService, RsiHistoryService {
  FakeRsiHistoryService(this.snapshot, this.history);

  RsiStatusSnapshot snapshot;
  RsiHistoryPage history;
  int statusCalls = 0;
  final List<Map<String, dynamic>> rollbacks = <Map<String, dynamic>>[];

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
  }) async => <String, dynamic>{};

  @override
  Future<Map<String, dynamic>> decideApproval({
    required String id,
    required bool approved,
  }) async => <String, dynamic>{};

  @override
  Future<Map<String, dynamic>> reflect({String utterance = ''}) async =>
      <String, dynamic>{};

  @override
  Future<RsiHistoryPage> fetchHistory({
    required String kind,
    int limit = 40,
    int offset = 0,
  }) async => history;

  @override
  Future<Map<String, dynamic>> rollbackTarget({
    required String targetId,
    String reason = '',
    int? expectedRevision,
  }) async {
    rollbacks.add(<String, dynamic>{
      'targetId': targetId,
      'reason': reason,
      'expectedRevision': expectedRevision,
    });
    return <String, dynamic>{};
  }
}

RsiStatusSnapshot buildSnapshot() => RsiStatusSnapshot.fromJson(<String, dynamic>{
      'ready': true,
      'championRevision': 7,
      'stateRevision': 12,
      'autoEvolveEnabled': true,
      'rollbackStates': <Map<String, dynamic>>[
        <String, dynamic>{
          'targetId': 'core.strategy',
          'championVersion': 'v3',
          'priorSnapshots': 2,
          'bindingModified': false,
          'available': true,
        },
      ],
      'selfSettings': <Map<String, dynamic>>[],
    });

void main() {
  testWidgets('进化历史渲染周期/状态/rollback 状态并可撤销', (tester) async {
    final service = FakeRsiHistoryService(
      buildSnapshot(),
      RsiHistoryPage(
        history: <RsiHistoryRecord>[
          const RsiHistoryRecord(
            seq: 1,
            kind: 'cycle',
            spaceId: 'space_test',
            goalId: 'goal-1',
            targetId: 'core.strategy',
            refId: 'cycle-1',
            parentIds: <String>[],
            approvalId: '',
            preAuthId: '',
            actorId: 'device-1',
            championVersion: 'v3',
            championDigest: '',
            payload: <String, dynamic>{'promoted': true},
            createdAt: '2026-12-13T10:00:00Z',
          ),
        ],
        total: 1,
        limit: 40,
        offset: 0,
      ),
    );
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

    await tester.scrollUntilVisible(find.text('cycle-1'), 200);
    expect(find.text('cycle-1'), findsOneWidget);
    expect(find.textContaining('状态：已晋升'), findsOneWidget);
    expect(find.textContaining('可撤销 · 2 快照'), findsWidgets);

    await tester.scrollUntilVisible(find.text('撤销').first, 200);
    await tester.ensureVisible(find.text('撤销').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('撤销').first);
    await tester.pumpAndSettle();

    expect(service.rollbacks.single['targetId'], 'core.strategy');
    expect(service.rollbacks.single['expectedRevision'], 7);
  });
}
