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
}
