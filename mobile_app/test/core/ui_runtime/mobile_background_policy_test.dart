import 'package:amitia_app/core/ui_runtime/mobile_background_policy.dart';
import 'package:flutter_test/flutter_test.dart';

const _unrestricted = DeviceBackgroundFacts(
  keepAliveActive: true,
  batteryUnrestricted: true,
  backgroundDataRestriction: 'unrestricted',
);

const _noKeepAlive = DeviceBackgroundFacts(
  keepAliveActive: false,
  batteryUnrestricted: true,
  backgroundDataRestriction: 'unrestricted',
);

const _limited = DeviceBackgroundFacts(
  keepAliveActive: false,
  batteryUnrestricted: false,
  backgroundDataRestriction: 'restricted',
);

AgentTaskRequest _task({
  AgentTaskHorizon horizon = AgentTaskHorizon.longRunning,
  String checkpoint = 'ckpt-7',
  String? target = 'coordinator-a',
  String id = 'task-1',
}) {
  return AgentTaskRequest(
    taskId: id,
    horizon: horizon,
    checkpointId: checkpoint,
    remoteTargetId: target,
  );
}

RemoteCoordinatorGrant _grant({DateTime? expiresAt, bool allowed = true}) {
  return RemoteCoordinatorGrant(
    coordinatorId: 'coordinator-a',
    ownerScope: 'scope-1',
    expiresAt: expiresAt ?? DateTime.utc(2030, 1, 1),
    backgroundTasksAllowed: allowed,
  );
}

TransferReceipt _receipt({
  String taskId = 'task-1',
  String coordinatorId = 'coordinator-a',
  String checkpointId = 'ckpt-7',
  bool accepted = true,
  String? digest,
}) {
  return TransferReceipt(
    taskId: taskId,
    coordinatorId: coordinatorId,
    transferId: 'transfer-9',
    checkpointId: checkpointId,
    accepted: accepted,
    digest:
        digest ??
        TransferReceipt.computeDigest(
          taskId: taskId,
          coordinatorId: coordinatorId,
          transferId: 'transfer-9',
          checkpointId: checkpointId,
          accepted: accepted,
        ),
  );
}

void main() {
  test('foreground long task without a grant stays local with a running worker', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.foreground,
      facts: _limited,
      task: _task(),
    );
    expect(decision.placement, TaskPlacement.local);
    expect(decision.workerRunning, isTrue);
    expect(decision.reason, 'foreground_local');
  });

  test('foreground long task with a grant hands off to the coordinator', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.foreground,
      facts: _unrestricted,
      task: _task(),
      grant: _grant(),
      remoteReachable: true,
    );
    expect(decision.placement, TaskPlacement.remote);
    expect(decision.workerRunning, isFalse);
    expect(decision.reason, 'remote_delegated');
  });

  test('background without keep alive suspends instead of claiming a worker', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.workerRunning, isFalse);
    expect(decision.resumable, isTrue);
    expect(decision.checkpointId, 'ckpt-7');
    expect(decision.transfer, RemoteTransferState.rejected);
    expect(decision.describe(), isNot(contains('local worker running')));
  });

  test('active keep alive allows local background execution', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _unrestricted,
      task: _task(),
    );
    expect(decision.placement, TaskPlacement.local);
    expect(decision.workerRunning, isTrue);
    expect(decision.reason, 'background_keep_alive_local');
  });

  test('authorized reachable grant moves a background task to the coordinator', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
      grant: _grant(),
      remoteReachable: true,
    );
    expect(decision.placement, TaskPlacement.remote);
    expect(decision.workerRunning, isFalse);
    expect(decision.transfer, RemoteTransferState.notRequested);
    expect(decision.describe(), contains('receipt pending'));
  });

  test('expired grant suspends and records a rejected transfer', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _noKeepAlive,
      task: _task(),
      grant: _grant(expiresAt: DateTime.utc(2020, 1, 1)),
      remoteReachable: true,
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.reason, 'remote_not_authorized');
    expect(decision.transfer, RemoteTransferState.rejected);
    expect(decision.workerRunning, isFalse);
  });

  test('offline coordinator never counts as a transfer', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _noKeepAlive,
      task: _task(),
      grant: _grant(),
      remoteReachable: false,
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.reason, 'remote_target_offline');
    expect(decision.transfer, isNot(RemoteTransferState.accepted));
  });

  test('background data restriction blocks local execution', () {
    const facts = DeviceBackgroundFacts(
      keepAliveActive: true,
      batteryUnrestricted: true,
      backgroundDataRestriction: 'restricted',
    );
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: facts,
      task: _task(),
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.reason, 'background_data_restricted');
    expect(decision.limit, DeviceBackgroundLimit.dataSyncRestricted);
  });

  test('ui bound task never transfers after the page leaves', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(horizon: AgentTaskHorizon.uiBound),
      grant: _grant(),
      remoteReachable: true,
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.reason, 'ui_bound_surface_inactive');
  });

  test('terminated process reports suspended with a checkpoint', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.terminated,
      facts: _unrestricted,
      task: _task(),
    );
    expect(decision.placement, TaskPlacement.suspended);
    expect(decision.workerRunning, isFalse);
    expect(decision.reason, 'process_terminated');
    expect(decision.resumable, isTrue);
  });

  test('missing checkpoint is rejected before any routing', () {
    expect(
      () => MobileBackgroundPolicy.decide(
        lifecycle: MobileAppLifecycle.foreground,
        facts: _unrestricted,
        task: _task(checkpoint: '  '),
      ),
      throwsA(isA<StateError>()),
    );
  });

  test('empty task id is rejected', () {
    expect(
      () => MobileBackgroundPolicy.decide(
        lifecycle: MobileAppLifecycle.foreground,
        facts: _unrestricted,
        task: _task(id: ''),
      ),
      throwsA(isA<ArgumentError>()),
    );
  });

  test('accepted receipt with matching digest verifies the transfer', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
      grant: _grant(),
      remoteReachable: true,
    );
    final verification = MobileBackgroundPolicy.verifyTransfer(
      decision: decision,
      receipt: _receipt(),
    );
    expect(verification.verified, isTrue);
    expect(verification.digest.length, 64);
  });

  test('a suspended decision cannot be verified by a receipt', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
      grant: _grant(),
      remoteReachable: false,
    );
    expect(
      () => MobileBackgroundPolicy.verifyTransfer(
        decision: decision,
        receipt: _receipt(),
      ),
      throwsA(isA<StateError>()),
    );
  });

  test('rejected receipt keeps the original error text', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
      grant: _grant(),
      remoteReachable: true,
    );
    expect(
      () => MobileBackgroundPolicy.verifyTransfer(
        decision: decision,
        receipt: _receipt(accepted: false),
      ),
      throwsA(
        isA<StateError>().having(
          (error) => error.message,
          'message',
          contains('rejected task task-1 with transfer-9'),
        ),
      ),
    );
  });

  test('digest mismatch and wrong coordinator are rejected', () {
    final decision = MobileBackgroundPolicy.decide(
      lifecycle: MobileAppLifecycle.background,
      facts: _limited,
      task: _task(),
      grant: _grant(),
      remoteReachable: true,
    );
    expect(
      () => MobileBackgroundPolicy.verifyTransfer(
        decision: decision,
        receipt: _receipt(digest: List.filled(64, '0').join()),
      ),
      throwsA(isA<StateError>()),
    );
    expect(
      () => MobileBackgroundPolicy.verifyTransfer(
        decision: decision,
        receipt: _receipt(coordinatorId: 'coordinator-b'),
      ),
      throwsA(isA<StateError>()),
    );
  });

  test('invalid schema keeps the old page and never reports verified', () {
    final retention = MobileBackgroundPolicy.retainFallbackSurface(
      pageId: 'page-3',
      dynamicSchemaValid: false,
      componentCrashed: false,
      oldPageMounted: true,
      fallbackRendered: true,
    );
    expect(retention.retained, isTrue);
    expect(retention.reason, 'invalid_schema');
    expect(retention.verified, isFalse);
  });

  test('crashed component keeps the old page without verification', () {
    final retention = MobileBackgroundPolicy.retainFallbackSurface(
      pageId: 'page-4',
      dynamicSchemaValid: true,
      componentCrashed: true,
      oldPageMounted: true,
      fallbackRendered: false,
    );
    expect(retention.reason, 'component_crashed');
    expect(retention.verified, isFalse);
  });

  test('dropping the old page is refused', () {
    expect(
      () => MobileBackgroundPolicy.retainFallbackSurface(
        pageId: 'page-5',
        dynamicSchemaValid: false,
        componentCrashed: true,
        oldPageMounted: false,
        fallbackRendered: false,
      ),
      throwsA(isA<StateError>()),
    );
  });

  test('keep alive status maps to device facts', () {
    final facts = DeviceBackgroundFacts.fromStatus(
      enabled: true,
      active: true,
      batteryUnrestricted: false,
      backgroundDataRestriction: 'UNRESTRICTED',
    );
    expect(facts.keepAliveActive, isTrue);
    expect(facts.dataUnrestricted, isTrue);
    expect(facts.allowsLocalBackground, isFalse);
    expect(facts.limit, DeviceBackgroundLimit.batteryOptimized);
  });
}
