import 'dart:convert';

import 'package:flutter/foundation.dart';

/// RSI 状态快照。
///
/// 只解析移动端需要展示的字段；未识别字段保留在 [raw] 中，原始错误文本不做改写。
@immutable
class RsiStatusSnapshot {
  const RsiStatusSnapshot({
    required this.ready,
    required this.championRevision,
    required this.autoReflectEnabled,
    required this.autoEvolveEnabled,
    required this.persistenceError,
    required this.pendingApprovals,
    required this.cycleHistory,
    required this.selfSettings,
    required this.scopeLimitations,
    required this.stateRevision,
    required this.openBreakerCount,
    required this.evolutionCount,
    required this.rollbackStates,
    required this.raw,
  });

  final bool ready;
  final int championRevision;
  final bool autoReflectEnabled;
  final bool autoEvolveEnabled;
  final String persistenceError;
  final List<RsiPendingApproval> pendingApprovals;
  final List<RsiCycleBrief> cycleHistory;
  final List<RsiSelfSetting> selfSettings;
  final List<String> scopeLimitations;
  final int stateRevision;
  final int openBreakerCount;
  final int evolutionCount;
  final List<RsiRollbackState> rollbackStates;
  final Map<String, dynamic> raw;

  static RsiStatusSnapshot fromJson(Map<String, dynamic> json) =>
      RsiStatusSnapshot(
        ready: _readBool(json['ready']),
        championRevision: _readInt(json['championRevision']),
        autoReflectEnabled: _readBool(json['autoReflectEnabled']),
        autoEvolveEnabled: _readBool(json['autoEvolveEnabled']),
        persistenceError: (json['persistenceError'] ?? '').toString(),
        pendingApprovals: _readList(json['pendingApprovals'])
            .map(RsiPendingApproval.fromJson)
            .toList(growable: false),
        cycleHistory: _readList(json['cycleHistory'])
            .map(RsiCycleBrief.fromJson)
            .toList(growable: false),
        selfSettings: _readList(json['selfSettings'])
            .map(RsiSelfSetting.fromJson)
            .toList(growable: false),
        scopeLimitations: _readList(json['scopeLimitations'])
            .map((value) => value.toString())
            .toList(growable: false),
        stateRevision: _readInt(json['stateRevision']),
        openBreakerCount: _readInt(json['openBreakerCount']) == 0
            ? _readList(json['breakers'])
                .where((item) => item['open'] == true)
                .length
            : _readInt(json['openBreakerCount']),
        evolutionCount: _readInt(json['evolutionCount']),
        rollbackStates: _readList(json['rollbackStates'])
            .map(RsiRollbackState.fromJson)
            .toList(growable: false),
        raw: Map<String, dynamic>.unmodifiable(json),
      );

  /// 任务阶段：有等待审批时取最近一条 cycle 的阶段标记，否则用开关状态推导。
  String get phaseText {
    if (!ready) return '暂不可用';
    if (pendingApprovals.isNotEmpty) return '等待审批';
    final latest = cycleHistory.isEmpty ? null : cycleHistory.first;
    if (latest != null && latest.waitingApproval) return '等待审批';
    if (latest != null && latest.promoted) return '已晋级';
    if (latest != null && latest.error.isNotEmpty) return '失败待处理';
    return autoEvolveEnabled ? '自动进化中' : '观察中';
  }

  /// 原始错误文本汇总（持久化错误 + 周期错误 + 审批错误），逐条保留原文。
  List<String> rawErrors() {
    final errors = <String>[];
    if (persistenceError.trim().isNotEmpty) errors.add(persistenceError);
    for (final cycle in cycleHistory) {
      if (cycle.error.trim().isNotEmpty) errors.add(cycle.error);
    }
    for (final approval in pendingApprovals) {
      if (approval.promotionError.trim().isNotEmpty) {
        errors.add(approval.promotionError);
      }
    }
    return errors;
  }

  static List<Map<String, dynamic>> _readList(Object? value) {
    if (value is! List) return const <Map<String, dynamic>>[];
    return value
        .whereType<Map>()
        .map((item) => Map<String, dynamic>.from(item))
        .toList(growable: false);
  }

  static bool _readBool(Object? value) =>
      value == true || (value?.toString().toLowerCase() == 'true');

  static int _readInt(Object? value) {
    if (value is int) return value;
    if (value is num) return value.toInt();
    return int.tryParse(value?.toString() ?? '') ?? 0;
  }
}

@immutable
class RsiPendingApproval {
  const RsiPendingApproval({
    required this.id,
    required this.action,
    required this.target,
    required this.summary,
    required this.status,
    required this.promotionState,
    required this.promotionError,
    required this.requestedBy,
    required this.createdAt,
  });

  final String id;
  final String action;
  final String target;
  final String summary;
  final String status;
  final String promotionState;
  final String promotionError;
  final String requestedBy;
  final DateTime? createdAt;

  factory RsiPendingApproval.fromJson(Map<String, dynamic> json) =>
      RsiPendingApproval(
        id: (json['id'] ?? '').toString(),
        action: (json['action'] ?? '').toString(),
        target: (json['target'] ?? '').toString(),
        summary: (json['summary'] ?? '').toString(),
        status: (json['status'] ?? '').toString(),
        promotionState: (json['promotionState'] ?? '').toString(),
        promotionError: (json['promotionError'] ?? '').toString(),
        requestedBy: (json['requestedBy'] ?? '').toString(),
        createdAt: DateTime.tryParse((json['createdAt'] ?? '').toString()),
      );
}

@immutable
class RsiCycleBrief {
  const RsiCycleBrief({
    required this.cycleId,
    required this.targetKind,
    required this.targetId,
    required this.waitingApproval,
    required this.approvalId,
    required this.promoted,
    required this.error,
    required this.recordedAt,
  });

  final String cycleId;
  final String targetKind;
  final String targetId;
  final bool waitingApproval;
  final String approvalId;
  final bool promoted;
  final String error;
  final String recordedAt;

  factory RsiCycleBrief.fromJson(Map<String, dynamic> json) => RsiCycleBrief(
        cycleId: (json['cycleId'] ?? '').toString(),
        targetKind: (json['targetKind'] ?? '').toString(),
        targetId: (json['targetId'] ?? '').toString(),
        waitingApproval: json['waitingApproval'] == true,
        approvalId: (json['approvalId'] ?? '').toString(),
        promoted: json['promoted'] == true,
        error: (json['error'] ?? '').toString(),
        recordedAt: (json['recordedAt'] ?? '').toString(),
      );
}

@immutable
class RsiSelfSetting {
  const RsiSelfSetting({
    required this.key,
    required this.value,
    required this.present,
    required this.writable,
    required this.hasConsumer,
    required this.consumerState,
    required this.valueType,
    required this.risk,
    required this.description,
    required this.allowedValues,
    required this.revision,
  });

  final String key;
  final String value;
  final bool present;
  final bool writable;
  final bool hasConsumer;
  final String consumerState;
  final String valueType;
  final String risk;
  final String description;
  final List<String> allowedValues;
  final int revision;

  bool get isBoolToggle =>
      writable &&
      (valueType.toLowerCase() == 'bool' ||
          valueType.toLowerCase() == 'boolean' ||
          (allowedValues.length == 2 &&
              allowedValues.every((item) => _boolLiterals.contains(item))));

  bool get boolValue =>
      value.toLowerCase() == 'true' || value == '1' || value.toLowerCase() == 'on';

  factory RsiSelfSetting.fromJson(Map<String, dynamic> json) => RsiSelfSetting(
        key: (json['key'] ?? '').toString(),
        value: (json['value'] ?? '').toString(),
        present: json['present'] == true,
        writable: json['writable'] == true,
        hasConsumer: json['hasConsumer'] == true,
        consumerState: (json['consumerState'] ?? '').toString(),
        valueType: (json['valueType'] ?? '').toString(),
        risk: (json['risk'] ?? '').toString(),
        description: (json['description'] ?? '').toString(),
        allowedValues: (json['allowedValues'] is List)
            ? (json['allowedValues'] as List)
                .map((item) => item.toString())
                .toList(growable: false)
            : const <String>[],
        revision: int.tryParse((json['revision'] ?? '').toString()) ?? 0,
      );
}

const Set<String> _boolLiterals = <String>{'true', 'false'};

int _rsiReadInt(Object? value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  return int.tryParse(value?.toString() ?? '') ?? 0;
}

/// 服务端未核实结论（`/api/rsi/campaigns` 的 unknownReconciliation）。
///
/// verdict 决定重试门：unverifiable 不允许盲重试，not_applied 仅在
/// allowedActions 含 retry 时开放，applied 视为已生效无需重试。
@immutable
class RsiUnknownReconciliation {
  const RsiUnknownReconciliation({
    required this.verdict,
    required this.reason,
    required this.allowedActions,
    required this.checkedAt,
  });

  final String verdict;
  final String reason;
  final List<String> allowedActions;
  final String checkedAt;

  bool allows(String action) =>
      allowedActions.map((item) => item.trim().toLowerCase()).contains(action);

  static RsiUnknownReconciliation? fromJson(Object? value) {
    if (value is! Map) return null;
    final verdict = (value['verdict'] ?? '').toString().trim().toLowerCase();
    if (verdict.isEmpty) return null;
    return RsiUnknownReconciliation(
      verdict: verdict,
      reason: (value['reason'] ?? '').toString().trim(),
      allowedActions: value['allowedActions'] is List
          ? (value['allowedActions'] as List)
                .map((item) => item.toString().trim().toLowerCase())
                .where((item) => item.isNotEmpty)
                .toList(growable: false)
          : const <String>[],
      checkedAt: (value['checkedAt'] ?? '').toString().trim(),
    );
  }
}

/// 进化任务（campaign）记录，对应 `/api/rsi/campaigns` 单条。
@immutable
class RsiCampaignRecord {
  const RsiCampaignRecord({
    required this.id,
    required this.goalId,
    required this.spaceId,
    required this.targetKind,
    required this.targetId,
    required this.objective,
    required this.phase,
    required this.status,
    required this.attempt,
    required this.maxAttempts,
    required this.consecutiveFailures,
    required this.lastCandidateId,
    required this.lastError,
    required this.unknownReconciliation,
    required this.revision,
    required this.createdAt,
    required this.updatedAt,
    required this.foregroundReason,
  });

  final String id;
  final String goalId;
  final String spaceId;
  final String targetKind;
  final String targetId;
  final String objective;
  final String phase;
  final String status;
  final int attempt;
  final int maxAttempts;
  final int consecutiveFailures;
  final String lastCandidateId;
  final String lastError;
  final RsiUnknownReconciliation? unknownReconciliation;
  final int revision;
  final String createdAt;
  final String updatedAt;
  final String foregroundReason;

  factory RsiCampaignRecord.fromJson(Map<String, dynamic> json) =>
      RsiCampaignRecord(
        id: (json['id'] ?? '').toString(),
        goalId: (json['goalId'] ?? '').toString(),
        spaceId: (json['spaceId'] ?? '').toString(),
        targetKind: (json['targetKind'] ?? '').toString(),
        targetId: (json['targetId'] ?? '').toString(),
        objective: (json['objective'] ?? '').toString(),
        phase: (json['phase'] ?? '').toString(),
        status: (json['status'] ?? '').toString(),
        attempt: _rsiReadInt(json['attempt']),
        maxAttempts: _rsiReadInt(json['maxAttempts']),
        consecutiveFailures: _rsiReadInt(json['consecutiveFailures']),
        lastCandidateId: (json['lastCandidateId'] ?? '').toString(),
        lastError: (json['lastError'] ?? '').toString(),
        unknownReconciliation: RsiUnknownReconciliation.fromJson(
          json['unknownReconciliation'],
        ),
        revision: _rsiReadInt(json['revision']),
        createdAt: (json['createdAt'] ?? '').toString(),
        updatedAt: (json['updatedAt'] ?? '').toString(),
        foregroundReason: (json['foregroundReason'] ?? '').toString(),
      );
}

enum RsiPhaseTag { success, warning, danger, info, primary }

/// 任务阶段展示口径，与 Web 侧 `rsi-status-phase.ts` 保持一致。
@immutable
class RsiPhasePresentation {
  const RsiPhasePresentation({
    required this.status,
    required this.label,
    required this.tag,
    required this.isTerminalSuccess,
    required this.canRetry,
    required this.canCancel,
  });

  final String status;
  final String label;
  final RsiPhaseTag tag;
  final bool isTerminalSuccess;
  final bool canRetry;
  final bool canCancel;
}

const Map<String, RsiPhasePresentation> _rsiPhaseMap =
    <String, RsiPhasePresentation>{
  'queued': RsiPhasePresentation(
    status: 'queued',
    label: '排队中',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'running': RsiPhasePresentation(
    status: 'running',
    label: '执行中',
    tag: RsiPhaseTag.primary,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'waiting_device': RsiPhasePresentation(
    status: 'waiting_device',
    label: '等待设备',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'waiting_approval': RsiPhasePresentation(
    status: 'waiting_approval',
    label: '待审批',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: true,
  ),
  'evaluated': RsiPhasePresentation(
    status: 'evaluated',
    label: '已评估未生效',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'applied_unverified': RsiPhasePresentation(
    status: 'applied_unverified',
    label: '已写入待核验',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'applied': RsiPhasePresentation(
    status: 'applied',
    label: '已应用待确认',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: false,
  ),
  'verified': RsiPhasePresentation(
    status: 'verified',
    label: '已生效已核验',
    tag: RsiPhaseTag.success,
    isTerminalSuccess: true,
    canRetry: false,
    canCancel: false,
  ),
  'failed': RsiPhasePresentation(
    status: 'failed',
    label: '执行失败',
    tag: RsiPhaseTag.danger,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'cancelled': RsiPhasePresentation(
    status: 'cancelled',
    label: '已取消',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'unknown': RsiPhasePresentation(
    status: 'unknown',
    label: '结果未知（停止重试）',
    tag: RsiPhaseTag.danger,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: false,
  ),
  'rolled_back': RsiPhasePresentation(
    status: 'rolled_back',
    label: '已回滚',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'not_applied': RsiPhasePresentation(
    status: 'not_applied',
    label: '未执行',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'proposed': RsiPhasePresentation(
    status: 'queued',
    label: '已立项排队',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'paused': RsiPhasePresentation(
    status: 'paused',
    label: '已暂停',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'snapshot': RsiPhasePresentation(
    status: 'running',
    label: '快照已生成',
    tag: RsiPhaseTag.primary,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'trial': RsiPhasePresentation(
    status: 'running',
    label: '试验运行中',
    tag: RsiPhaseTag.primary,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'completed': RsiPhasePresentation(
    status: 'verified',
    label: '已生效已核验',
    tag: RsiPhaseTag.success,
    isTerminalSuccess: true,
    canRetry: false,
    canCancel: false,
  ),
  'promoted': RsiPhasePresentation(
    status: 'verified',
    label: '已晋升生效',
    tag: RsiPhaseTag.success,
    isTerminalSuccess: true,
    canRetry: false,
    canCancel: false,
  ),
  'rejected': RsiPhasePresentation(
    status: 'failed',
    label: '已拒绝',
    tag: RsiPhaseTag.danger,
    isTerminalSuccess: false,
    canRetry: true,
    canCancel: false,
  ),
  'abandoned': RsiPhasePresentation(
    status: 'cancelled',
    label: '已取消',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: false,
  ),
  'accepted': RsiPhasePresentation(
    status: 'queued',
    label: '已入队',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'auto_evolve_disabled': RsiPhasePresentation(
    status: 'paused',
    label: '自动进化已关闭（排队中）',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'pending_target': RsiPhasePresentation(
    status: 'waiting_device',
    label: '待解析目标',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
  'capability_reused': RsiPhasePresentation(
    status: 'evaluated',
    label: '已复用现有能力',
    tag: RsiPhaseTag.info,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: true,
  ),
};

RsiPhasePresentation presentRsiPhase(String? rawStatus) {
  final key = (rawStatus ?? '').trim().toLowerCase();
  final mapped = _rsiPhaseMap[key];
  if (mapped != null) return mapped;
  return RsiPhasePresentation(
    status: key.isEmpty ? 'unknown' : key,
    label: key.isEmpty ? '状态未知' : '状态: $key',
    tag: RsiPhaseTag.warning,
    isTerminalSuccess: false,
    canRetry: false,
    canCancel: false,
  );
}

bool shouldShowRsiRetryAction(String? rawStatus) {
  final normalized = (rawStatus ?? '').trim().toLowerCase();
  return normalized == 'failed' || normalized == 'unknown';
}

/// 重试门结论：none 不展示重试；retry 直接重试；reconcile 需先对账。
enum RsiRetryMode { none, retry, reconcile }

@immutable
class RsiTaskCardModel {
  const RsiTaskCardModel({
    required this.campaignId,
    required this.goalId,
    required this.objective,
    required this.targetKind,
    required this.targetId,
    required this.phase,
    required this.rawStatus,
    required this.attempt,
    required this.maxAttempts,
    required this.progress,
    required this.lastError,
    required this.unknown,
    required this.pendingApproval,
    required this.verified,
    required this.canInspect,
    required this.canCancel,
    required this.retryMode,
    required this.retryDisabledReason,
    required this.updatedAt,
  });

  final String campaignId;
  final String goalId;
  final String objective;
  final String targetKind;
  final String targetId;
  final RsiPhasePresentation phase;
  final String rawStatus;
  final int attempt;
  final int maxAttempts;
  final int progress;
  final String lastError;
  final RsiUnknownReconciliation? unknown;
  final bool pendingApproval;
  final bool verified;
  final bool canInspect;
  final bool canCancel;
  final RsiRetryMode retryMode;
  final String retryDisabledReason;
  final String updatedAt;

  static const Set<String> _verifiedStatuses = <String>{'completed', 'verified'};
  static const Set<String> _hiddenStatuses = <String>{
    'verified',
    'completed',
    'promoted',
    'cancelled',
  };

  static bool isVerifiedStatus(String? status) =>
      _verifiedStatuses.contains((status ?? '').trim().toLowerCase());

  static bool isHiddenForTray(RsiCampaignRecord campaign) =>
      _hiddenStatuses.contains(presentRsiPhase(campaign.status).status);

  static int _coarseProgress(
    String status,
    int attempt,
    int maxAttempts,
  ) {
    final phase = presentRsiPhase(status);
    if (phase.isTerminalSuccess) return 100;
    if (<String>['failed', 'cancelled', 'unknown'].contains(phase.status)) {
      return 0;
    }
    if (
      <String>['applied', 'applied_unverified', 'evaluated'].contains(
        phase.status,
      )
    ) {
      return 80;
    }
    if (phase.status == 'running') return 50;
    if (maxAttempts > 0 && attempt > 0) {
      return (attempt / maxAttempts * 40).round().clamp(0, 40);
    }
    return 0;
  }

  static ({RsiRetryMode mode, String reason}) _resolveRetry(
    RsiPhasePresentation phase,
    String rawStatus,
    RsiUnknownReconciliation? unknown,
  ) {
    if (phase.status == 'failed') {
      return (mode: RsiRetryMode.retry, reason: '');
    }
    if (phase.status == 'unknown') {
      if (unknown?.verdict == 'applied') {
        return (
          mode: RsiRetryMode.none,
          reason: '对账结论为已生效，无需重试',
        );
      }
      if (unknown?.verdict == 'unverifiable') {
        return (
          mode: RsiRetryMode.none,
          reason: '无法核实真实副作用，仅可查看或取消',
        );
      }
      if (unknown?.verdict == 'not_applied') {
        return unknown!.allows('retry')
            ? (mode: RsiRetryMode.retry, reason: '')
            : (
              mode: RsiRetryMode.none,
              reason:
                  '对账仅允许：${unknown.allowedActions.join('、').isEmpty ? '无' : unknown.allowedActions.join('、')}',
            );
      }
      if (unknown != null &&
          !unknown.allows('retry') &&
          !unknown.allows('reconcile')) {
        return (
          mode: RsiRetryMode.none,
          reason:
              '对账仅允许：${unknown.allowedActions.join('、').isEmpty ? '无' : unknown.allowedActions.join('、')}',
        );
      }
      return (
        mode: RsiRetryMode.reconcile,
        reason: '尚未核实，重试前先对账真实绑定与副作用',
      );
    }
    if (!shouldShowRsiRetryAction(rawStatus)) {
      if (phase.status == 'waiting_approval') {
        return (mode: RsiRetryMode.none, reason: '待审批任务不开放重试');
      }
      if (
        phase.status == 'applied_unverified' || phase.status == 'applied'
      ) {
        return (mode: RsiRetryMode.none, reason: '已应用待核验，不开放盲重试');
      }
      return (mode: RsiRetryMode.none, reason: '');
    }
    return (mode: RsiRetryMode.retry, reason: '');
  }

  /// 由 campaign 构建卡片模型；与 Web 侧 `buildRSITaskCardModel` 同口径：
  /// promoted/completed 不等于 verified，只有 completed/verified 才算已核验。
  static RsiTaskCardModel? fromCampaign(RsiCampaignRecord? campaign) {
    if (campaign == null) return null;
    final goalId = campaign.goalId.trim();
    if (goalId.isEmpty) return null;
    final rawStatus = campaign.status.trim();
    if (rawStatus.isEmpty) return null;

    final verified = isVerifiedStatus(campaign.status);
    var phase = presentRsiPhase(rawStatus);
    if (!verified && phase.isTerminalSuccess) {
      phase = presentRsiPhase('applied_unverified');
    }
    final unknown = campaign.unknownReconciliation;
    final retry = _resolveRetry(phase, rawStatus, unknown);
    final canCancel =
        campaign.id.trim().isNotEmpty &&
        (phase.canCancel || (unknown?.allows('cancel') ?? false));

    return RsiTaskCardModel(
      campaignId: campaign.id,
      goalId: goalId,
      objective: campaign.objective.trim().isEmpty
          ? campaign.targetId.trim()
          : campaign.objective.trim(),
      targetKind: campaign.targetKind,
      targetId: campaign.targetId,
      phase: phase,
      rawStatus: rawStatus,
      attempt: campaign.attempt,
      maxAttempts: campaign.maxAttempts,
      progress: _coarseProgress(
        rawStatus,
        campaign.attempt,
        campaign.maxAttempts,
      ),
      lastError: campaign.lastError.trim(),
      unknown: unknown,
      pendingApproval: phase.status == 'waiting_approval',
      verified: verified,
      canInspect: true,
      canCancel: canCancel,
      retryMode: retry.mode,
      retryDisabledReason: retry.reason,
      updatedAt: campaign.updatedAt,
    );
  }
}

String describeRsiUnknownVerdict(String? verdict) {
  switch ((verdict ?? '').trim().toLowerCase()) {
    case 'applied':
      return '已生效（对账核实）';
    case 'not_applied':
      return '未生效（可重试）';
    case 'unverifiable':
      return '无法核实';
    default:
      final raw = (verdict ?? '').trim();
      return raw.isEmpty ? '尚未对账' : '未知结论：$raw';
  }
}

@immutable
class RsiRollbackState {
  const RsiRollbackState({
    required this.targetId,
    required this.championVersion,
    required this.priorSnapshots,
    required this.bindingModified,
    required this.available,
  });

  final String targetId;
  final String championVersion;
  final int priorSnapshots;
  final bool bindingModified;
  final bool available;

  factory RsiRollbackState.fromJson(Map<String, dynamic> json) =>
      RsiRollbackState(
        targetId: (json['targetId'] ?? '').toString(),
        championVersion: (json['championVersion'] ?? '').toString(),
        priorSnapshots: _rsiReadInt(json['priorSnapshots']),
        bindingModified: json['bindingModified'] == true,
        available: json['available'] == true,
      );
}

@immutable
class RsiHistoryRecord {
  const RsiHistoryRecord({
    required this.seq,
    required this.kind,
    required this.spaceId,
    required this.goalId,
    required this.targetId,
    required this.refId,
    required this.parentIds,
    required this.approvalId,
    required this.preAuthId,
    required this.actorId,
    required this.championVersion,
    required this.championDigest,
    required this.payload,
    required this.createdAt,
  });

  final int seq;
  final String kind;
  final String spaceId;
  final String goalId;
  final String targetId;
  final String refId;
  final List<String> parentIds;
  final String approvalId;
  final String preAuthId;
  final String actorId;
  final String championVersion;
  final String championDigest;
  final Map<String, dynamic> payload;
  final String createdAt;

  String get statusLabel {
    if (payload['promoted'] == true) return '已晋升';
    final error = (payload['error'] ?? '').toString().trim();
    if (error.isNotEmpty) return '失败';
    if (payload['triggered'] == false && payload['suppressed'] == true) {
      return '已抑制';
    }
    if (payload['changed'] == false) return '无变更';
    return '已记录';
  }

  factory RsiHistoryRecord.fromJson(Map<String, dynamic> json) {
    Map<String, dynamic> payload;
    final rawPayload = json['payload'];
    if (rawPayload is Map) {
      payload = Map<String, dynamic>.from(rawPayload);
    } else if (rawPayload is String && rawPayload.trim().isNotEmpty) {
      try {
        final decoded = jsonDecode(rawPayload);
        payload = decoded is Map
            ? Map<String, dynamic>.from(decoded)
            : const <String, dynamic>{};
      } catch (_) {
        payload = const <String, dynamic>{};
      }
    } else {
      payload = const <String, dynamic>{};
    }
    return RsiHistoryRecord(
      seq: _rsiReadInt(json['seq']),
      kind: (json['kind'] ?? '').toString(),
      spaceId: (json['spaceId'] ?? '').toString(),
      goalId: (json['goalId'] ?? '').toString(),
      targetId: (json['targetId'] ?? '').toString(),
      refId: (json['refId'] ?? '').toString(),
      parentIds: json['parentIds'] is List
          ? (json['parentIds'] as List)
                .map((item) => item.toString())
                .toList(growable: false)
          : const <String>[],
      approvalId: (json['approvalId'] ?? '').toString(),
      preAuthId: (json['preAuthId'] ?? '').toString(),
      actorId: (json['actorId'] ?? '').toString(),
      championVersion: (json['championVersion'] ?? '').toString(),
      championDigest: (json['championDigest'] ?? '').toString(),
      payload: payload,
      createdAt: (json['createdAt'] ?? '').toString(),
    );
  }
}

@immutable
class RsiHistoryPage {
  const RsiHistoryPage({
    required this.history,
    required this.total,
    required this.limit,
    required this.offset,
  });

  final List<RsiHistoryRecord> history;
  final int total;
  final int limit;
  final int offset;

  factory RsiHistoryPage.fromJson(Map<String, dynamic> json) {
    final raw = json['history'];
    return RsiHistoryPage(
      history: raw is List
          ? raw
                .whereType<Map>()
                .map(
                  (item) => RsiHistoryRecord.fromJson(
                    Map<String, dynamic>.from(item),
                  ),
                )
                .toList(growable: false)
          : const <RsiHistoryRecord>[],
      total: _rsiReadInt(json['total']),
      limit: _rsiReadInt(json['limit']),
      offset: _rsiReadInt(json['offset']),
    );
  }
}
