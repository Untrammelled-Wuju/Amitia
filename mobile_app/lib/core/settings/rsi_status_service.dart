import 'package:flutter/foundation.dart';

import '../backend_transport/backend_service_api.dart';
import 'rsi_status_models.dart';

/// `/api/rsi/campaigns` 分页结果。
@immutable
class RsiCampaignPage {
  const RsiCampaignPage({
    required this.campaigns,
    required this.total,
    required this.limit,
    required this.offset,
  });

  final List<RsiCampaignRecord> campaigns;
  final int total;
  final int limit;
  final int offset;

  static RsiCampaignPage fromJson(Map<String, dynamic> json) {
    final raw = json['campaigns'];
    return RsiCampaignPage(
      campaigns: raw is List
          ? raw
                .whereType<Map>()
                .map(
                  (item) => RsiCampaignRecord.fromJson(
                    Map<String, dynamic>.from(item),
                  ),
                )
                .toList(growable: false)
          : const <RsiCampaignRecord>[],
      total: _readInt(json['total']),
      limit: _readInt(json['limit']),
      offset: _readInt(json['offset']),
    );
  }

  static int _readInt(Object? value) {
    if (value is int) return value;
    if (value is num) return value.toInt();
    return int.tryParse(value?.toString() ?? '') ?? 0;
  }
}

/// RSI 状态与控制服务。
///
/// 所有方法把后端返回体原样保留，错误不吞：由调用方拿到原始 error 文本。
abstract class RsiStatusService {
  Future<RsiStatusSnapshot> fetchStatus();

  Future<RsiCampaignPage> fetchCampaigns({int limit = 100, int offset = 0});

  Future<RsiCampaignRecord> controlCampaign({
    required String campaignId,
    required String action,
  });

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

abstract class RsiBudgetService {
  Future<Map<String, dynamic>> fetchBudget();

  Future<Map<String, dynamic>> updateGlobalBudgetLimit(int limit);
}

abstract class RsiHistoryService {
  Future<RsiHistoryPage> fetchHistory({
    required String kind,
    int limit = 40,
    int offset = 0,
  });

  Future<Map<String, dynamic>> rollbackTarget({
    required String targetId,
    String reason = '',
    int? expectedRevision,
  });
}

class HttpRsiStatusService
    implements RsiStatusService, RsiBudgetService, RsiHistoryService {
  HttpRsiStatusService(this._api);

  final BackendServiceApi _api;

  @override
  Future<RsiStatusSnapshot> fetchStatus() async {
    final response = await _api.get<Map<String, dynamic>>('/api/rsi/status');
    return RsiStatusSnapshot.fromJson(response ?? <String, dynamic>{});
  }

  @override
  Future<RsiCampaignPage> fetchCampaigns({int limit = 100, int offset = 0}) async {
    final response = await _api.get<Map<String, dynamic>>(
      '/api/rsi/campaigns',
      queryParameters: <String, dynamic>{'limit': limit, 'offset': offset},
    );
    return RsiCampaignPage.fromJson(response ?? <String, dynamic>{});
  }

  @override
  Future<RsiCampaignRecord> controlCampaign({
    required String campaignId,
    required String action,
  }) async {
    final response = await _api.post<Map<String, dynamic>>(
      '/api/rsi/campaigns/control',
      data: <String, dynamic>{'campaignId': campaignId, 'action': action},
    );
    final payload = response ?? <String, dynamic>{};
    final campaign = payload['campaign'];
    if (campaign is Map) {
      return RsiCampaignRecord.fromJson(Map<String, dynamic>.from(campaign));
    }
    throw StateError(
      'rsi campaign control 响应缺少 campaign：${payload.toString()}',
    );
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

  @override
  Future<Map<String, dynamic>> fetchBudget() async {
    final response = await _api.get<Map<String, dynamic>>('/api/rsi/budget');
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }

  @override
  Future<Map<String, dynamic>> updateGlobalBudgetLimit(int limit) async {
    final response = await _api.put<Map<String, dynamic>>(
      '/api/rsi/budget',
      data: <String, dynamic>{'limit': limit},
    );
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }

  @override
  Future<RsiHistoryPage> fetchHistory({
    required String kind,
    int limit = 40,
    int offset = 0,
  }) async {
    final response = await _api.get<Map<String, dynamic>>(
      '/api/rsi/history',
      queryParameters: <String, dynamic>{
        'kind': kind,
        'limit': limit,
        'offset': offset,
      },
    );
    return RsiHistoryPage.fromJson(response ?? <String, dynamic>{});
  }

  @override
  Future<Map<String, dynamic>> rollbackTarget({
    required String targetId,
    String reason = '',
    int? expectedRevision,
  }) async {
    final data = <String, dynamic>{'targetId': targetId};
    final trimmedReason = reason.trim();
    if (trimmedReason.isNotEmpty) {
      data['reason'] = trimmedReason;
    }
    final revision = expectedRevision;
    if (revision != null) {
      data['expectedRevision'] = revision;
    }
    final response = await _api.post<Map<String, dynamic>>(
      '/api/rsi/rollback',
      data: data,
    );
    return Map<String, dynamic>.from(response ?? <String, dynamic>{});
  }
}
