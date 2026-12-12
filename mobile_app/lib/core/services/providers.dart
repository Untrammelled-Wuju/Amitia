import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:dio/dio.dart';
import '../backend_transport/backend_service_api.dart';
import '../errors/original_error.dart';
import '../backend_transport/errors/backend_transport_error.dart';
import '../backend_transport/errors/backend_transport_error_code.dart';
import '../backend_transport/providers/backend_transport_providers.dart';
import '../backend_transport/role_management_target.dart';
import '../ui_runtime/ui_runtime_invalidation.dart';
import 'space_profile_service.dart';
import '../settings/rsi_status_service.dart';
import 'character_service.dart';
import 'character_detail_service.dart';
import 'chat_service.dart';
import 'knowledge_service.dart';
import 'device_owned_memory_service.dart';
import 'device_owned_chat_service.dart';
import 'profile_service.dart';
import 'worldbook_service.dart';
import 'continuity_service.dart';
import 'reminder_service.dart';
import 'attention_service.dart';
import 'observability_service.dart';
import 'model_config_service.dart';
import 'feedback_service.dart';
import 'voice_service.dart';
import 'extension_service.dart';
import 'extension_task_service.dart';
import 'extension_view_invalidator.dart';
import 'system_service.dart';
import 'user_feedback_service.dart';
import 'channel_service.dart';
import 'channel_sandbox_service.dart';
import 'workspace_service.dart';
import 'device_mesh_service.dart';
import 'device_owned_speech_service.dart';
import 'shared_core_data_access.dart';
import 'privacy_service.dart';
import 'temporal_service.dart' as temporal_config;
import 'onboarding_completion_store.dart';
import 'onboarding_service.dart';
import '../models/character.dart';
import '../models/conversation.dart';
import '../models/project.dart';
import '../models/reminder.dart';
import '../models/model_config.dart';
import '../runtime/backend/mobile_backend_providers.dart';
import '../runtime/backend/mobile_deployment_mode.dart';
import '../device_mesh/device_name_reporter.dart';
import '../device_mesh/mobile_device_mesh_identity.dart';
import '../device_mesh/mobile_device_mesh_provisioning.dart';

BackendServiceApi _getDynamicServiceApi(Ref ref) {
  return ref.read(backendServiceProvider);
}

final spaceProfileServiceProvider = Provider<SpaceProfileService>(
  (ref) => SpaceProfileService(_getDynamicServiceApi(ref)),
);

final onboardingServiceProvider = Provider<OnboardingService>(
  (ref) => OnboardingService(_getDynamicServiceApi(ref)),
);

final characterServiceProvider = Provider<CharacterService>(
  (ref) => CharacterService(
    _getDynamicServiceApi(ref),
    target: () => ref.read(roleManagementTargetProvider),
  ),
);

final characterDetailServiceProvider = Provider<CharacterDetailService>(
  (ref) => CharacterDetailService(
    _getDynamicServiceApi(ref),
    target: () => ref.read(roleManagementTargetProvider),
  ),
);

final chatServiceProvider = Provider<ChatService>(
  (ref) => ChatService(
    _getDynamicServiceApi(ref),
    providerKey: () {
      final config = ref.read(mobileDeploymentConfigProvider);
      return config.mode == MobileDeploymentMode.cloud
          ? config.remoteCoreUri ?? ''
          : 'device-local';
    },
    providerTransition: () async {
      final localApi = ref.read(rawDeviceLocalBackendServiceApiProvider);
      return localApi?.get<Map<String, dynamic>>(
        '/internal/device-mesh/status',
      );
    },
  ),
);

final knowledgeServiceProvider = Provider<KnowledgeService>(
  (ref) => KnowledgeService(_getDynamicServiceApi(ref)),
);

final memoryDataSourceProvider = Provider<DeviceOwnedChatService>((ref) {
  ref.watch(mobileDeploymentConfigProvider);
  final api = ref.watch(rawBackendServiceApiProvider);
  final source = DeviceOwnedChatService(
    _getDynamicServiceApi(ref),
    providerStateKey: 'amitia.memory.provider-state',
    providerKey: () {
      final current = ref.read(rawBackendServiceApiProvider);
      if (current == null || !identical(current, api)) return '';
      final config = ref.read(mobileDeploymentConfigProvider);
      return '${config.mode.name}:${config.remoteCoreUri ?? 'local'}:${current.generation}';
    },
  );
  ref.onDispose(() => source.stopLocal('记忆服务已变化，请重新加载'));
  return source;
});

final deviceOwnedMemoryServiceProvider = Provider<DeviceOwnedMemoryService>((
  ref,
) {
  final api = ref.watch(rawBackendServiceApiProvider);
  if (api == null) throw StateError('记忆 Core 服务尚未就绪');
  return DeviceOwnedMemoryService(
    api,
    isCurrent: () => identical(ref.read(rawBackendServiceApiProvider), api),
  );
});

final ownedMemoryCountProvider = FutureProvider.autoDispose<int>((ref) async {
  final rows = await ref.read(deviceOwnedMemoryServiceProvider).listMemories();
  return rows.length;
});

final ownedMemoryModeProvider = FutureProvider<bool>((ref) async {
  final owned = ref.watch(memoryDataSourceProvider);
  final ready = await owned.refresh();
  if (!ready) {
    throw StateError('当前 Core 的设备数据服务尚未就绪，请恢复服务后重试');
  }
  return true;
});

final profileServiceProvider = Provider<ProfileService>(
  (ref) => ProfileService(
    ref.watch(memoryDataSourceProvider),
    memory: () => ref.read(deviceOwnedMemoryServiceProvider),
  ),
);

final worldBookServiceProvider = Provider<WorldBookService>(
  (ref) => WorldBookService(
    ref.read(chatServiceProvider).owned,
    _getDynamicServiceApi(ref),
  ),
);

final continuityServiceProvider = Provider<ContinuityService>(
  (ref) => ContinuityService(
    _getDynamicServiceApi(ref),
    isBound: () =>
        ref.read(mobileDeploymentConfigProvider).mode ==
        MobileDeploymentMode.cloud,
  ),
);

final reminderServiceProvider = Provider<ReminderService>(
  (ref) => ReminderService(
    _getDynamicServiceApi(ref),
    taskTarget: () => ref.read(taskManagementTargetProvider),
  ),
);

final attentionServiceProvider = Provider<AttentionService>(
  (ref) => AttentionService(_getDynamicServiceApi(ref)),
);

final observabilityServiceProvider = Provider<ObservabilityService>(
  (ref) => ObservabilityService(_getDynamicServiceApi(ref)),
);

final modelConfigServiceProvider = Provider<ModelConfigService>(
  (ref) => ModelConfigService(_getDynamicServiceApi(ref)),
);

final feedbackServiceProvider = Provider<FeedbackService>(
  (ref) => FeedbackService(
    _getDynamicServiceApi(ref),
    owned: ref.read(chatServiceProvider).owned,
  ),
);

final ttsServiceProvider = Provider<TTSService>(
  (ref) => TTSService(
    _getDynamicServiceApi(ref),
    isBound: () =>
        ref.read(mobileDeploymentConfigProvider).mode ==
        MobileDeploymentMode.cloud,
  ),
);

final asrServiceProvider = Provider<ASRService>(
  (ref) => ASRService(_getDynamicServiceApi(ref)),
);

final extensionServiceProvider = Provider<ExtensionService>(
  (ref) => ExtensionService(
    _getDynamicServiceApi(ref),
    agentSkillTarget: () => ref.read(skillManagementTargetProvider),
  ),
);

final rsiStatusServiceProvider = Provider<RsiStatusService>(
  (ref) => HttpRsiStatusService(_getDynamicServiceApi(ref)),
);

final channelSandboxServiceProvider = Provider<ChannelSandboxService>(
  (ref) => ChannelSandboxService(_getDynamicServiceApi(ref)),
);

final kernelExtensionEnablementProvider = FutureProvider<Map<String, bool>>((
  ref,
) async {
  final subscription = UIRuntimeInvalidationBus.changes.listen(
    (_) => ref.invalidateSelf(),
  );
  ref.onDispose(subscription.cancel);
  final items = await ref.read(extensionServiceProvider).centerExtensions();
  return <String, bool>{
    for (final item in items)
      if ((item['extensionId'] ?? '').toString().trim().isNotEmpty)
        (item['extensionId'] ?? '').toString().trim():
            (item['enablement'] ?? '').toString() == 'enabled',
  };
});

final extensionTaskServiceProvider = Provider<ExtensionTaskService>((ref) {
  final api = ref.watch(rawBackendServiceApiProvider);
  return ExtensionTaskService(
    _getDynamicServiceApi(ref),
    isBound: () =>
        ref.read(mobileDeploymentConfigProvider).mode ==
        MobileDeploymentMode.cloud,
    taskIsCurrent: () =>
        api != null && identical(ref.read(rawBackendServiceApiProvider), api),
  );
});

final sourceTaskApprovalServiceProvider = Provider<ExtensionTaskService>((ref) {
  final api = ref.watch(rawDeviceLocalBackendServiceApiProvider);
  if (api == null || api.generation <= 0) {
    throw StateError('本机 Device Agent Runtime 尚未就绪');
  }
  return ExtensionTaskService(
    api,
    sourceIsCurrent: () =>
        identical(ref.read(rawDeviceLocalBackendServiceApiProvider), api),
  );
});

final systemServiceProvider = Provider<SystemService>(
  (ref) => SystemService(
    _getDynamicServiceApi(ref),
    owned: ref.read(chatServiceProvider).owned,
  ),
);

final safetyServiceProvider = Provider<SafetyService>(
  (ref) => SafetyService(_getDynamicServiceApi(ref)),
);

final mcpServiceProvider = Provider<MCPService>(
  (ref) => MCPService(
    _getDynamicServiceApi(ref),
    target: () => ref.read(mcpManagementTargetProvider),
  ),
);

final imageGenServiceProvider = Provider<ImageGenService>(
  (ref) => ImageGenService(_getDynamicServiceApi(ref)),
);

final visionServiceProvider = Provider<VisionService>(
  (ref) => VisionService(_getDynamicServiceApi(ref)),
);

final embeddingServiceProvider = Provider<EmbeddingService>(
  (ref) => EmbeddingService(_getDynamicServiceApi(ref)),
);

final temporalServiceProvider = Provider<temporal_config.TemporalService>(
  (ref) => temporal_config.TemporalService(_getDynamicServiceApi(ref)),
);

final workspaceServiceProvider = Provider<WorkspaceService>(
  (ref) => WorkspaceService(_getDynamicServiceApi(ref)),
);

final deviceMeshServiceProvider = Provider<DeviceMeshService>(
  (ref) => DeviceMeshService(_getDynamicServiceApi(ref)),
);

final deviceNameReporterProvider = Provider<DeviceNameReporter>(
  (ref) => DeviceNameReporter(ref.watch(deviceMeshServiceProvider)),
);

bool retryableSharedCoreAccessError(Object error) {
  return error is BackendTransportError &&
      const {
        BackendTransportErrorCode.connectionRefused,
        BackendTransportErrorCode.connectionReset,
        BackendTransportErrorCode.networkUnreachable,
        BackendTransportErrorCode.requestTimeout,
        BackendTransportErrorCode.serverError,
        BackendTransportErrorCode.serviceUnavailable,
        BackendTransportErrorCode.transportClosed,
      }.contains(error.code);
}

final sharedCoreDataAccessProvider =
    FutureProvider.autoDispose<SharedCoreDataAccess>((ref) async {
      ref.watch(mobileDeploymentConfigProvider);
      final api = ref.watch(rawBackendServiceApiProvider);
      if (api == null || api.generation <= 0) {
        throw StateError('无法确认统筹中心数据权限，请恢复 Core 连接后重试');
      }
      final deployment = ref.read(mobileDeploymentConfigProvider);
      if (deployment.mode != MobileDeploymentMode.cloud) {
        return const SharedCoreDataAccess.local();
      }
      Map<String, dynamic>? response;
      Object? lastError;
      for (var attempt = 0; attempt < 2; attempt++) {
        try {
          response = await ref.read(deviceMeshServiceProvider).coordination();
          break;
        } catch (error) {
          lastError = error;
          if (attempt > 0 || !retryableSharedCoreAccessError(error)) rethrow;
          await Future<void>.delayed(const Duration(milliseconds: 800));
        }
      }
      if (response == null) {
        Error.throwWithStackTrace(
          lastError ?? StateError('统筹中心未返回数据权限'),
          StackTrace.current,
        );
      }
      if (!identical(ref.read(rawBackendServiceApiProvider), api) ||
          ref.read(mobileDeploymentConfigProvider).mode !=
              MobileDeploymentMode.cloud ||
          ref.read(mobileDeploymentConfigProvider).remoteCoreUri !=
              deployment.remoteCoreUri) {
        throw StateError('统筹中心已切换，请重新加载数据权限');
      }
      return SharedCoreDataAccess.fromCoordination(response);
    });

final mobileDeviceMeshIdentityProvider = Provider<MobileDeviceMeshIdentity>(
  (ref) => const MobileDeviceMeshIdentity(),
);

final mobileDeviceMeshProvisioningProvider =
    Provider<MobileDeviceMeshProvisioning>(
      (ref) => const MobileDeviceMeshProvisioning(),
    );

final deviceOwnedSpeechServiceProvider = Provider<DeviceOwnedSpeechService>(
  (ref) => DeviceOwnedSpeechService(
    api: _getDynamicServiceApi(ref),
    currentApi: () => ref.read(rawBackendServiceApiProvider),
    providerKey: () {
      final config = ref.read(mobileDeploymentConfigProvider);
      return config.mode == MobileDeploymentMode.cloud
          ? config.remoteCoreUri ?? ''
          : '';
    },
  ),
);

final deviceMeshLocalServiceProvider = Provider<DeviceMeshLocalService?>((ref) {
  final api = ref.watch(rawDeviceLocalBackendServiceApiProvider);
  return api == null ? null : DeviceMeshLocalService(api);
});

final deviceMeshDevicesProvider =
    FutureProvider.autoDispose<List<Map<String, dynamic>>>((ref) async {
      return ref.read(deviceMeshServiceProvider).devices();
    });

final deviceCoordinationProvider =
    FutureProvider.autoDispose<Map<String, dynamic>>((ref) async {
      return ref.watch(deviceMeshServiceProvider).coordination();
    });

final localDeviceMeshIdentityProvider =
    FutureProvider.autoDispose<Map<String, dynamic>?>((ref) async {
      final service = ref.watch(deviceMeshLocalServiceProvider);
      return service?.identity();
    });

final localDeviceMeshStatusProvider =
    FutureProvider.autoDispose<Map<String, dynamic>?>((ref) async {
      final service = ref.watch(deviceMeshLocalServiceProvider);
      return service?.status();
    });

final deviceCapabilityExposureProvider =
    FutureProvider.autoDispose<Map<String, dynamic>>((ref) async {
      final service = ref.watch(deviceMeshLocalServiceProvider);
      if (service == null) throw StateError('本机 Runtime 当前不可用');
      return service.capabilityExposure();
    });

final privacyServiceProvider = Provider<PrivacyService>(
  (ref) => PrivacyService(_getDynamicServiceApi(ref)),
);

final userFeedbackServiceProvider = Provider<UserFeedbackService>(
  (ref) => UserFeedbackService(_getDynamicServiceApi(ref)),
);

final currentSpaceProfileProvider = FutureProvider.autoDispose<SpaceProfile?>((
  ref,
) async {
  try {
    return await ref.read(spaceProfileServiceProvider).fetch();
  } catch (error, stackTrace) {
    print("[original-error] $error\n$stackTrace");
    return null;
  }
});

final characterListProvider = FutureProvider.autoDispose<List<CharacterDto>>((
  ref,
) async {
  final target = ref.watch(roleManagementTargetProvider);
  final svc = ref.read(characterServiceProvider);
  return svc.list(target: target);
});

final conversationPageRequestProvider = StateProvider.autoDispose<int>(
  (ref) => 0,
);

final conversationPageCacheProvider =
    Provider.autoDispose<ConversationPageCache>(
      (ref) => ConversationPageCache(),
    );

class ConversationPageCache {
  ConversationPage? page;
  int request = 0;
  Object? error;
  StackTrace? stackTrace;

  bool get hasMore => page?.cursors.isNotEmpty ?? false;
}

final conversationListProvider =
    FutureProvider.autoDispose<List<ConversationDto>>((ref) async {
      final request = ref.watch(conversationPageRequestProvider);
      final cache = ref.watch(conversationPageCacheProvider);
      final svc = ref.read(chatServiceProvider);
      final previous = request != cache.request ? cache.page : null;
      cache.request = request;
      cache.error = null;
      cache.stackTrace = null;
      var cancelled = false;
      ref.onDispose(() => cancelled = true);
      try {
        final page = await svc.conversationPage(
          cursors: previous?.cursors,
          filter: const ConversationListFilter(
            archive: 'active',
            channel: 'web',
          ),
        );
        final rows = {
          for (final row in previous?.rows ?? const <ConversationDto>[])
            row.id: row,
          for (final row in page.rows) row.id: row,
        }.values.toList();
        if (!cancelled) cache.page = (rows: rows, cursors: page.cursors);
        return rows;
      } catch (error, stackTrace) {
        if (previous == null) rethrow;
        if (!cancelled) {
          cache.error = error;
          cache.stackTrace = stackTrace;
        }
        return previous.rows;
      }
    });

final conversationBackupListProvider =
    FutureProvider.autoDispose<List<ConversationDto>>((ref) {
      return ref.read(chatServiceProvider).listConversations();
    });

final conversationCharacterProvider = FutureProvider.autoDispose
    .family<CharacterDto?, String>((ref, characterId) async {
      final id = characterId.trim();
      if (id.isEmpty) return null;
      final service = ref.watch(characterServiceProvider);
      try {
        final characters = await ref.watch(characterListProvider.future);
        for (final character in characters) {
          if (character.id == id) return character;
        }
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
      }
      final character = await service.getById(id);
      return character?.id == id ? character : null;
    });

final conversationSidebarProvider =
    FutureProvider.autoDispose<ConversationSidebarDto>((ref) async {
      final conversations = await ref.watch(conversationListProvider.future);
      return ref.read(chatServiceProvider).conversationSidebar(conversations);
    });

final activeConversationIdProvider = StateProvider<String>((ref) => '');

class ConversationBackHandler {
  bool Function()? onBack;
  DateTime? _lastExitBackAt;

  bool shouldExit(DateTime now, Duration window) {
    final last = _lastExitBackAt;
    if (last != null && now.difference(last) < window) {
      _lastExitBackAt = null;
      return true;
    }
    _lastExitBackAt = now;
    return false;
  }

  void resetExitWindow() {
    _lastExitBackAt = null;
  }
}

final conversationBackHandlerProvider = Provider<ConversationBackHandler>(
  (ref) => ConversationBackHandler(),
);

final conversationCollectionRevisionProvider = StateProvider<int>((ref) => 0);

/// Authoritative session snapshots pushed by the UI Host SSE path.
///
/// Activation commands carry the target snapshot before the server commits the
/// transition. Exposing that snapshot to the declarative runtime first lets the
/// host truthfully acknowledge that it has reconciled the requested revision.
final clientRuntimePushedSessionStateProvider = StateProvider.autoDispose
    .family<Map<String, dynamic>?, String>((ref, conversationId) => null);

final clientRuntimeSessionStateProvider = StreamProvider.autoDispose
    .family<Map<String, dynamic>, String>((ref, conversationId) async* {
      final id = conversationId.trim();
      if (id.isEmpty) {
        yield const <String, dynamic>{
          'conversationId': '',
          'revision': 0,
          'packages': <dynamic>[],
        };
        return;
      }
      final svc = ref.read(extensionServiceProvider);
      final pushed = ref.watch(clientRuntimePushedSessionStateProvider(id));
      var lastRevision = -1;
      if (pushed != null) {
        lastRevision = (pushed['revision'] as num?)?.toInt() ?? 0;
        yield pushed;
      }
      while (true) {
        try {
          var state = await svc.getClientRuntimeSessionState(id);
          var revision = (state['revision'] as num?)?.toInt() ?? 0;
          final packages = (state['packages'] as List?) ?? const <dynamic>[];
          final hasPendingActivation = packages.whereType<Map>().any((raw) {
            final package = raw.cast<String, dynamic>();
            final transition = (package['transitionState'] ?? '')
                .toString()
                .toLowerCase();
            return package['running'] == true &&
                (package['targetVersion'] ?? '').toString().trim().isNotEmpty &&
                transition == 'awaiting_client';
          });
          if (hasPendingActivation) {
            try {
              state = await svc.acknowledgeClientRuntimeSessionState(
                id,
                revision,
              );
              revision = (state['revision'] as num?)?.toInt() ?? revision;
            } catch (error, stackTrace) {
              print("[original-error] $error\n$stackTrace");
            }
          }
          if (revision != lastRevision) {
            lastRevision = revision;
            yield state;
          }
        } catch (error, stackTrace) {
          print("[original-error] $error\n$stackTrace");
        }
        await Future<void>.delayed(const Duration(seconds: 30));
      }
    });

final conversationUIEventWindowProvider = StreamProvider.autoDispose
    .family<List<Map<String, dynamic>>, String>((ref, conversationId) async* {
      final id = conversationId.trim();
      if (id.isEmpty) {
        yield const <Map<String, dynamic>>[];
        return;
      }
      final svc = ref.read(extensionServiceProvider);
      final records = <Map<String, dynamic>>[];
      final seen = <String>{};
      var cursor = 0;
      var emittedInitial = false;
      final cancelToken = CancelToken();
      ref.onDispose(cancelToken.cancel);
      const pageSize = 2000;

      bool append(Map<String, dynamic> row) {
        final sequence = (row['sequence'] as num?)?.toInt() ?? 0;
        final eventId = (row['eventId'] ?? '').toString();
        final key = sequence > 0 ? 'seq:$sequence' : 'id:$eventId';
        if (!seen.add(key)) return false;
        records.add(row);
        if (sequence > cursor) cursor = sequence;
        return true;
      }

      Future<bool> catchUp() async {
        var changed = false;
        while (true) {
          final page = await svc.getConversationUIEventsAfterSequence(
            id,
            afterSequence: cursor,
            limit: pageSize,
          );
          for (final row in page) {
            changed = append(row) || changed;
          }
          if (page.length < pageSize) break;
        }
        return changed;
      }

      while (!cancelToken.isCancelled) {
        try {
          final changed = await catchUp();
          if (changed || !emittedInitial) {
            emittedInitial = true;
            yield List<Map<String, dynamic>>.unmodifiable(records);
          }
          final eventStream = await svc.conversationUIEvents(
            id,
            afterSequence: cursor,
            cancelToken: cancelToken,
          );
          await for (final row in eventStream) {
            if (append(row)) {
              yield List<Map<String, dynamic>>.unmodifiable(records);
            }
          }
        } catch (error, stackTrace) {
          if (cancelToken.isCancelled) return;
          print("[original-error] $error\n$stackTrace");
        }
        if (cancelToken.isCancelled) return;
        try {
          if (await catchUp()) {
            emittedInitial = true;
            yield List<Map<String, dynamic>>.unmodifiable(records);
          }
        } catch (error, stackTrace) {
          if (cancelToken.isCancelled) return;
          print("[original-error] $error\n$stackTrace");
        }
        await Future<void>.delayed(const Duration(milliseconds: 900));
      }
    });

final reminderListProvider = FutureProvider.autoDispose<List<ReminderDto>>((
  ref,
) async {
  final svc = ref.read(reminderServiceProvider);
  return svc.list();
});

final modelConfigListProvider =
    FutureProvider.autoDispose<List<ModelConfigDto>>((ref) async {
      final svc = ref.read(modelConfigServiceProvider);
      return svc.available();
    });

final startupStageProvider = FutureProvider<String>((ref) async => 'ready');

final extensionViewInvalidatorProvider = Provider<ExtensionViewInvalidator>(
  (ref) => ExtensionViewInvalidatorImpl(),
);

class OnboardingGateResult {
  const OnboardingGateResult({required this.completed, this.errorText = ''});

  final bool completed;
  final String errorText;
}

final onboardingGateProvider = FutureProvider<OnboardingGateResult>((
  ref,
) async {
  try {
    return OnboardingGateResult(completed: await readOnboardingCompleted());
  } catch (error, stackTrace) {
    print('[original-error] $error\n$stackTrace');
    return OnboardingGateResult(
      completed: false,
      errorText: originalErrorText(error),
    );
  }
});
