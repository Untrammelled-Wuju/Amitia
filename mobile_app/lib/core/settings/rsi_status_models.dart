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
