enum IosBackgroundMode { none, audio, location, fetch, processing }

enum IosBackgroundTaskKind { mediaPlayback, locationUpdates, appRefresh, processing, agentTask }

class IosBackgroundRequest {
  const IosBackgroundRequest({
    required this.kind,
    required this.mode,
    required this.estimatedSeconds,
    this.requiresContinuous = false,
    this.requiresNetwork = false,
  });

  final IosBackgroundTaskKind kind;
  final IosBackgroundMode mode;
  final int estimatedSeconds;
  final bool requiresContinuous;
  final bool requiresNetwork;
}

class IosBackgroundVerdict {
  const IosBackgroundVerdict({
    required this.allowed,
    required this.maxWindowSeconds,
    required this.requiresScheduler,
    required this.earliestBeginSeconds,
    required this.remoteRecommended,
    required this.code,
    required this.message,
  });

  final bool allowed;
  final int maxWindowSeconds;
  final bool requiresScheduler;
  final int earliestBeginSeconds;
  final bool remoteRecommended;
  final String code;
  final String message;

  Map<String, Object?> toJson() => <String, Object?>{
    'allowed': allowed,
    'maxWindowSeconds': maxWindowSeconds,
    'requiresScheduler': requiresScheduler,
    'earliestBeginSeconds': earliestBeginSeconds,
    'remoteRecommended': remoteRecommended,
    'code': code,
    'message': message,
  };
}

class MobileIosBackgroundPolicy {
  const MobileIosBackgroundPolicy._();

  static const int refreshWindowSeconds = 30;
  static const int processingWindowSeconds = 300;
  static const int refreshEarliestBeginSeconds = 900;

  static IosBackgroundVerdict decide(IosBackgroundRequest request) {
    if (request.estimatedSeconds < 0) {
      throw ArgumentError.value(request.estimatedSeconds, 'estimatedSeconds', 'duration cannot be negative');
    }
    if (request.mode == IosBackgroundMode.none) {
      return const IosBackgroundVerdict(
        allowed: false,
        maxWindowSeconds: 0,
        requiresScheduler: false,
        earliestBeginSeconds: 0,
        remoteRecommended: true,
        code: 'ios_background_denied',
        message: 'iOS 未声明后台能力，应用进入后台后任务必须停止并交给远程统筹',
      );
    }
    if (request.requiresContinuous) {
      return const IosBackgroundVerdict(
        allowed: false,
        maxWindowSeconds: refreshWindowSeconds,
        requiresScheduler: true,
        earliestBeginSeconds: refreshEarliestBeginSeconds,
        remoteRecommended: true,
        code: 'ios_continuous_denied',
        message: 'iOS 不允许长时间连续后台执行，长任务应由远程统筹继续，客户端只保留可恢复检查点',
      );
    }
    switch (request.mode) {
      case IosBackgroundMode.audio:
        if (request.kind != IosBackgroundTaskKind.mediaPlayback) {
          return const IosBackgroundVerdict(
            allowed: false,
            maxWindowSeconds: refreshWindowSeconds,
            requiresScheduler: false,
            earliestBeginSeconds: 0,
            remoteRecommended: true,
            code: 'ios_audio_mode_mismatch',
            message: 'audio 后台模式只用于音频播放，不能承载 Agent 任务',
          );
        }
        return const IosBackgroundVerdict(
          allowed: true,
          maxWindowSeconds: 0,
          requiresScheduler: false,
          earliestBeginSeconds: 0,
          remoteRecommended: false,
          code: 'ios_audio_allowed',
          message: '音频后台播放可用，但只限媒体会话',
        );
      case IosBackgroundMode.location:
        if (request.kind != IosBackgroundTaskKind.locationUpdates) {
          return const IosBackgroundVerdict(
            allowed: false,
            maxWindowSeconds: refreshWindowSeconds,
            requiresScheduler: false,
            earliestBeginSeconds: 0,
            remoteRecommended: true,
            code: 'ios_location_mode_mismatch',
            message: 'location 后台模式只用于连续定位，不能承载 Agent 任务',
          );
        }
        return const IosBackgroundVerdict(
          allowed: true,
          maxWindowSeconds: 0,
          requiresScheduler: false,
          earliestBeginSeconds: 0,
          remoteRecommended: false,
          code: 'ios_location_allowed',
          message: '连续定位可用，需用户授权与显著位置变化配置',
        );
      case IosBackgroundMode.fetch:
        return IosBackgroundVerdict(
          allowed: request.estimatedSeconds <= refreshWindowSeconds,
          maxWindowSeconds: refreshWindowSeconds,
          requiresScheduler: true,
          earliestBeginSeconds: refreshEarliestBeginSeconds,
          remoteRecommended: request.estimatedSeconds > refreshWindowSeconds,
          code: request.estimatedSeconds <= refreshWindowSeconds ? 'ios_fetch_allowed' : 'ios_fetch_window_exceeded',
          message: request.estimatedSeconds <= refreshWindowSeconds
              ? '可进入 BGAppRefresh，窗口约 30 秒，最早 15 分钟后调度'
              : '任务超过 BGAppRefresh 的 30 秒窗口，需改用远程统筹或 processing',
        );
      case IosBackgroundMode.processing:
        return IosBackgroundVerdict(
          allowed: request.estimatedSeconds <= processingWindowSeconds,
          maxWindowSeconds: processingWindowSeconds,
          requiresScheduler: true,
          earliestBeginSeconds: refreshEarliestBeginSeconds,
          remoteRecommended: request.estimatedSeconds > processingWindowSeconds,
          code: request.estimatedSeconds <= processingWindowSeconds ? 'ios_processing_allowed' : 'ios_processing_window_exceeded',
          message: request.estimatedSeconds <= processingWindowSeconds
              ? '可进入 BGProcessing，窗口约 5 分钟，需接入电源与网络条件'
              : '任务超过 BGProcessing 的 5 分钟窗口，需转远程统筹',
        );
      case IosBackgroundMode.none:
        return const IosBackgroundVerdict(
          allowed: false,
          maxWindowSeconds: 0,
          requiresScheduler: false,
          earliestBeginSeconds: 0,
          remoteRecommended: true,
          code: 'ios_background_denied',
          message: 'iOS 未声明后台能力，应用进入后台后任务必须停止并交给远程统筹',
        );
    }
  }

  static IosBackgroundVerdict decideAgentTask({required int estimatedSeconds, required bool remoteAvailable}) {
    if (estimatedSeconds < 0) throw ArgumentError.value(estimatedSeconds, 'estimatedSeconds', 'duration cannot be negative');
    if (!remoteAvailable) {
      return const IosBackgroundVerdict(
        allowed: false,
        maxWindowSeconds: refreshWindowSeconds,
        requiresScheduler: false,
        earliestBeginSeconds: 0,
        remoteRecommended: false,
        code: 'ios_agent_no_remote',
        message: 'iOS 后台无法连续执行 Agent 任务，且当前没有可用的远程统筹，任务只能挂起等待回到前台',
      );
    }
    return const IosBackgroundVerdict(
      allowed: false,
      maxWindowSeconds: refreshWindowSeconds,
      requiresScheduler: true,
      earliestBeginSeconds: refreshEarliestBeginSeconds,
      remoteRecommended: true,
      code: 'ios_agent_remote_only',
      message: 'iOS 上的长 Agent 任务必须交给远程统筹，客户端只保留检查点与结果回执',
    );
  }
}
