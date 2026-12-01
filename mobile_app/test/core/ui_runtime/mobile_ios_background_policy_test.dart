import 'package:amitia_app/core/ui_runtime/mobile_ios_background_policy.dart';
import 'package:flutter_test/flutter_test.dart';

IosBackgroundRequest _request({
  IosBackgroundTaskKind kind = IosBackgroundTaskKind.agentTask,
  IosBackgroundMode mode = IosBackgroundMode.none,
  int seconds = 10,
  bool continuous = false,
  bool network = false,
}) => IosBackgroundRequest(
  kind: kind,
  mode: mode,
  estimatedSeconds: seconds,
  requiresContinuous: continuous,
  requiresNetwork: network,
);

void main() {
  test('no background mode is denied and points at remote', () {
    final verdict = MobileIosBackgroundPolicy.decide(_request());
    expect(verdict.allowed, isFalse);
    expect(verdict.code, 'ios_background_denied');
    expect(verdict.remoteRecommended, isTrue);
    expect(verdict.message, contains('远程统筹'));
  });

  test('continuous execution is always denied on iOS', () {
    final verdict = MobileIosBackgroundPolicy.decide(_request(mode: IosBackgroundMode.fetch, continuous: true));
    expect(verdict.allowed, isFalse);
    expect(verdict.code, 'ios_continuous_denied');
    expect(verdict.earliestBeginSeconds, 900);
  });

  test('app refresh allows a thirty second window', () {
    final verdict = MobileIosBackgroundPolicy.decide(
      _request(kind: IosBackgroundTaskKind.appRefresh, mode: IosBackgroundMode.fetch, seconds: 30),
    );
    expect(verdict.allowed, isTrue);
    expect(verdict.code, 'ios_fetch_allowed');
    expect(verdict.maxWindowSeconds, 30);
    expect(verdict.requiresScheduler, isTrue);
  });

  test('app refresh over thirty seconds is refused', () {
    final verdict = MobileIosBackgroundPolicy.decide(
      _request(kind: IosBackgroundTaskKind.appRefresh, mode: IosBackgroundMode.fetch, seconds: 31),
    );
    expect(verdict.allowed, isFalse);
    expect(verdict.code, 'ios_fetch_window_exceeded');
    expect(verdict.remoteRecommended, isTrue);
  });

  test('processing allows five minutes and refuses beyond', () {
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.processing, mode: IosBackgroundMode.processing, seconds: 300),
      ).allowed,
      isTrue,
    );
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.processing, mode: IosBackgroundMode.processing, seconds: 301),
      ).code,
      'ios_processing_window_exceeded',
    );
  });

  test('audio mode only serves media playback', () {
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.mediaPlayback, mode: IosBackgroundMode.audio),
      ).code,
      'ios_audio_allowed',
    );
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.agentTask, mode: IosBackgroundMode.audio),
      ).code,
      'ios_audio_mode_mismatch',
    );
  });

  test('location mode only serves location updates', () {
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.locationUpdates, mode: IosBackgroundMode.location),
      ).code,
      'ios_location_allowed',
    );
    expect(
      MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.appRefresh, mode: IosBackgroundMode.location),
      ).code,
      'ios_location_mode_mismatch',
    );
  });

  test('negative duration is rejected', () {
    expect(() => MobileIosBackgroundPolicy.decide(_request(seconds: -1)), throwsA(isA<ArgumentError>()));
    expect(
      () => MobileIosBackgroundPolicy.decideAgentTask(estimatedSeconds: -1, remoteAvailable: true),
      throwsA(isA<ArgumentError>()),
    );
  });

  test('agent task without remote is suspended with a clear message', () {
    final verdict = MobileIosBackgroundPolicy.decideAgentTask(estimatedSeconds: 600, remoteAvailable: false);
    expect(verdict.allowed, isFalse);
    expect(verdict.code, 'ios_agent_no_remote');
    expect(verdict.remoteRecommended, isFalse);
    expect(verdict.message, contains('挂起'));
  });

  test('agent task with remote is remote only', () {
    final verdict = MobileIosBackgroundPolicy.decideAgentTask(estimatedSeconds: 600, remoteAvailable: true);
    expect(verdict.code, 'ios_agent_remote_only');
    expect(verdict.remoteRecommended, isTrue);
    expect(verdict.message, contains('检查点'));
  });

  test('verdict serializes the scheduling window', () {
    final json = MobileIosBackgroundPolicy.decide(
      _request(kind: IosBackgroundTaskKind.appRefresh, mode: IosBackgroundMode.fetch, seconds: 20),
    ).toJson();
    expect(json['maxWindowSeconds'], 30);
    expect(json['earliestBeginSeconds'], 900);
    expect(json['allowed'], true);
  });

  test('every mode returns a verdict and no mode silently allows agent work', () {
    for (final mode in IosBackgroundMode.values) {
      final verdict = MobileIosBackgroundPolicy.decide(
        _request(kind: IosBackgroundTaskKind.agentTask, mode: mode, seconds: 10),
      );
      expect(verdict.code.isNotEmpty, isTrue);
      if (mode == IosBackgroundMode.none) expect(verdict.allowed, isFalse);
    }
  });
}
