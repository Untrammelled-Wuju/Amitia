import 'package:amitia_app/core/settings/rsi_status_models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('RsiStatusSnapshot', () {
    test('解析状态、待审批、自控件并保留原始错误文本', () {
      final snapshot = RsiStatusSnapshot.fromJson(<String, dynamic>{
        'ready': true,
        'championRevision': 7,
        'stateRevision': 12,
        'autoReflectEnabled': false,
        'autoEvolveEnabled': true,
        'openBreakerCount': 3,
        'evolutionCount': 4,
        'persistenceError': 'disk io failed: cause=ENOSPC',
        'scopeLimitations': <String>['no_network'],
        'pendingApprovals': <Map<String, dynamic>>[
          <String, dynamic>{
            'id': 'approval-1',
            'action': 'evolve',
            'target': 'agent.kernel.prompt',
            'summary': '调整内核提示词',
            'status': 'waiting_human',
            'promotionState': 'pending_review',
            'promotionError': 'gate rejected: evidence incomplete',
            'requestedBy': 'system',
            'createdAt': '2026-12-05T10:00:00Z',
          },
        ],
        'cycleHistory': <Map<String, dynamic>>[
          <String, dynamic>{
            'cycleId': 'cycle-9',
            'waitingApproval': true,
            'promoted': false,
            'error': '',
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
            'revision': 3,
          },
        ],
      });

      expect(snapshot.ready, isTrue);
      expect(snapshot.championRevision, 7);
      expect(snapshot.phaseText, '等待审批');
      expect(snapshot.pendingApprovals.single.id, 'approval-1');
      expect(snapshot.cycleHistory.single.waitingApproval, isTrue);
      expect(snapshot.selfSettings.single.isBoolToggle, isTrue);
      expect(snapshot.selfSettings.single.boolValue, isTrue);
      expect(
        snapshot.rawErrors(),
        containsAll(<String>[
          'disk io failed: cause=ENOSPC',
          'gate rejected: evidence incomplete',
        ]),
      );
      expect(snapshot.rawErrors(), hasLength(2));
    });

    test('缺字段时给出确定性默认值，不抛异常', () {
      final snapshot = RsiStatusSnapshot.fromJson(const <String, dynamic>{});
      expect(snapshot.ready, isFalse);
      expect(snapshot.phaseText, '暂不可用');
      expect(snapshot.pendingApprovals, isEmpty);
      expect(snapshot.rawErrors(), isEmpty);
      expect(snapshot.openBreakerCount, 0);
    });

    test('未就绪与无审批时阶段来自开关状态', () {
      final snapshot = RsiStatusSnapshot.fromJson(const <String, dynamic>{
        'ready': true,
        'autoEvolveEnabled': true,
      });
      expect(snapshot.phaseText, '自动进化中');
      final observing = RsiStatusSnapshot.fromJson(const <String, dynamic>{
        'ready': true,
        'autoEvolveEnabled': false,
      });
      expect(observing.phaseText, '观察中');
    });
  });

  group('RsiTaskCardModel', () {
    RsiCampaignRecord campaign({
      String status = 'running',
      String goalId = 'goal-1',
      String objective = '调整内核提示词',
      String lastError = '',
      Map<String, dynamic>? unknownReconciliation,
      int attempt = 1,
      int maxAttempts = 3,
      String updatedAt = '2026-12-08T10:00:00Z',
    }) =>
        RsiCampaignRecord.fromJson(<String, dynamic>{
          'id': 'campaign-1',
          'goalId': goalId,
          'spaceId': 'space-1',
          'targetKind': 'agent.kernel.prompt',
          'targetId': 'target-1',
          'objective': objective,
          'phase': 'trial',
          'status': status,
          'attempt': attempt,
          'maxAttempts': maxAttempts,
          'consecutiveFailures': 0,
          'lastError': lastError,
          'unknownReconciliation': unknownReconciliation,
          'revision': 2,
          'createdAt': '2026-12-08T09:00:00Z',
          'updatedAt': updatedAt,
        });

    test('promoted 不等于 verified，按 Web 同口径降级为已写入待核验', () {
      final model = RsiTaskCardModel.fromCampaign(campaign(status: 'promoted'));
      expect(model, isNotNull);
      expect(model!.verified, isFalse, reason: 'promoted 不得显示为已核验');
      expect(model.phase.status, 'applied_unverified');
      expect(model.phase.label, '已写入待核验');
      expect(RsiTaskCardModel.isHiddenForTray(campaign(status: 'promoted')), isTrue);
    });

    test('completed 与 verified 才算已核验，且不在托盘中展示', () {
      for (final status in <String>['completed', 'verified']) {
        final model = RsiTaskCardModel.fromCampaign(campaign(status: status));
        expect(model!.verified, isTrue, reason: '$status 必须视为已核验');
        expect(model.phase.isTerminalSuccess, isTrue);
        expect(RsiTaskCardModel.isHiddenForTray(campaign(status: status)), isTrue);
      }
    });

    test('unverifiable 禁止重试，但允许取消；原文原因保留', () {
      final model = RsiTaskCardModel.fromCampaign(
        campaign(
          status: 'unknown',
          lastError: 'kernel container unavailable: cause=EHOSTUNREACH',
          unknownReconciliation: <String, dynamic>{
            'verdict': 'unverifiable',
            'reason': 'kernel container unavailable',
            'allowedActions': <String>['inspect', 'cancel'],
            'checkedAt': '2026-12-08T10:05:00Z',
          },
        ),
      );
      expect(model!.retryMode, RsiRetryMode.none);
      expect(model.retryDisabledReason, '无法核实真实副作用，仅可查看或取消');
      expect(model.canCancel, isTrue);
      expect(model.verified, isFalse);
      expect(model.lastError, contains('EHOSTUNREACH'));
      expect(
        describeRsiUnknownVerdict(model.unknown!.verdict),
        '无法核实',
      );
    });

    test('not_applied 仅在 allowedActions 含 retry 时开放重试', () {
      final retryable = RsiTaskCardModel.fromCampaign(
        campaign(
          status: 'unknown',
          unknownReconciliation: <String, dynamic>{
            'verdict': 'not_applied',
            'reason': 'no side effect observed',
            'allowedActions': <String>['retry'],
          },
        ),
      );
      expect(retryable!.retryMode, RsiRetryMode.retry);

      final locked = RsiTaskCardModel.fromCampaign(
        campaign(
          status: 'unknown',
          unknownReconciliation: <String, dynamic>{
            'verdict': 'not_applied',
            'allowedActions': <String>['inspect'],
          },
        ),
      );
      expect(locked!.retryMode, RsiRetryMode.none);
      expect(locked.retryDisabledReason, '对账仅允许：inspect');
    });

    test('unknown 未对账时进入 reconcile，而不是直接重试', () {
      final model = RsiTaskCardModel.fromCampaign(campaign(status: 'unknown'));
      expect(model!.retryMode, RsiRetryMode.reconcile);
      expect(model.retryDisabledReason, contains('对账真实绑定与副作用'));
    });

    test('待审批任务不开放重试，pendingApproval 与取消门正确', () {
      final model = RsiTaskCardModel.fromCampaign(
        campaign(status: 'waiting_approval'),
      );
      expect(model!.pendingApproval, isTrue);
      expect(model.retryMode, RsiRetryMode.none);
      expect(model.retryDisabledReason, '待审批任务不开放重试');
      expect(model.canCancel, isTrue);
      expect(RsiTaskCardModel.isHiddenForTray(campaign(status: 'waiting_approval')),
          isFalse);
    });

    test('failed 开放重试且原始错误逐字保留', () {
      const raw = 'gate rejected: evidence incomplete\ncause=missing receipt';
      final model = RsiTaskCardModel.fromCampaign(
        campaign(status: 'failed', lastError: raw),
      );
      expect(model!.retryMode, RsiRetryMode.retry);
      expect(model.retryDisabledReason, isEmpty);
      expect(model.lastError, raw);
      expect(model.progress, 0);
    });

    test('粗粒度进度与阶段映射和 Web 一致', () {
      expect(
        RsiTaskCardModel.fromCampaign(campaign(status: 'running'))!.progress,
        50,
      );
      expect(
        RsiTaskCardModel.fromCampaign(
          campaign(status: 'applied_unverified'),
        )!
            .progress,
        80,
      );
      expect(
        RsiTaskCardModel.fromCampaign(campaign(status: 'verified'))!.progress,
        100,
      );
      expect(
        RsiTaskCardModel.fromCampaign(
          campaign(status: 'paused'),
        )!
            .phase
            .label,
        '已暂停',
      );
      expect(
        presentRsiPhase('auto_evolve_disabled').label,
        '自动进化已关闭（排队中）',
      );
      expect(presentRsiPhase('').status, 'unknown');
    });

    test('缺 goalId 或 status 的 campaign 不产出卡片', () {
      expect(
        RsiTaskCardModel.fromCampaign(campaign(goalId: '')),
        isNull,
      );
      expect(RsiTaskCardModel.fromCampaign(campaign(status: '')), isNull);
      expect(RsiTaskCardModel.fromCampaign(null), isNull);
    });
  });
}
