class MobileRuntimeBuildInputs {
  const MobileRuntimeBuildInputs({
    required this.sourceCommit,
    required this.runtimeCommit,
    required this.runtimeSha256,
    required this.abis,
    required this.minSdk,
    required this.applicationId,
    required this.signed,
  });

  final String sourceCommit;
  final String runtimeCommit;
  final String runtimeSha256;
  final List<String> abis;
  final int minSdk;
  final String applicationId;
  final bool signed;
}

class MobileRuntimeBuildVerdict {
  const MobileRuntimeBuildVerdict({
    required this.ok,
    required this.code,
    required this.message,
    required this.mismatches,
  });

  final bool ok;
  final String code;
  final String message;
  final List<String> mismatches;

  bool get sameOrigin => ok;
}

class MobileRuntimeBuildLock {
  const MobileRuntimeBuildLock._();

  static const String expectedApplicationId = 'com.amitia.amitia_app';
  static const int minimumSdk = 24;
  static const List<String> supportedAbis = <String>['arm64-v8a'];

  static MobileRuntimeBuildVerdict verify(MobileRuntimeBuildInputs inputs) {
    final mismatches = <String>[];
    if (inputs.sourceCommit.trim().isEmpty) mismatches.add('source commit is empty');
    if (inputs.runtimeCommit.trim().isEmpty) mismatches.add('runtime commit is empty');
    if (inputs.sourceCommit.trim() != inputs.runtimeCommit.trim()) {
      mismatches.add('runtime commit ${inputs.runtimeCommit.trim()} does not match source ${inputs.sourceCommit.trim()}');
    }
    if (inputs.runtimeSha256.trim().length != 64) mismatches.add('runtime sha256 is not a 64 character digest');
    if (inputs.abis.isEmpty) {
      mismatches.add('no abi declared');
    } else if (inputs.abis.length > 1) {
      mismatches.add('multiple abis declared: ${inputs.abis.join(', ')}');
    } else if (!supportedAbis.contains(inputs.abis.single)) {
      mismatches.add('unsupported abi ${inputs.abis.single}');
    }
    if (inputs.minSdk < minimumSdk) mismatches.add('min sdk ${inputs.minSdk} is below $minimumSdk');
    if (inputs.applicationId != expectedApplicationId) {
      mismatches.add('application id ${inputs.applicationId} is not $expectedApplicationId');
    }
    if (!inputs.signed) mismatches.add('artifact is unsigned');
    if (mismatches.isEmpty) {
      return const MobileRuntimeBuildVerdict(
        ok: true,
        code: 'runtime_same_origin',
        message: 'Runtime 包与源码同源、单 arm64 ABI、满足最低 SDK 且已签名',
        mismatches: <String>[],
      );
    }
    return MobileRuntimeBuildVerdict(
      ok: false,
      code: mismatches.any((item) => item.startsWith('runtime commit'))
          ? 'runtime_commit_mismatch'
          : 'runtime_build_locked',
      message: 'Runtime 构建约束不满足：${mismatches.join('；')}',
      mismatches: List<String>.unmodifiable(mismatches),
    );
  }

  static MobileRuntimeBuildVerdict assertSameOrigin(MobileRuntimeBuildInputs inputs) {
    final verdict = verify(inputs);
    if (!verdict.ok) {
      throw StateError(verdict.message);
    }
    return verdict;
  }
}
