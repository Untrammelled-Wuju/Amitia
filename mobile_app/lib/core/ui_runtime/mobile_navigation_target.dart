import 'package:flutter/foundation.dart';

/// 后端下发的 UI Host 命令地址。
///
/// 与 Web R09-04 的 HostCommandAddress 对齐：hostClientId/hostSessionId 是目标
/// 宿主会话的身份，缺失字段表示该维度不做约束。
@immutable
class UIHostAddress {
  const UIHostAddress({this.hostClientId = '', this.hostSessionId = ''});

  final String hostClientId;
  final String hostSessionId;

  @override
  bool operator ==(Object other) =>
      other is UIHostAddress &&
      other.hostClientId == hostClientId &&
      other.hostSessionId == hostSessionId;

  @override
  int get hashCode => Object.hash(hostClientId, hostSessionId);
}

UIHostAddress normalizeUIHostAddress(Map<String, dynamic> envelope) =>
    UIHostAddress(
      hostClientId: (envelope['hostClientId'] ?? '').toString().trim(),
      hostSessionId: (envelope['hostSessionId'] ?? '').toString().trim(),
    );

/// 判定命令是否发给本机当前宿主会话。
///
/// 语义与 front/src/ui-runtime/navigationSession.ts 的 isHostCommandForLocal 一致：
/// 只要 envelope 携带了某一维身份，本机就必须存在且完全相等；否则视为其他设备/宿主，
/// 调用方必须忽略且不执行（更不得回执成功）。
bool isUIHostCommandForLocal({
  required UIHostAddress address,
  required UIHostAddress local,
}) {
  if (address.hostClientId.isNotEmpty &&
      (local.hostClientId.isEmpty ||
          address.hostClientId != local.hostClientId)) {
    return false;
  }
  if (address.hostSessionId.isNotEmpty &&
      (local.hostSessionId.isEmpty ||
          address.hostSessionId != local.hostSessionId)) {
    return false;
  }
  return true;
}

enum MobileNavigationOutcome { navigated, ignored, failed }

/// 一次导航尝试的本地留痕，用于证明回执来自目标端真实执行结果。
@immutable
class MobileNavigationJournalEntry {
  const MobileNavigationJournalEntry({
    required this.requestId,
    required this.target,
    required this.fromRoute,
    required this.outcome,
    required this.attemptedAt,
    this.route = '',
    this.revision = 0,
    this.restoredRoute = '',
    this.reason = '',
    this.error = '',
  });

  final String requestId;
  final String target;
  final String fromRoute;
  final MobileNavigationOutcome outcome;
  final DateTime attemptedAt;
  final String route;
  final int revision;
  final String restoredRoute;
  final String reason;
  final String error;
}

/// 进程内导航留痕。仅保存最近 maxEntries 条，供 QA 与线上排障核对。
abstract final class MobileNavigationJournal {
  static const int maxEntries = 100;
  static final List<MobileNavigationJournalEntry> _entries =
      <MobileNavigationJournalEntry>[];

  static List<MobileNavigationJournalEntry> entries() =>
      List<MobileNavigationJournalEntry>.unmodifiable(_entries);

  static void clear() => _entries.clear();

  static void record(MobileNavigationJournalEntry entry) {
    _entries.add(entry);
    if (_entries.length > maxEntries) {
      _entries.removeRange(0, _entries.length - maxEntries);
    }
  }
}
