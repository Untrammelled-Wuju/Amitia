import 'dart:convert';

import 'package:crypto/crypto.dart';

enum MobileAppLifecycle { foreground, inactive, background, terminated }

enum DeviceBackgroundLimit {
  none,
  dataSyncRestricted,
  batteryOptimized,
  keepAliveInactive,
}

enum AgentTaskHorizon { uiBound, longRunning }

enum TaskPlacement { local, remote, suspended }

enum RemoteTransferState { notRequested, accepted, rejected, unknown }

class DeviceBackgroundFacts {
  const DeviceBackgroundFacts({
    required this.keepAliveActive,
    required this.batteryUnrestricted,
    required this.backgroundDataRestriction,
  });

  factory DeviceBackgroundFacts.fromStatus({
    required bool enabled,
    required bool active,
    required bool batteryUnrestricted,
    required String backgroundDataRestriction,
  }) {
    return DeviceBackgroundFacts(
      keepAliveActive: enabled && active,
      batteryUnrestricted: batteryUnrestricted,
      backgroundDataRestriction: backgroundDataRestriction.trim().toLowerCase(),
    );
  }

  final bool keepAliveActive;
  final bool batteryUnrestricted;
  final String backgroundDataRestriction;

  bool get dataUnrestricted => backgroundDataRestriction == 'unrestricted';

  bool get allowsLocalBackground =>
      keepAliveActive && batteryUnrestricted && dataUnrestricted;

  DeviceBackgroundLimit get limit {
    if (!keepAliveActive) return DeviceBackgroundLimit.keepAliveInactive;
    if (!batteryUnrestricted) return DeviceBackgroundLimit.batteryOptimized;
    if (!dataUnrestricted) return DeviceBackgroundLimit.dataSyncRestricted;
    return DeviceBackgroundLimit.none;
  }
}

class RemoteCoordinatorGrant {
  const RemoteCoordinatorGrant({
    required this.coordinatorId,
    required this.ownerScope,
    required this.expiresAt,
    required this.backgroundTasksAllowed,
  });

  final String coordinatorId;
  final String ownerScope;
  final DateTime expiresAt;
  final bool backgroundTasksAllowed;

  bool authorizedAt(DateTime now) {
    return coordinatorId.trim().isNotEmpty &&
        ownerScope.trim().isNotEmpty &&
        backgroundTasksAllowed &&
        expiresAt.toUtc().isAfter(now.toUtc());
  }
}

class AgentTaskRequest {
  const AgentTaskRequest({
    required this.taskId,
    required this.horizon,
    required this.checkpointId,
    this.remoteTargetId,
  });

  final String taskId;
  final AgentTaskHorizon horizon;
  final String checkpointId;
  final String? remoteTargetId;

  bool get hasCheckpoint => checkpointId.trim().isNotEmpty;
  String get target => (remoteTargetId ?? '').trim();
}

class TransferReceipt {
  const TransferReceipt({
    required this.taskId,
    required this.coordinatorId,
    required this.transferId,
    required this.checkpointId,
    required this.accepted,
    required this.digest,
  });

  final String taskId;
  final String coordinatorId;
  final String transferId;
  final String checkpointId;
  final bool accepted;
  final String digest;

  static String computeDigest({
    required String taskId,
    required String coordinatorId,
    required String transferId,
    required String checkpointId,
    required bool accepted,
  }) {
    final payload = [taskId, coordinatorId, transferId, checkpointId, accepted ? '1' : '0'].join('|');
    return sha256.convert(utf8.encode(payload)).toString();
  }

  bool get digestValid =>
      digest ==
      computeDigest(
        taskId: taskId,
        coordinatorId: coordinatorId,
        transferId: transferId,
        checkpointId: checkpointId,
        accepted: accepted,
      );
}

class RemoteVerification {
  const RemoteVerification({required this.verified, required this.digest});

  final bool verified;
  final String digest;
}

class PlacementDecision {
  const PlacementDecision({
    required this.taskId,
    required this.checkpointId,
    required this.placement,
    required this.workerRunning,
    required this.resumable,
    required this.reason,
    required this.limit,
    this.remoteTargetId,
    this.transfer = RemoteTransferState.notRequested,
  });

  final String taskId;
  final String checkpointId;
  final TaskPlacement placement;
  final bool workerRunning;
  final bool resumable;
  final String reason;
  final DeviceBackgroundLimit limit;
  final String? remoteTargetId;
  final RemoteTransferState transfer;

  bool get claimsRunning => workerRunning;

  bool get honestRunning => !workerRunning || placement == TaskPlacement.local;

  String describe() {
    switch (placement) {
      case TaskPlacement.local:
        return 'local worker running from checkpoint $checkpointId';
      case TaskPlacement.remote:
        return 'remote handoff authorized to ${remoteTargetId ?? 'none'}, receipt pending';
      case TaskPlacement.suspended:
        return 'suspended without running worker, resumable from checkpoint $checkpointId';
    }
  }
}

class SurfaceRetention {
  const SurfaceRetention({
    required this.pageId,
    required this.retained,
    required this.reason,
    required this.verified,
  });

  final String pageId;
  final bool retained;
  final String reason;
  final bool verified;
}

class MobileBackgroundPolicy {
  const MobileBackgroundPolicy._();

  static PlacementDecision decide({
    required MobileAppLifecycle lifecycle,
    required DeviceBackgroundFacts facts,
    required AgentTaskRequest task,
    RemoteCoordinatorGrant? grant,
    bool remoteReachable = false,
    DateTime? now,
  }) {
    if (task.taskId.trim().isEmpty) {
      throw ArgumentError.value(task.taskId, 'taskId', 'task id is required');
    }
    if (!task.hasCheckpoint) {
      throw StateError('task ${task.taskId} has no checkpoint and cannot be resumed');
    }
    final timestamp = (now ?? DateTime.now()).toUtc();
    final target = task.target;
    final authorized = grant?.authorizedAt(timestamp) ?? false;
    final remoteReady = authorized && target.isNotEmpty && remoteReachable;

    PlacementDecision local(String reason) => PlacementDecision(
      taskId: task.taskId,
      checkpointId: task.checkpointId,
      placement: TaskPlacement.local,
      workerRunning: true,
      resumable: true,
      reason: reason,
      limit: facts.limit,
      remoteTargetId: target.isEmpty ? null : target,
    );

    PlacementDecision remote(String reason) => PlacementDecision(
      taskId: task.taskId,
      checkpointId: task.checkpointId,
      placement: TaskPlacement.remote,
      workerRunning: false,
      resumable: true,
      reason: reason,
      limit: facts.limit,
      remoteTargetId: target,
    );

    PlacementDecision suspended(String reason, RemoteTransferState transfer) => PlacementDecision(
      taskId: task.taskId,
      checkpointId: task.checkpointId,
      placement: TaskPlacement.suspended,
      workerRunning: false,
      resumable: true,
      reason: reason,
      limit: facts.limit,
      remoteTargetId: target.isEmpty ? null : target,
      transfer: transfer,
    );

    if (task.horizon == AgentTaskHorizon.longRunning && remoteReady) {
      return remote('remote_delegated');
    }
    final foreground =
        lifecycle == MobileAppLifecycle.foreground || lifecycle == MobileAppLifecycle.inactive;
    if (foreground) return local('foreground_local');

    if (lifecycle == MobileAppLifecycle.terminated) {
      return suspended('process_terminated', RemoteTransferState.notRequested);
    }
    if (task.horizon == AgentTaskHorizon.uiBound) {
      return suspended('ui_bound_surface_inactive', RemoteTransferState.notRequested);
    }
    if (facts.allowsLocalBackground) return local('background_keep_alive_local');
    if (!facts.dataUnrestricted) {
      return suspended('background_data_restricted', RemoteTransferState.rejected);
    }

    if (grant == null) return suspended('remote_not_configured', RemoteTransferState.rejected);
    if (!authorized) return suspended('remote_not_authorized', RemoteTransferState.rejected);
    if (target.isEmpty) return suspended('remote_target_missing', RemoteTransferState.rejected);
    if (!remoteReachable) return suspended('remote_target_offline', RemoteTransferState.rejected);
    return suspended('background_policy_unresolved', RemoteTransferState.unknown);
  }

  static RemoteVerification verifyTransfer({
    required PlacementDecision decision,
    required TransferReceipt receipt,
  }) {
    if (decision.placement != TaskPlacement.remote) {
      throw StateError(
        'task ${decision.taskId} is not placed on a remote coordinator: '
        '${decision.placement.name}/${decision.reason}',
      );
    }
    final target = decision.remoteTargetId ?? '';
    if (target.isEmpty || target != receipt.coordinatorId) {
      throw StateError(
        'receipt coordinator ${receipt.coordinatorId} does not match ${target.isEmpty ? 'none' : target}',
      );
    }
    if (receipt.taskId != decision.taskId) {
      throw StateError('receipt task ${receipt.taskId} does not match ${decision.taskId}');
    }
    if (receipt.checkpointId != decision.checkpointId) {
      throw StateError(
        'receipt checkpoint ${receipt.checkpointId} does not match ${decision.checkpointId}',
      );
    }
    if (!receipt.accepted) {
      throw StateError('remote coordinator rejected task ${receipt.taskId} with ${receipt.transferId}');
    }
    if (!receipt.digestValid) {
      throw StateError(
        'receipt digest ${receipt.digest} does not match task ${receipt.taskId}',
      );
    }
    return RemoteVerification(verified: true, digest: receipt.digest);
  }

  static SurfaceRetention retainFallbackSurface({
    required String pageId,
    required bool dynamicSchemaValid,
    required bool componentCrashed,
    required bool oldPageMounted,
    required bool fallbackRendered,
  }) {
    if (pageId.trim().isEmpty) {
      throw ArgumentError.value(pageId, 'pageId', 'page id is required');
    }
    if (!oldPageMounted) {
      throw StateError('page ${pageId.trim()} fallback dropped the old page');
    }
    if (!dynamicSchemaValid && !fallbackRendered) {
      throw StateError('page ${pageId.trim()} has no usable surface for an invalid schema');
    }
    return SurfaceRetention(
      pageId: pageId.trim(),
      retained: true,
      reason: componentCrashed
          ? 'component_crashed'
          : dynamicSchemaValid
          ? 'none'
          : 'invalid_schema',
      verified: false,
    );
  }
}
