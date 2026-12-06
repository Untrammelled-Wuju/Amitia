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
