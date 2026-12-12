import '../backend_transport/backend_service_api.dart';
import '../models/observability.dart';

class ObservabilityService {
  const ObservabilityService(this._api);

  final BackendServiceApi _api;

  Future<MyObservabilityOverview> overview() async {
    final value = await _api.get<Map<String, dynamic>>(
      '/api/my/observability/overview',
    );
    if (value == null) throw StateError('运行概览响应无效');
    return MyObservabilityOverview.fromJson(value);
  }

  Future<MyObservabilityPageData<MyObservabilityInteraction>> interactions({
    int page = 1,
    int limit = 20,
    bool includeDeliveries = false,
  }) async {
    final value = await _api.get<Map<String, dynamic>>(
      '/api/my/observability/interactions',
      queryParameters: <String, dynamic>{
        'page': page.toString(),
        'limit': limit.toString(),
        if (includeDeliveries) 'include': 'deliveries',
      },
    );
    if (value == null) throw StateError('交互记录响应无效');
    return MyObservabilityPageData.parse<MyObservabilityInteraction>(
      value,
      MyObservabilityInteraction.fromJson,
    );
  }

  Future<MyObservabilityPageData<MyObservabilityAuditEvent>> audit({
    int page = 1,
    int limit = 20,
  }) async {
    final value = await _api.get<Map<String, dynamic>>(
      '/api/my/observability/audit',
      queryParameters: <String, dynamic>{
        'page': page.toString(),
        'limit': limit.toString(),
      },
    );
    if (value == null) throw StateError('安全审计响应无效');
    return MyObservabilityPageData.parse<MyObservabilityAuditEvent>(
      value,
      MyObservabilityAuditEvent.fromJson,
    );
  }
}
