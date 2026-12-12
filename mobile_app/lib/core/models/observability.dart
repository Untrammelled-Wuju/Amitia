class MyObservabilitySummary {
  const MyObservabilitySummary({
    required this.activeInteractions,
    required this.queuedTasks,
    required this.interactions,
    required this.deliveries,
  });

  final int activeInteractions;
  final int queuedTasks;
  final int interactions;
  final int deliveries;

  factory MyObservabilitySummary.fromJson(Map<String, dynamic> value) {
    return MyObservabilitySummary(
      activeInteractions: _intValue(value['activeInteractions']),
      queuedTasks: _intValue(value['queuedTasks']),
      interactions: _intValue(value['interactions']),
      deliveries: _intValue(value['deliveries']),
    );
  }
}

class MyObservabilityQueue {
  const MyObservabilityQueue({
    required this.name,
    required this.priority,
    required this.depth,
    required this.oldestAgeMs,
    required this.status,
  });

  final String name;
  final String priority;
  final int depth;
  final int oldestAgeMs;
  final String status;

  factory MyObservabilityQueue.fromJson(Map<String, dynamic> value) {
    return MyObservabilityQueue(
      name: (value['name'] ?? '').toString(),
      priority: (value['priority'] ?? '').toString(),
      depth: _intValue(value['depth']),
      oldestAgeMs: _intValue(value['oldestAgeMs']),
      status: (value['status'] ?? '').toString(),
    );
  }
}

class MyObservabilityOverview {
  const MyObservabilityOverview({
    required this.generatedAt,
    required this.degraded,
    required this.spaceId,
    required this.summary,
    required this.queues,
  });

  final String generatedAt;
  final bool degraded;
  final String spaceId;
  final MyObservabilitySummary summary;
  final List<MyObservabilityQueue> queues;

  factory MyObservabilityOverview.fromJson(Map<String, dynamic> value) {
    final summary = value['summary'];
    if (summary is! Map) throw const FormatException('运行概览汇总无效');
    final queues = value['queues'];
    return MyObservabilityOverview(
      generatedAt: (value['meta'] is Map
              ? ((value['meta'] as Map)['generatedAt'] ?? '')
              : '')
          .toString(),
      degraded: value['meta'] is Map && (value['meta'] as Map)['degraded'] == true,
      spaceId: (value['meta'] is Map
              ? ((value['meta'] as Map)['spaceId'] ?? '')
              : '')
          .toString(),
      summary: MyObservabilitySummary.fromJson(
        Map<String, dynamic>.from(summary),
      ),
      queues: queues is List
          ? queues
              .whereType<Map>()
              .map((row) => MyObservabilityQueue.fromJson(
                    Map<String, dynamic>.from(row),
                  ))
              .toList(growable: false)
          : const <MyObservabilityQueue>[],
    );
  }
}

class MyObservabilityInteraction {
  const MyObservabilityInteraction({
    required this.id,
    required this.status,
    required this.priority,
    required this.path,
    required this.stateVersion,
    required this.updatedAt,
    this.cancelReason = '',
    this.deadlineAt = '',
    this.createdAt = '',
  });

  final String id;
  final String status;
  final int priority;
  final String path;
  final int stateVersion;
  final String cancelReason;
  final String deadlineAt;
  final String createdAt;
  final String updatedAt;

  factory MyObservabilityInteraction.fromJson(Map<String, dynamic> value) {
    return MyObservabilityInteraction(
      id: (value['id'] ?? '').toString(),
      status: (value['status'] ?? '').toString(),
      priority: _intValue(value['priority']),
      path: (value['path'] ?? '').toString(),
      stateVersion: _intValue(value['stateVersion']),
      cancelReason: (value['cancelReason'] ?? '').toString(),
      deadlineAt: (value['deadlineAt'] ?? '').toString(),
      createdAt: (value['createdAt'] ?? '').toString(),
      updatedAt: (value['updatedAt'] ?? '').toString(),
    );
  }
}

class MyObservabilityDelivery {
  const MyObservabilityDelivery({
    required this.channel,
    required this.leaseState,
    required this.deliveryState,
    required this.attempt,
    required this.updatedAt,
    this.interactionId = '',
  });

  final String channel;
  final String leaseState;
  final String deliveryState;
  final int attempt;
  final String interactionId;
  final String updatedAt;

  factory MyObservabilityDelivery.fromJson(Map<String, dynamic> value) {
    return MyObservabilityDelivery(
      channel: (value['channel'] ?? '').toString(),
      leaseState: (value['leaseState'] ?? '').toString(),
      deliveryState: (value['deliveryState'] ?? '').toString(),
      attempt: _intValue(value['attempt']),
      interactionId: (value['interactionId'] ?? '').toString(),
      updatedAt: (value['updatedAt'] ?? '').toString(),
    );
  }
}

class MyObservabilityAuditEvent {
  const MyObservabilityAuditEvent({
    required this.id,
    required this.eventType,
    required this.severity,
    required this.outcome,
    required this.occurredAt,
    this.principalType = '',
    this.reasonCode = '',
  });

  final String id;
  final String eventType;
  final String severity;
  final String outcome;
  final String principalType;
  final String reasonCode;
  final String occurredAt;

  factory MyObservabilityAuditEvent.fromJson(Map<String, dynamic> value) {
    return MyObservabilityAuditEvent(
      id: (value['id'] ?? '').toString(),
      eventType: (value['eventType'] ?? '').toString(),
      severity: (value['severity'] ?? '').toString(),
      outcome: (value['outcome'] ?? '').toString(),
      principalType: (value['principalType'] ?? '').toString(),
      reasonCode: (value['reasonCode'] ?? '').toString(),
      occurredAt: (value['occurredAt'] ?? '').toString(),
    );
  }
}

class MyObservabilityPageData<T> {
  const MyObservabilityPageData({
    required this.items,
    required this.page,
    required this.limit,
    required this.total,
    required this.hasMore,
  });

  final List<T> items;
  final int page;
  final int limit;
  final int total;
  final bool hasMore;

  static MyObservabilityPageData<R> parse<R>(
    Map<String, dynamic> value,
    R Function(Map<String, dynamic>) fromJson,
  ) {
    final rawItems = value['items'];
    if (rawItems is! List) throw const FormatException('运行状态明细分页无效');
    return MyObservabilityPageData<R>(
      items: rawItems
          .whereType<Map>()
          .map((row) => fromJson(Map<String, dynamic>.from(row)))
          .toList(growable: false),
      page: _intValue(value['page']),
      limit: _intValue(value['limit']),
      total: _intValue(value['total']),
      hasMore: value['hasMore'] == true,
    );
  }
}

int _intValue(dynamic value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  return int.tryParse(value?.toString() ?? '') ?? 0;
}
