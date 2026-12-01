import 'package:amitia_app/core/ui_runtime/mobile_runtime_build_lock.dart';
import 'package:flutter_test/flutter_test.dart';

MobileRuntimeBuildInputs _inputs({
  String source = 'abc123',
  String? runtime,
  String sha = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  List<String> abis = const <String>['arm64-v8a'],
  int minSdk = 24,
  String appId = 'com.amitia.amitia_app',
  bool signed = true,
}) => MobileRuntimeBuildInputs(
  sourceCommit: source,
  runtimeCommit: runtime ?? source,
  runtimeSha256: sha,
  abis: abis,
  minSdk: minSdk,
  applicationId: appId,
  signed: signed,
);

void main() {
  test('matching inputs report same origin', () {
    final verdict = MobileRuntimeBuildLock.verify(_inputs());
    expect(verdict.ok, isTrue);
    expect(verdict.code, 'runtime_same_origin');
    expect(verdict.mismatches, isEmpty);
  });

  test('runtime commit drift is rejected as stale runtime', () {
    final verdict = MobileRuntimeBuildLock.verify(_inputs(runtime: 'def456'));
    expect(verdict.ok, isFalse);
    expect(verdict.code, 'runtime_commit_mismatch');
    expect(verdict.message, contains('does not match source'));
  });

  test('empty source and runtime commits are rejected', () {
    expect(MobileRuntimeBuildLock.verify(_inputs(source: '  ', runtime: ' ')).mismatches.length, greaterThanOrEqualTo(2));
  });

  test('short runtime digest is rejected', () {
    expect(MobileRuntimeBuildLock.verify(_inputs(sha: 'abcd')).mismatches.single, contains('64 character'));
  });

  test('multiple abis are rejected for a same-origin package', () {
    final verdict = MobileRuntimeBuildLock.verify(_inputs(abis: <String>['arm64-v8a', 'armeabi-v7a']));
    expect(verdict.ok, isFalse);
    expect(verdict.mismatches.single, contains('multiple abis'));
  });

  test('empty and unsupported abis are rejected', () {
    expect(MobileRuntimeBuildLock.verify(_inputs(abis: const <String>[])).mismatches.single, contains('no abi'));
    expect(MobileRuntimeBuildLock.verify(_inputs(abis: <String>['x86_64'])).mismatches.single, contains('unsupported abi'));
  });

  test('min sdk below 24 is rejected', () {
    expect(MobileRuntimeBuildLock.verify(_inputs(minSdk: 23)).mismatches.single, contains('below 24'));
  });

  test('wrong application id is rejected', () {
    expect(
      MobileRuntimeBuildLock.verify(_inputs(appId: 'com.amitia.amitia_app.debug')).mismatches.single,
      contains('application id'),
    );
  });

  test('unsigned artifacts are rejected', () {
    expect(MobileRuntimeBuildLock.verify(_inputs(signed: false)).mismatches.single, contains('unsigned'));
  });

  test('assertSameOrigin throws with the full mismatch text', () {
    expect(
      () => MobileRuntimeBuildLock.assertSameOrigin(_inputs(runtime: 'def456', signed: false)),
      throwsA(isA<StateError>().having((error) => error.message, 'message', contains('unsigned'))),
    );
  });

  test('assertSameOrigin returns a verdict when locked', () {
    expect(MobileRuntimeBuildLock.assertSameOrigin(_inputs()).code, 'runtime_same_origin');
  });

  test('multiple mismatches are all reported', () {
    final verdict = MobileRuntimeBuildLock.verify(
      _inputs(runtime: 'def456', abis: <String>['x86_64'], minSdk: 21, signed: false),
    );
    expect(verdict.mismatches.length, 4);
    expect(verdict.sameOrigin, isFalse);
  });
}
