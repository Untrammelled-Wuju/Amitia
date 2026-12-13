import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../services/providers.dart';
import 'rsi_status_models.dart';
import 'rsi_status_service.dart';

final rsiStatusProvider =
    AsyncNotifierProvider.autoDispose<RsiStatusController, RsiStatusSnapshot>(
  RsiStatusController.new,
);

/// 普通设置里读取/写入 RSI 状态与控制的控制器。
///
/// 所有写入都走后端 `/api/rsi/self-control/execute`、`/approvals/:id/decision`
/// 与 `/reflect`，成功后重新拉取状态；失败时原样返回后端 error 文本。
class RsiStatusController extends AutoDisposeAsyncNotifier<RsiStatusSnapshot> {
  @override
  Future<RsiStatusSnapshot> build() async {
    final service = ref.watch(rsiStatusServiceProvider);
    return service.fetchStatus();
  }

  Future<void> refresh() async {
    state = const AsyncLoading<RsiStatusSnapshot>();
    state = await AsyncValue.guard(() async {
      final service = ref.read(rsiStatusServiceProvider);
      return service.fetchStatus();
    });
  }

  Future<String?> setSetting(RsiSelfSetting setting, bool value) =>
      _run((service) => service.executeSelfControl(
            key: setting.key,
            value: value ? 'true' : 'false',
            utterance: '移动端设置开关：${setting.key}',
          ));

  Future<String?> decideApproval(String id, bool approved) => _run(
        (service) => service.decideApproval(id: id, approved: approved),
      );

  Future<String?> reflect() =>
      _run((service) => service.reflect(utterance: '移动端手动反思'));

  Future<Map<String, dynamic>> loadBudget() async {
    final service = ref.read(rsiStatusServiceProvider);
    if (service is! RsiBudgetService) {
      throw StateError('当前 RSI 服务不支持预算查询');
    }
    return (service as RsiBudgetService).fetchBudget();
  }

  Future<String?> updateGlobalBudgetLimit(int limit) async {
    String? error;
    try {
      final service = ref.read(rsiStatusServiceProvider);
      if (service is! RsiBudgetService) {
        throw StateError('当前 RSI 服务不支持预算修改');
      }
      final result = await (service as RsiBudgetService).updateGlobalBudgetLimit(limit);
      final rawError = result['error'];
      if (rawError != null && rawError.toString().trim().isNotEmpty) {
        error = rawError.toString();
      }
    } catch (cause, stackTrace) {
      error = '$cause\n$stackTrace';
    }
    await refresh();
    return error;
  }

  Future<RsiHistoryPage> loadHistory({
    String kind = 'cycle',
    int limit = 40,
    int offset = 0,
  }) async {
    final service = ref.read(rsiStatusServiceProvider);
    if (service is! RsiHistoryService) {
      throw StateError('当前 RSI 服务不支持进化历史查询');
    }
    return (service as RsiHistoryService).fetchHistory(
      kind: kind,
      limit: limit,
      offset: offset,
    );
  }

  Future<String?> rollbackTarget(
    String targetId, {
    String reason = '',
    int? expectedRevision,
  }) async {
    String? error;
    try {
      final service = ref.read(rsiStatusServiceProvider);
      if (service is! RsiHistoryService) {
        throw StateError('当前 RSI 服务不支持撤销操作');
      }
      final result = await (service as RsiHistoryService).rollbackTarget(
        targetId: targetId,
        reason: reason,
        expectedRevision: expectedRevision,
      );
      final rawError = result['error'];
      if (rawError != null && rawError.toString().trim().isNotEmpty) {
        error = rawError.toString();
      }
    } catch (cause, stackTrace) {
      error = '$cause\n$stackTrace';
    }
    await refresh();
    return error;
  }

  Future<String?> _run(
    Future<Map<String, dynamic>> Function(RsiStatusService service) action,
  ) async {
    String? error;
    try {
      final result = await action(ref.read(rsiStatusServiceProvider));
      final rawError = result['error'];
      if (rawError != null && rawError.toString().trim().isNotEmpty) {
        error = rawError.toString();
      }
    } catch (cause, stackTrace) {
      error = '$cause\n$stackTrace';
    }
    await refresh();
    return error;
  }
}

/// 聊天侧进化任务托盘的数据快照：状态 + 任务卡片。
///
/// 任务来自服务端 `/api/rsi/campaigns`，页面离开后重进会重新拉取，
/// 因此不依赖 Flutter 前台存活。
@immutable
class RsiTasksSnapshot {
  const RsiTasksSnapshot({
    required this.status,
    required this.campaigns,
    required this.tasks,
  });

  final RsiStatusSnapshot status;
  final List<RsiCampaignRecord> campaigns;
  final List<RsiTaskCardModel> tasks;

  static const int maxVisibleTasks = 12;
}

final rsiTasksProvider =
    AsyncNotifierProvider.autoDispose<RsiTasksController, RsiTasksSnapshot>(
      RsiTasksController.new,
    );

/// 读取 `/api/rsi/status` 与 `/api/rsi/campaigns`，并执行暂停/恢复/取消/重试。
class RsiTasksController extends AutoDisposeAsyncNotifier<RsiTasksSnapshot> {
  @override
  Future<RsiTasksSnapshot> build() async {
    final service = ref.watch(rsiStatusServiceProvider);
    return _load(service);
  }

  Future<RsiTasksSnapshot> _load(RsiStatusService service) async {
    final results = await Future.wait(<Future<Object>>[
      service.fetchStatus(),
      service.fetchCampaigns(limit: 100, offset: 0),
    ]);
    final status = results[0] as RsiStatusSnapshot;
    final page = results[1] as RsiCampaignPage;
    return RsiTasksSnapshot(
      status: status,
      campaigns: page.campaigns,
      tasks: _visibleTasks(page.campaigns),
    );
  }

  List<RsiTaskCardModel> _visibleTasks(List<RsiCampaignRecord> campaigns) {
    final visible = campaigns
        .where((campaign) => !RsiTaskCardModel.isHiddenForTray(campaign))
        .toList(growable: false)
      ..sort(
        (left, right) =>
            right.updatedAt.compareTo(left.updatedAt),
      );
    return visible
        .map(RsiTaskCardModel.fromCampaign)
        .whereType<RsiTaskCardModel>()
        .take(RsiTasksSnapshot.maxVisibleTasks)
        .toList(growable: false);
  }

  Future<void> refresh() async {
    state = const AsyncLoading<RsiTasksSnapshot>();
    state = await AsyncValue.guard(() async {
      final service = ref.read(rsiStatusServiceProvider);
      return _load(service);
    });
  }

  /// 返回原始错误文本；成功返回 null。
  Future<String?> controlCampaign(String campaignId, String action) async {
    String? error;
    try {
      await ref
          .read(rsiStatusServiceProvider)
          .controlCampaign(campaignId: campaignId, action: action);
    } catch (cause, stackTrace) {
      error = '$cause\n$stackTrace';
    }
    await refresh();
    return error;
  }

  Future<String?> decideApproval(String id, bool approved) async {
    String? error;
    try {
      final result = await ref
          .read(rsiStatusServiceProvider)
          .decideApproval(id: id, approved: approved);
      final rawError = result['error'];
      if (rawError != null && rawError.toString().trim().isNotEmpty) {
        error = rawError.toString();
      }
    } catch (cause, stackTrace) {
      error = '$cause\n$stackTrace';
    }
    await refresh();
    return error;
  }
}
