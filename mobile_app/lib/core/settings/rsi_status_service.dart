import '../backend_transport/backend_service_api.dart';
import 'rsi_status_models.dart';

/// RSI 状态与控制服务。
///
/// 所有方法把后端返回体原样保留（[Map]），错误不吞：由调用方拿到原始 error 文本。
abstract class RsiStatusService {
  Future<RsiStatusSnapshot> fetchStatus();

  Future<Map<String, dynamic>> executeSelfControl({
    required String key,
    required String value,
    String utterance = '',
  });

  Future<Map<String, dynamic>> decideApproval({
    required String id,
    required bool approved,
  });

  Future<Map<String, dynamic>> reflect({String utterance = ''});
}

class HttpRsiStatusService implements RsiStatusService {
  HttpRsiStatusService(this._api);

  final BackendServiceApi _api;

  @override
  Future<RsiStatusSnapshot> fetchStatus() async {
    final response = await _api.get<Map<String, dynamic>>('/api/rsi/status');
    return RsiStatusSnapshot.fromJson(response ?? <String, dynamic>{});
  }

  @override
  Future<Map<String, dynamic>> executeSelfControl({
    required String key,
    required String value,
    String utterance = '',
  }) async {
    final response = await _api.post<Map<String, dynamic>>(
      '/api/rsi/self-control/execute',
      data: <String, dynamic>{
        'key': key,
        'value': value,
        if (utterance.trim().isNotEmpty) 'utterance': utterance.trim(),
      },
    );
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }

  @override
  Future<Map<String, dynamic>> decideApproval({
    required String id,
    required bool approved,
  }) async {
    final response = await _api.post<Map<String, dynamic>>(
      '/api/rsi/approvals/${Uri.encodeComponent(id)}/decision',
      data: <String, dynamic>{'approved': approved},
    );
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }

  @override
  Future<Map<String, dynamic>> reflect({String utterance = ''}) async {
    final response = await _api.post<Map<String, dynamic>>(
      '/api/rsi/reflect',
      data: <String, dynamic>{
        if (utterance.trim().isNotEmpty) 'utterance': utterance.trim(),
      },
    );
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }
}
