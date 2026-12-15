import 'dart:async';
import 'dart:io';
import '../../../../core/settings/chat_input_preferences.dart';
import '../../../../core/settings/chat_appearance_preferences.dart';
import 'dart:convert';
import 'dart:typed_data';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:go_router/go_router.dart';
import 'package:image_picker/image_picker.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:amitia_app/core/widgets/amitia_popup_menu.dart';
import '../../../../app/amitia_page_route.dart';
import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_motion.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../core/widgets/amitia_scaffold.dart';
import '../../../../core/widgets/amitia_icons.dart';
import '../../../../core/widgets/amitia_message.dart';
import '../../../../core/widgets/amitia_misc.dart';
import '../../../../core/widgets/character_avatar.dart';
import '../../../../core/settings/current_character_provider.dart';
import '../../../../core/backend_connection/backend_connection_availability.dart';
import '../../../../core/backend_transport/backend_service_api.dart';
import '../../../../core/backend_connection/providers/backend_connection_providers.dart';
import '../../../../core/realtime/realtime_audio_bridge.dart';
import '../../../../core/services/providers.dart';
import '../../../../core/services/chat_service.dart';
import '../../../../core/services/device_owned_attachments.dart';
import '../../../../core/services/device_owned_chat_service.dart';
import '../../../../core/services/workspace_service.dart';
import '../../../../core/native_bridge/providers/native_bridge_relay_provider.dart';
import '../../../../core/runtime/backend/mobile_backend_providers.dart';
import '../../../../core/runtime/backend/mobile_backend_lifecycle.dart';
import '../../../../core/runtime/backend/mobile_deployment_mode.dart';
import '../../../../core/models/character.dart';
import '../../../../core/models/conversation.dart';
import '../../../../core/models/memory.dart';
import '../../../../core/models/model_config.dart';
import '../../../../core/models/profile.dart';
import '../../../../core/models/project.dart';
import '../../../../core/artifact/artifact_model.dart';
import '../../../../core/artifact/artifact_providers.dart';
import '../../../../core/artifact/artifact_service.dart';
import '../../../../core/ui_runtime/ui_provider.dart';
import '../../../../core/ui_runtime/ui_provider_host.dart';
import '../../../../core/ui_runtime/ui_runtime_controller.dart';
import '../../../../core/ui_runtime/ui_message_renderer_registry.dart';
import '../../../../core/ui_runtime/conversation_ui_contract.dart';
import '../../../../core/ui_runtime/mobile_extension_slot.dart';
import '../../../../core/ui_runtime/mobile_conversation_projection.dart';
import '../../../../core/ui_runtime/mobile_dynamic_runtime.dart';
import '../../runtime/conversation_runtime_controller.dart';
import '../../../conversation/rendering/assistant_identity.dart';
import '../../../conversation/rendering/role_switch_divider.dart';
import '../../../../shared/models/models.dart';
import '../chat_route_state.dart';
import '../widgets/agent_approval_guard.dart';
import '../widgets/chat_error_notice.dart';
import '../widgets/queued_messages_panel.dart';
import '../../runtime/runtime_error_detail.dart';
import '../widgets/automation_status_indicator.dart';
import '../widgets/rsi_task_tray.dart';
import '../widgets/floating_chat_composer_layout.dart';
import 'realtime_call_page.dart';
import '../../../workbench/presentation/pages/workbench_page.dart';

Future<Map<String, dynamic>> uploadOwnedAttachment(
  ArtifactService service,
  Uint8List bytes, {
  required String name,
  required ArtifactKind kind,
  required String mimeType,
}) async {
  final artifact = await service.uploadChatAttachment(
    bytes: bytes,
    kind: kind,
    fileName: name,
    mimeType: mimeType,
  );
  return ownedAttachmentFromArtifact(artifact, kind: kind.value);
}

Future<Map<String, dynamic>> uploadOwnedAttachmentFile(
  ArtifactService service, {
  required String filePath,
  required String name,
  required ArtifactKind kind,
  required String mimeType,
}) async {
  final artifact = await service.uploadChatFile(
    filePath: filePath,
    kind: kind,
    fileName: name,
    mimeType: mimeType,
  );
  return ownedAttachmentFromArtifact(artifact, kind: kind.value);
}

class ChatPage extends ConsumerStatefulWidget {
  const ChatPage({
    super.key,
    this.initialConversationId,
    this.initialCharacterId,
    this.initialProjectId,
    this.initialDraftId,
  });

  final String? initialConversationId;
  final String? initialCharacterId;
  final String? initialProjectId;
  final String? initialDraftId;

  @override
  ConsumerState<ChatPage> createState() => _ChatPageState();
}

class _ChatPageState extends ConsumerState<ChatPage> {
  final _scrollController = ScrollController();
  final _composerController = TextEditingController();
  late final ConversationRuntimeRegistry _runtimeRegistry;
  late ConversationRuntimeController _runtime;
  late String _runtimeSessionKey;
  late final StateController<String> _activeConversationIdController;
  Map<String, dynamic>? _cachedProviderContext;
  List<ChatMessage>? _cachedMessagesForContext;
  Map<String, FutureOr<dynamic> Function(dynamic)>? _cachedProviderActions;
  String _cachedProviderActionsCharacterId = '';
  Timer? _conversationCollectionRefreshTimer;
  ChatMessage? _replyTarget;
  ({String requestId, List<Map<String, dynamic>> attachments})?
  _editingQueuedMessage;
  List<WorkspaceMountDto> _recentWorkspaces = const <WorkspaceMountDto>[];
  bool _workspaceBusy = false;
  final RealtimeAudioBridge _realtimeAudio = RealtimeAudioBridge();
  Directory? _voiceTempDirectory;
  File? _voiceTempFile;
  RandomAccessFile? _voicePcmWriter;
  Future<void> _voiceWriteChain = Future<void>.value();
  int _voicePcmBytes = 0;
  Object? _voiceWriteError;
  StackTrace? _voiceWriteStackTrace;
  StreamSubscription<Uint8List>? _voiceInputSubscription;
  bool _voiceRecording = false;
  String _routeSyncedConversationId = '';
  Timer? _composerDraftTimer;
  bool _loadingComposerDraft = false;
  String _activeComposerDraftKey = '';
  int _lastDraftEpoch = 0;
  int _lastConversationUpdateEpoch = 0;
  String _lastSidebarConversationId = '';
  bool _scrollToBottomScheduled = false;
  bool _autoFollowOutput = true;
  bool _diagnosticLogged = false;
  bool _historyLoadInFlight = false;

  @override
  void initState() {
    super.initState();
    _activeConversationIdController = ref.read(
      activeConversationIdProvider.notifier,
    );
    _runtimeRegistry = ref.read(conversationRuntimeRegistryProvider);
    final initialConversationId = widget.initialConversationId?.trim() ?? '';
    final initialDraftId = widget.initialDraftId?.trim() ?? '';
    _runtimeSessionKey = initialConversationId.isNotEmpty
        ? initialConversationId
        : initialDraftId.isNotEmpty
        ? initialDraftId
        : 'draft:${DateTime.now().microsecondsSinceEpoch}';
    _runtime = _runtimeRegistry.session(_runtimeSessionKey);
    unawaited(
      ref.read(chatInputPreferencesProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    unawaited(
      ref.read(chatAppearancePreferencesProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    _lastDraftEpoch = _runtime.draftEpoch;
    unawaited(
      ref.read(aiNamePreferencesProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    unawaited(
      ref.read(aiAvatarPreferencesProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    unawaited(
      ref.read(aiAvatarShapeProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    unawaited(
      ref.read(userMessageMaterialProvider.notifier).init().catchError((
        Object error,
        StackTrace stackTrace,
      ) {
        print("[original-error] $error\n$stackTrace");
      }),
    );
    _lastConversationUpdateEpoch = _runtime.conversationUpdateEpoch;
    _lastSidebarConversationId = _runtime.conversationId?.trim() ?? '';
    _runtime.addListener(_onRuntimeChanged);
    _runtimeRegistry.setVisibleConversation(initialConversationId);
    _composerController.addListener(_handleComposerChanged);
    _scrollController.addListener(_handleChatScroll);
    WidgetsBinding.instance.addPostFrameCallback(
      (_) => _openInitialConversation(),
    );
  }

  @override
  void didUpdateWidget(covariant ChatPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    final oldConversationId = oldWidget.initialConversationId?.trim() ?? '';
    final newConversationId = widget.initialConversationId?.trim() ?? '';
    final oldProjectId = oldWidget.initialProjectId?.trim() ?? '';
    final newProjectId = widget.initialProjectId?.trim() ?? '';
    final oldDraftId = oldWidget.initialDraftId?.trim() ?? '';
    final newDraftId = widget.initialDraftId?.trim() ?? '';
    if (newConversationId.isNotEmpty &&
        newConversationId != oldConversationId) {
      _runtimeSessionKey = _runtimeRegistry.aliasSession(
        _runtimeSessionKey,
        newConversationId,
      );
      _selectRuntime(_runtimeRegistry.session(_runtimeSessionKey));
    } else if (newConversationId.isEmpty &&
        newDraftId.isNotEmpty &&
        newDraftId != oldDraftId) {
      _runtimeSessionKey = newDraftId;
      _selectRuntime(_runtimeRegistry.session(newDraftId));
    }
    final runtimeConversationId = _runtime.conversationId?.trim() ?? '';
    final runtimeProjectId = _runtime.workspace?.projectId.trim() ?? '';
    if (!shouldApplyConversationRoute(
      previousConversationId: oldConversationId,
      nextConversationId: newConversationId,
      previousProjectId: oldProjectId,
      nextProjectId: newProjectId,
      runtimeConversationId: runtimeConversationId,
      runtimeProjectId: runtimeProjectId,
      routeSyncedConversationId: _routeSyncedConversationId,
    )) {
      return;
    }
    _routeSyncedConversationId = '';
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (newConversationId.isEmpty) {
        _prepareDraftRuntime(newProjectId);
        unawaited(_openDraftWorkspace(newProjectId));
      } else {
        unawaited(_openInitialConversation());
      }
    });
  }

  Future<void> _openInitialConversation() async {
    final initialConversationId = widget.initialConversationId?.trim() ?? '';
    final initialDraftId = widget.initialDraftId?.trim() ?? '';
    final conversationId = initialConversationId.isNotEmpty
        ? initialConversationId
        : initialDraftId.isNotEmpty
        ? ''
        : _activeConversationIdController.state.trim();
    if (!mounted) return;
    if (conversationId.isEmpty) {
      _prepareDraftRuntime(widget.initialProjectId);
      await _openDraftWorkspace(widget.initialProjectId);
      return;
    }
    final characterId = widget.initialCharacterId?.trim() ?? '';
    if (characterId.isNotEmpty) {
      ref.read(currentCharacterIdProvider.notifier).state = characterId;
    }
    await _runtime.openConversation(
      conversationId,
      characterId: characterId.isEmpty ? null : characterId,
    );
  }

  void _onRuntimeChanged() {
    if (!mounted) return;
    _handleDraftReset();
    _cachedProviderContext = null;
    _cachedMessagesForContext = null;
    _cachedProviderActions = null;
    _cachedProviderActionsCharacterId = '';
    final conversationId = _runtime.conversationId?.trim() ?? '';
    if (_runtime.conversationUpdateEpoch != _lastConversationUpdateEpoch) {
      _lastConversationUpdateEpoch = _runtime.conversationUpdateEpoch;
      _scheduleConversationCollectionRefresh();
    }
    if (conversationId.isNotEmpty &&
        conversationId != _lastSidebarConversationId) {
      _scheduleConversationCollectionRefresh();
      _autoFollowOutput = true;
    }
    _lastSidebarConversationId = conversationId;
    if (conversationId.isNotEmpty) {
      _runtimeRegistry.setVisibleConversation(conversationId);
    }
    ref.read(activeConversationIdProvider.notifier).state = conversationId;
    unawaited(_syncComposerDraft());
    _syncCreatedConversationRoute(conversationId);
    setState(() {});
    _scrollToBottom();
  }

  void _selectRuntime(ConversationRuntimeController runtime) {
    if (identical(_runtime, runtime)) return;
    _runtime.removeListener(_onRuntimeChanged);
    _runtime = runtime;
    _runtime.addListener(_onRuntimeChanged);
    _lastDraftEpoch = runtime.draftEpoch;
    _lastConversationUpdateEpoch = runtime.conversationUpdateEpoch;
    _lastSidebarConversationId = runtime.conversationId?.trim() ?? '';
    _runtimeRegistry.setVisibleConversation(
      runtime.conversationId?.trim() ?? '',
    );
    if (mounted) setState(() {});
  }

  void _scheduleConversationCollectionRefresh() {
    _conversationCollectionRefreshTimer?.cancel();
    _conversationCollectionRefreshTimer = Timer(
      const Duration(milliseconds: 420),
      () {
        if (!mounted) return;
        ref.invalidate(conversationListProvider);
        ref.invalidate(conversationSidebarProvider);
        ref.read(conversationCollectionRevisionProvider.notifier).state++;
      },
    );
  }

  void _handleDraftReset() {
    if (_runtime.draftEpoch == _lastDraftEpoch) return;
    _lastDraftEpoch = _runtime.draftEpoch;
    _composerDraftTimer?.cancel();
    _loadingComposerDraft = true;
    _composerController.clear();
    _loadingComposerDraft = false;
    _activeComposerDraftKey = '';
    _replyTarget = null;
  }

  Future<void> _openDraftWorkspace(String? projectId) async {
    final id = projectId?.trim() ?? '';
    if (id.isEmpty) {
      _runtime.setWorkspace(null);
      return;
    }
    try {
      final sidebar = await ref.read(chatServiceProvider).conversationSidebar();
      final allProjects = <ProjectDto>[
        ...sidebar.projects,
        ...sidebar.removedProjects,
      ];
      final project = allProjects.where((item) => item.id == id).firstOrNull;
      if (!mounted) return;
      _runtime.setWorkspace(
        project == null || project.readOnly
            ? null
            : ConversationWorkspaceDto(
                projectId: project.id,
                workspaceId: project.workspaceId,
                deviceId: project.deviceId,
                workspaceName: project.name,
                workspaceKind: project.workspaceKind.trim().isEmpty
                    ? (project.rootUri.startsWith('content://')
                          ? 'saf'
                          : 'local')
                    : project.workspaceKind,
                rootUri: project.rootUri,
                workspaces: project.workspaces,
                primaryWorkspaceId: project.primaryWorkspaceId,
              ),
      );
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      if (mounted) _runtime.setWorkspace(null);
    }
  }

  void _syncCreatedConversationRoute(String conversationId) {
    if (conversationId.isEmpty ||
        _routeSyncedConversationId == conversationId ||
        (widget.initialConversationId ?? '').trim().isNotEmpty) {
      return;
    }
    _routeSyncedConversationId = conversationId;
    _runtimeSessionKey =
        _runtimeRegistry.keyForController(_runtime) ?? conversationId;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      replaceChatRouteWithConversation(context, conversationId);
    });
  }

  void _prepareDraftRuntime(String? projectId) {
    final targetProjectId = projectId?.trim() ?? '';
    final runtimeConversationId = _runtime.conversationId?.trim() ?? '';
    final runtimeProjectId = _runtime.workspace?.projectId.trim() ?? '';
    if (runtimeConversationId.isEmpty && runtimeProjectId == targetProjectId) {
      return;
    }
    _runtime.startDraft();
  }

  Map<String, dynamic> _buildProviderContext(
    String characterId,
    String characterName,
    String avatarInitial,
    String avatarColor,
    String avatar,
  ) {
    final currentMessages = _runtime.messages;
    final cachedCharacter = _cachedProviderContext?['character'];
    if (_cachedProviderContext != null &&
        cachedCharacter is Map &&
        cachedCharacter['id'] == characterId &&
        cachedCharacter['name'] == characterName &&
        cachedCharacter['avatarInitial'] == avatarInitial &&
        cachedCharacter['avatarColor'] == avatarColor &&
        cachedCharacter['avatar'] == avatar &&
        _cachedMessagesForContext != null &&
        _cachedMessagesForContext!.length == currentMessages.length) {
      bool same = true;
      for (int i = 0; i < currentMessages.length; i++) {
        if (_cachedMessagesForContext![i].id != currentMessages[i].id ||
            _cachedMessagesForContext![i].sourceOwnerId !=
                currentMessages[i].sourceOwnerId ||
            _cachedMessagesForContext![i].sourceRevision !=
                currentMessages[i].sourceRevision ||
            !mapEquals(
              _cachedMessagesForContext![i].sourceScope,
              currentMessages[i].sourceScope,
            ) ||
            _cachedMessagesForContext![i].renderId !=
                currentMessages[i].renderId ||
            _cachedMessagesForContext![i].type != currentMessages[i].type ||
            _cachedMessagesForContext![i].content !=
                currentMessages[i].content ||
            _cachedMessagesForContext![i].reasoningContent !=
                currentMessages[i].reasoningContent ||
            _cachedMessagesForContext![i].reasoningComplete !=
                currentMessages[i].reasoningComplete ||
            _cachedMessagesForContext![i].outputComplete !=
                currentMessages[i].outputComplete ||
            _cachedMessagesForContext![i].status != currentMessages[i].status) {
          same = false;
          break;
        }
      }
      if (same) return _cachedProviderContext!;
    }
    final messagesMap = currentMessages
        .map(_providerMessage)
        .toList(growable: false);
    final workspace = _runtime.workspace;
    _cachedMessagesForContext = List<ChatMessage>.from(currentMessages);
    _cachedProviderContext = <String, dynamic>{
      'route': '/chat',
      'character': {
        'id': characterId,
        'name': characterName,
        'avatarInitial': avatarInitial,
        'avatarColor': avatarColor,
        'avatar': avatar,
      },
      'messages': messagesMap,
      'workspace': workspace == null
          ? null
          : <String, dynamic>{
              'workspaceId': workspace.workspaceId,
              'deviceId': workspace.deviceId,
              'name': workspace.workspaceName,
              'kind': workspace.workspaceKind,
              'rootUri': workspace.rootUri,
            },
      'recentWorkspaces': _recentWorkspaces
          .map(
            (mount) => <String, dynamic>{
              'workspaceId': mount.id,
              'name': mount.name,
              'kind': mount.kind,
              'rootUri': mount.rootUri,
              'available': mount.available,
              'status': mount.status,
              'statusReason': mount.statusReason,
            },
          )
          .toList(growable: false),
    };
    return _cachedProviderContext!;
  }

  Widget _buildEmptyChatState(
    BuildContext context,
    String characterName,
    String workspaceName,
  ) {
    final resolvedCharacterName = characterName.trim().isEmpty
        ? 'Amitia'
        : characterName.trim();
    return Center(
      child: SizedBox(
        width: double.infinity,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                '你好，我是 $resolvedCharacterName',
                textAlign: TextAlign.center,
                style: AppTypography.pageTitle(
                  context,
                ).copyWith(fontSize: 20, fontWeight: FontWeight.w600),
              ),
              const SizedBox(height: 8),
              Text(
                workspaceName.isEmpty
                    ? '随时可以和我聊聊天，或者做你想做的事。'
                    : '你想在 $workspaceName 中构建什么？',
                textAlign: TextAlign.center,
                style: AppTypography.body(
                  context,
                ).copyWith(color: context.textSecondary),
              ),
              const SizedBox(height: 16),
              MobileExtensionSlot(
                slotId: 'chat.empty_state.card',
                context: {
                  'characterName': resolvedCharacterName,
                  'workspaceName': workspaceName,
                  'surface': 'empty-state',
                },
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  void dispose() {
    _composerDraftTimer?.cancel();
    unawaited(_persistComposerDraftNow(_activeComposerDraftKey));
    _composerController.removeListener(_handleComposerChanged);
    _conversationCollectionRefreshTimer?.cancel();
    unawaited(_voiceInputSubscription?.cancel());
    unawaited(_realtimeAudio.stopCapture());
    unawaited(_cleanupVoiceTemp(reportErrors: false));
    _runtime.removeListener(_onRuntimeChanged);
    if (_runtimeRegistry.visibleConversationId ==
        (_runtime.conversationId?.trim() ?? '')) {
      _runtimeRegistry.setVisibleConversation('');
    }
    _scrollController.removeListener(_handleChatScroll);
    _scrollController.dispose();
    _composerController.dispose();
    super.dispose();
  }

  void _scrollToBottom({bool force = false}) {
    if (!force && !_autoFollowOutput) return;
    if (_scrollToBottomScheduled) return;
    _scrollToBottomScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _scrollToBottomScheduled = false;
      if (!_scrollController.hasClients) return;
      for (final position in _scrollController.positions.toList(
        growable: false,
      )) {
        unawaited(
          position.animateTo(
            position.maxScrollExtent,
            duration: AppMotion.extended,
            curve: AppMotion.standardCurve,
          ),
        );
      }
    });
  }

  void _handleChatScroll() {
    if (!_scrollController.hasClients) return;
    final position = _scrollController.position;
    if (position.userScrollDirection == ScrollDirection.forward) {
      _autoFollowOutput = false;
    }
    if (position.maxScrollExtent - position.pixels <= 24) {
      _autoFollowOutput = true;
    }
    if (position.pixels <= 96) {
      unawaited(_loadOlderMessages());
    }
  }

  Future<void> _loadOlderMessages() async {
    if (_historyLoadInFlight || !_runtime.hasMoreHistory) return;
    final position = _scrollController.hasClients
        ? _scrollController.position
        : null;
    final previousMaxExtent = position?.maxScrollExtent ?? 0;
    final previousOffset = position?.pixels ?? 0;
    _historyLoadInFlight = true;
    try {
      final loaded = await _runtime.loadOlderMessages();
      if (!loaded || !mounted || !_scrollController.hasClients) return;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!_scrollController.hasClients) return;
        final nextPosition = _scrollController.position;
        final delta = nextPosition.maxScrollExtent - previousMaxExtent;
        if (delta > 0) {
          nextPosition.jumpTo(previousOffset + delta);
        }
      });
    } finally {
      _historyLoadInFlight = false;
    }
  }

  void _retryMessage(int index) {
    _autoFollowOutput = true;
    _runtime.retryMessage(index);
  }

  Future<void> _refreshRecentWorkspaces() async {
    try {
      final service = ref.read(chatServiceProvider);
      final owned = await service.owned.refresh();
      if (!owned)
        try {
          await ref.read(workspaceServiceProvider).listLocal();
        } catch (error, stackTrace) {
          print("[original-error] $error\n$stackTrace");
        }
      ref.invalidate(conversationSidebarProvider);
      final sidebar = await ref.read(conversationSidebarProvider.future);
      if (!mounted) return;
      _cachedProviderContext = null;
      setState(() {
        _recentWorkspaces = sidebar.projects
            .map(
              (project) => WorkspaceMountDto(
                id: project.workspaceId,
                projectId: project.id,
                name: project.name,
                kind: project.workspaceKind.trim().isEmpty
                    ? (project.rootUri.startsWith('content://')
                          ? 'saf'
                          : 'local')
                    : project.workspaceKind,
                rootUri: project.rootUri,
                readOnly: project.readOnly || project.status == 'read_only',
                available: project.available,
                status: project.status,
                statusReason: project.statusReason,
              ),
            )
            .take(20)
            .toList(growable: false);
      });
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      if (!mounted) return;
      _cachedProviderContext = null;
      setState(() => _recentWorkspaces = const <WorkspaceMountDto>[]);
    }
  }

  Future<ConversationWorkspaceDto> _workspaceBindingForMount(
    WorkspaceMountDto mount,
  ) async {
    var deviceId = '';
    final deployment = ref.read(mobileDeploymentConfigProvider);
    if (deployment.mode == MobileDeploymentMode.cloud) {
      final localMesh = ref.read(deviceMeshLocalServiceProvider);
      if (localMesh == null) {
        throw StateError('本机 Device Agent 尚未就绪，当前无法绑定本地工作目录');
      }
      final identity = await localMesh.identity();
      deviceId = (identity['deviceId'] ?? '').toString().trim();
      if (deviceId.isEmpty) {
        throw StateError('无法读取本机 Device Mesh 身份');
      }
    }
    final sidebar = await ref.read(chatServiceProvider).conversationSidebar();
    final project = <ProjectDto>[
      ...sidebar.projects,
      ...sidebar.removedProjects,
    ].where((item) => item.id == mount.projectId).firstOrNull;
    final workspaces = project?.workspaces.isNotEmpty == true
        ? project!.workspaces
        : <ProjectWorkspaceDto>[
            ProjectWorkspaceDto(
              id: mount.id,
              deviceId: deviceId,
              name: mount.name,
              kind: mount.kind,
              rootUri: mount.rootUri,
            ),
          ];
    return ConversationWorkspaceDto(
      conversationId: _runtime.conversationId?.trim() ?? '',
      projectId: mount.projectId,
      workspaceId: mount.id,
      deviceId: deviceId,
      workspaceName: mount.name,
      workspaceKind: mount.kind,
      rootUri: mount.rootUri.isEmpty
          ? 'amitia://workspace/@${mount.id}/'
          : mount.rootUri,
      workspaces: workspaces,
      primaryWorkspaceId: project?.primaryWorkspaceId ?? mount.id,
    );
  }

  Future<void> _selectWorkspaceMount(WorkspaceMountDto mount) async {
    if (_workspaceBusy) return;
    if (!mount.available) {
      if (mounted) {
        amitiaSnackBar(
          context,
          mount.statusReason.isNotEmpty ? mount.statusReason : '该工作目录当前不可用',
        );
      }
      return;
    }
    setState(() => _workspaceBusy = true);
    try {
      final binding = await _workspaceBindingForMount(mount);
      final conversationId = _runtime.conversationId?.trim() ?? '';
      if (conversationId.isNotEmpty) throw StateError('现有对话不能手动切换项目');
      _runtime.setWorkspace(binding);
      try {
        await ref.read(workspaceServiceProvider).touchLocal(mount.id);
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
      }
      await _refreshRecentWorkspaces();
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '切换工作目录失败：$error');
    } finally {
      if (mounted) setState(() => _workspaceBusy = false);
    }
  }

  Future<WorkspaceMountDto?> _pickWorkspaceMount() async {
    if (defaultTargetPlatform == TargetPlatform.android) {
      final dispatcher = ref.read(nativeBridgePlatformDispatcherProvider);
      final response = await dispatcher.execute(<String, dynamic>{
        'protocolVersion': 1,
        'requestId':
            'workspace-picker-${DateTime.now().microsecondsSinceEpoch}',
        'platform': 'android',
        'operation': 'workspace.saf.pick_tree',
        'payload': const <String, dynamic>{},
      });
      if ((response['status'] ?? '').toString() != 'success') {
        final rawError = response['error'];
        final error = rawError is Map
            ? Map<String, dynamic>.from(rawError)
            : const <String, dynamic>{};
        throw StateError((error['message'] ?? '系统目录授权失败').toString());
      }
      final rawResult = response['result'];
      final result = rawResult is Map
          ? Map<String, dynamic>.from(rawResult)
          : const <String, dynamic>{};
      if (result['cancelled'] == true) return null;
      final grantId = (result['grantId'] ?? '').toString().trim();
      if (grantId.isEmpty) throw StateError('系统目录授权未返回 grantId');
      return ref
          .read(workspaceServiceProvider)
          .registerSaf(
            name: (result['name'] ?? '工作目录').toString(),
            grantId: grantId,
            readOnly: result['readOnly'] == true,
          );
    }

    final path = await FilePicker.platform.getDirectoryPath(
      dialogTitle: '选择工作目录',
    );
    final localRoot = path?.trim() ?? '';
    if (localRoot.isEmpty) return null;
    final normalized = localRoot.replaceAll('\\', '/');
    final segments = normalized
        .split('/')
        .where((segment) => segment.trim().isNotEmpty)
        .toList(growable: false);
    final name = segments.isEmpty ? '工作目录' : segments.last;
    return ref
        .read(workspaceServiceProvider)
        .registerLocal(name: name, localRoot: localRoot);
  }

  Future<void> _chooseWorkspaceDirectory() async {
    if (_workspaceBusy) return;
    setState(() => _workspaceBusy = true);
    try {
      final service = ref.read(chatServiceProvider);
      final mount = await _pickWorkspaceMount();
      if (mount == null) return;
      Map<String, dynamic>? expectedScope;
      var workspaceDeviceId = '';
      if (await service.owned.refresh()) {
        final initial = await service.owned.data(
          'memory',
          characterId: service.owned.selectRole(null),
        );
        expectedScope = Map<String, dynamic>.from(
          initial['executionScope'] as Map,
        );
        workspaceDeviceId = (expectedScope['targetDeviceId'] ?? '').toString();
      }
      final workspace = ProjectWorkspaceDto(
        id: mount.id,
        deviceId: workspaceDeviceId,
        name: mount.name.trim().isEmpty ? '项目' : mount.name,
        kind: mount.kind,
        rootUri: mount.rootUri,
        readOnly: mount.readOnly,
      );
      final sidebar = await service.conversationSidebar();
      final allProjects = <ProjectDto>[
        ...sidebar.projects,
        ...sidebar.removedProjects,
      ];
      var existing = allProjects
          .where(
            (project) =>
                project.workspaces.any((item) => item.id == workspace.id),
          )
          .firstOrNull;
      if (existing != null && existing.hiddenAt.isNotEmpty) {
        await service.updateProject(
          existing.id,
          hidden: false,
          project: existing,
        );
        final refreshed = await service.conversationSidebar();
        existing = refreshed.projects
            .where((project) => project.id == existing?.id)
            .firstOrNull;
      }
      final project =
          existing ??
          await service.createProject(
            name: workspace.name,
            workspaceId: workspace.id,
            deviceId: workspace.deviceId,
            rootUri: workspace.rootUri,
            workspaces: <ProjectWorkspaceDto>[workspace],
            primaryWorkspaceId: workspace.id,
            expectedScope: expectedScope,
          );
      final projectMount = WorkspaceMountDto(
        id: project.workspaceId,
        projectId: project.id,
        name: project.name,
        kind: project.workspaceKind,
        rootUri: project.rootUri,
        readOnly: project.readOnly,
        available: project.available,
        status: project.status,
        statusReason: project.statusReason,
      );
      final binding = await _workspaceBindingForMount(projectMount);
      final conversationId = _runtime.conversationId?.trim() ?? '';
      if (conversationId.isNotEmpty) throw StateError('现有对话不能手动移入或移出项目');
      _runtime.setWorkspace(binding);
      await _refreshRecentWorkspaces();
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '选择工作目录失败：$error');
    } finally {
      if (mounted) setState(() => _workspaceBusy = false);
    }
  }

  Future<void> _clearWorkspace() async {
    if (_workspaceBusy) return;
    setState(() => _workspaceBusy = true);
    try {
      final conversationId = _runtime.conversationId?.trim() ?? '';
      if (conversationId.isNotEmpty) throw StateError('现有对话不能手动移出项目');
      _runtime.setWorkspace(null);
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '清除工作目录失败：$error');
    } finally {
      if (mounted) setState(() => _workspaceBusy = false);
    }
  }

  Future<void> _showWorkspacePicker() async {
    await _refreshRecentWorkspaces();
    if (!mounted) return;
    final selectedId = _runtime.workspace?.workspaceId ?? '';
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      backgroundColor: context.surfacePrimary,
      builder: (sheetContext) => SafeArea(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 520),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Padding(
                padding: EdgeInsets.fromLTRB(20, 0, 20, 10),
                child: Text(
                  '项目',
                  style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                ),
              ),
              if (_recentWorkspaces.isEmpty)
                const Padding(
                  padding: EdgeInsets.symmetric(horizontal: 20, vertical: 18),
                  child: Text('暂无项目'),
                )
              else
                Flexible(
                  child: ListView.builder(
                    shrinkWrap: true,
                    itemCount: _recentWorkspaces.length,
                    itemBuilder: (_, index) {
                      final mount = _recentWorkspaces[index];
                      return ListTile(
                        leading: const Icon(Icons.folder_outlined),
                        title: Text(
                          mount.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        subtitle: Text(
                          mount.available
                              ? (mount.kind == 'saf' ? '系统授权目录' : '本机目录')
                              : (mount.statusReason.isNotEmpty
                                    ? mount.statusReason
                                    : '目录不可用'),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        enabled:
                            mount.available &&
                            !mount.readOnly &&
                            !_workspaceBusy,
                        trailing: mount.id == selectedId
                            ? const Icon(Icons.check_rounded)
                            : null,
                        onTap: () {
                          Navigator.of(sheetContext).pop();
                          _selectWorkspaceMount(mount);
                        },
                      );
                    },
                  ),
                ),
              const Divider(height: 1),
              ListTile(
                leading: const Icon(Icons.create_new_folder_outlined),
                title: const Text('添加文件夹为项目…'),
                enabled: !_workspaceBusy,
                onTap: () {
                  Navigator.of(sheetContext).pop();
                  _chooseWorkspaceDirectory();
                },
              ),
              if (_runtime.workspace != null)
                ListTile(
                  leading: const Icon(Icons.close_rounded),
                  title: const Text('取消项目选择'),
                  enabled: !_workspaceBusy,
                  onTap: () {
                    Navigator.of(sheetContext).pop();
                    _clearWorkspace();
                  },
                ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildWorkspaceBar(BuildContext context) {
    final workspace = _runtime.workspace;
    final label = workspace?.workspaceName.trim().isNotEmpty == true
        ? workspace!.workspaceName.trim()
        : '选择项目';
    return ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 90),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          borderRadius: BorderRadius.circular(8),
          onTap: _workspaceBusy ? null : _showWorkspacePicker,
          child: Container(
            height: 31,
            padding: const EdgeInsets.symmetric(horizontal: 7),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Icon(Icons.folder_outlined, size: 16),
                const SizedBox(width: 5),
                Flexible(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontSize: 12),
                  ),
                ),
                if (_workspaceBusy)
                  const SizedBox(
                    width: 12,
                    height: 12,
                    child: CircularProgressIndicator(strokeWidth: 1.5),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  void _onSend(String text) {
    if (_editingQueuedMessage != null) {
      unawaited(_submitQueueEdit(text));
      return;
    }
    if (_runtime.isGenerating || _runtime.sending) {
      final conversation = _runtime.conversationId;
      final reply = _replyTarget;
      unawaited(() async {
        try {
          await _runtime.enqueueText(
            text,
            quotedMessage: reply,
            replyToExcerpt: reply == null ? null : _replyExcerpt(reply),
          );
          if (mounted &&
              _runtime.conversationId == conversation &&
              reply != null) {
            setState(() => _replyTarget = null);
          }
        } catch (error, stackTrace) {
          if (!mounted) return;
          if (_runtime.conversationId == conversation &&
              _composerController.text.isEmpty) {
            _composerController.text = text;
          }
          await _showQueueError(error, stackTrace, message: text);
        }
      }());
      return;
    }
    _composerDraftTimer?.cancel();
    unawaited(_persistComposerDraftNow(_activeComposerDraftKey, value: ''));
    final reply = _replyTarget;
    if (reply != null) {
      setState(() => _replyTarget = null);
    }
    _autoFollowOutput = true;
    _runtime.sendText(
      text,
      replyToMessageId: reply?.id,
      quotedMessage: reply,
      replyToExcerpt: reply == null ? null : _replyExcerpt(reply),
    );
  }

  Future<void> _showQueueError(
    Object error,
    StackTrace stackTrace, {
    String? message,
    String title = '排队消息操作失败',
  }) async {
    if (!mounted) return;
    await showDialog<void>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(title),
        content: SingleChildScrollView(
          child: SelectableText(
            '$error\n$stackTrace${message == null ? '' : '\n\n未入队的消息：\n$message'}',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('关闭'),
          ),
        ],
      ),
    );
  }

  Future<void> _runQueueAction(Future<void> Function() action) async {
    try {
      await action();
    } catch (error, stackTrace) {
      await _showQueueError(error, stackTrace);
    }
  }

  Widget _buildQueuedMessages() {
    return QueuedMessagesPanel(
      items: _runtime.queuedMessages,
      quoteText: (quote) {
        final id = quote['messageId']?.toString() ?? '';
        final owner = quote['ownerId']?.toString() ?? '';
        for (final message in _runtime.messages) {
          if (message.id == id && message.sourceOwnerId == owner) {
            return _replyExcerpt(message);
          }
        }
        return '原消息内容不可用';
      },
      busy: _runtime.queueBusy,
      canSteer: _runtime.isGenerating,
      error: _runtime.queueError,
      editingId: _editingQueuedMessage?.requestId ?? '',
      onReorder: (ids) =>
          unawaited(_runQueueAction(() => _runtime.reorderQueuedMessages(ids))),
      onSteer: (id) =>
          unawaited(_runQueueAction(() => _runtime.steerQueuedMessage(id))),
      onDelete: (id) =>
          unawaited(_runQueueAction(() => _runtime.deleteQueuedMessage(id))),
      onEdit: _beginQueueEdit,
      onShowError: (detail) =>
          unawaited(_showQueueError(detail, StackTrace.current)),
    );
  }

  void _beginQueueEdit(String id) {
    final item = _runtime.queuedMessages.firstWhere(
      (row) => row['requestId'].toString() == id,
      orElse: () => const <String, dynamic>{},
    );
    if (item.isEmpty) return;
    final message = item['message']?.toString() ?? '';
    if (item['status']?.toString() != 'queued') {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('该排队消息已开始执行，无法编辑')));
      return;
    }
    final attachments = item['attachments'];
    setState(() {
      _editingQueuedMessage = (
        requestId: id,
        attachments: attachments is List
            ? attachments
                  .whereType<Map>()
                  .map((row) => Map<String, dynamic>.from(row))
                  .toList()
            : <Map<String, dynamic>>[],
      );
    });
    _composerController.value = TextEditingValue(
      text: message,
      selection: TextSelection.collapsed(offset: message.length),
    );
  }

  void _cancelQueueEdit() {
    if (_editingQueuedMessage == null) return;
    setState(() => _editingQueuedMessage = null);
    _composerController.clear();
  }

  void _removeEditingAttachment(int index) {
    final editing = _editingQueuedMessage;
    if (editing == null) return;
    final next = [...editing.attachments]..removeAt(index);
    setState(
      () => _editingQueuedMessage = (
        requestId: editing.requestId,
        attachments: next,
      ),
    );
  }

  Future<void> _submitQueueEdit(String text) async {
    final editing = _editingQueuedMessage;
    if (editing == null) return;
    final conversation = _runtime.conversationId;
    try {
      await _runtime.updateQueuedMessage(
        editing.requestId,
        text.trim(),
        attachments: editing.attachments,
      );
      if (!mounted || _runtime.conversationId != conversation) return;
      setState(() => _editingQueuedMessage = null);
      _composerController.clear();
    } catch (error, stackTrace) {
      if (mounted &&
          _runtime.conversationId == conversation &&
          _composerController.text.isEmpty) {
        _composerController.text = text;
      }
      await _showQueueError(
        error,
        stackTrace,
        message: text,
        title: '更新排队消息失败',
      );
    }
  }

  Widget _buildQueueEditBar() {
    final editing = _editingQueuedMessage!;
    final theme = Theme.of(context);
    return Container(
      margin: const EdgeInsets.fromLTRB(12, 0, 12, 6),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: theme.colorScheme.primary.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Row(
        children: [
          Text('正在编辑排队消息', style: theme.textTheme.labelSmall),
          const SizedBox(width: 6),
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  for (var index = 0; index < editing.attachments.length; index++)
                    Padding(
                      padding: const EdgeInsets.only(right: 4),
                      child: InputChip(
                        visualDensity: VisualDensity.compact,
                        label: Text(
                          editing.attachments[index]['name']?.toString() ??
                              '附件',
                        ),
                        onDeleted: () => _removeEditingAttachment(index),
                      ),
                    ),
                ],
              ),
            ),
          ),
          TextButton(onPressed: _cancelQueueEdit, child: const Text('取消编辑')),
        ],
      ),
    );
  }

  void _insertGroupMention(OwnedGroupMember member) {
    final selection = _composerController.selection;
    final start = selection.start < 0
        ? _composerController.text.length
        : selection.start;
    final end = selection.end < 0 ? start : selection.end;
    final value = '@${member.characterName} ';
    _composerController.value = TextEditingValue(
      text: _composerController.text.replaceRange(start, end, value),
      selection: TextSelection.collapsed(offset: start + value.length),
    );
    final mentions = <Map<String, dynamic>>[
      ..._runtime.groupMentions.where(
        (mention) => mention['memberId'] != member.memberId,
      ),
      member.toJson(),
    ];
    _runtime.setGroupMentions(mentions);
  }

  Future<void> _showGroupManager(
    List<CharacterDto> characters,
    String characterId,
  ) async {
    final selected = <String>{};
    var shareHistory = false;
    var busy = false;
    final nameController = TextEditingController(
      text: _runtime.group?.title ?? '',
    );
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (sheetContext) => StatefulBuilder(
        builder: (context, setSheetState) {
          final group = _runtime.group;
          final members = group?.activeMembers ?? const <OwnedGroupMember>[];
          final memberIds = members.map((member) => member.characterId).toSet();
          final available = characters
              .where(
                (character) =>
                    character.id != characterId &&
                    !memberIds.contains(character.id),
              )
              .toList(growable: false);
          final replySource = _runtime.messages
              .where(
                (message) =>
                    message.role == MessageRole.user &&
                    message.status != MessageStatus.sending &&
                    message.status != MessageStatus.error &&
                    !message.id.startsWith('client:'),
              )
              .lastOrNull;
          Future<void> run(Future<void> Function() operation) async {
            setSheetState(() => busy = true);
            try {
              await operation();
              setSheetState(() {});
            } catch (error) {
              if (mounted) {
                ScaffoldMessenger.of(
                  this.context,
                ).showSnackBar(SnackBar(content: Text(error.toString())));
              }
            } finally {
              if (mounted) setSheetState(() => busy = false);
            }
          }

          return Padding(
            padding: EdgeInsets.fromLTRB(
              20,
              18,
              20,
              MediaQuery.viewInsetsOf(context).bottom + 24,
            ),
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    group?.title.trim().isNotEmpty == true
                        ? group!.title
                        : '多角色群聊',
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                  const SizedBox(height: 4),
                  if (group != null)
                    TextField(
                      controller: nameController,
                      enabled: !busy,
                      maxLength: 128,
                      decoration: InputDecoration(
                        labelText: '群聊名称',
                        suffixIcon: IconButton(
                          tooltip: '保存名称',
                          onPressed: busy
                              ? null
                              : () => run(() async {
                                  await _runtime.renameGroup(
                                    nameController.text.trim(),
                                  );
                                }),
                          icon: const Icon(Icons.check),
                        ),
                      ),
                    ),
                  Text(
                    group == null ? '邀请角色后沿用当前会话' : '${members.length} 位角色',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                  const SizedBox(height: 16),
                  for (final member in members)
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: CircleAvatar(
                        backgroundImage: member.characterAvatar.isEmpty
                            ? null
                            : NetworkImage(member.characterAvatar),
                        child: member.characterAvatar.isEmpty
                            ? Text(
                                member.characterName.characters.firstOrNull ??
                                    '?',
                              )
                            : null,
                      ),
                      title: Text(member.characterName),
                      subtitle: Text(
                        member.historyStartSequence > 0 ? '仅可见加入后历史' : '可见完整历史',
                      ),
                      trailing: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          IconButton(
                            tooltip: '点名',
                            onPressed: () {
                              _insertGroupMention(member);
                              Navigator.pop(sheetContext);
                            },
                            icon: const Icon(Icons.alternate_email),
                          ),
                          if (replySource != null)
                            IconButton(
                              tooltip: '让 TA 回复最近消息',
                              onPressed: busy
                                  ? null
                                  : () => run(() async {
                                      await _runtime.requestGroupReply(
                                        member,
                                        sourceMessageId: replySource.id,
                                      );
                                    }),
                              icon: const Icon(Icons.forum_outlined),
                            ),
                          if (members.length > 1)
                            IconButton(
                              tooltip: '移除',
                              onPressed: busy
                                  ? null
                                  : () => run(() async {
                                      await _runtime.removeGroupMember(member);
                                    }),
                              icon: const Icon(Icons.person_remove_outlined),
                            ),
                        ],
                      ),
                    ),
                  if (group != null) ...[
                    const Divider(),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      title: const Text('允许角色互相 @'),
                      subtitle: const Text('角色可邀请另一位成员接话，也可参与多角色讨论'),
                      value: group.allowCharacterMentions,
                      onChanged: busy
                          ? null
                          : (value) => run(() async {
                              await _runtime.updateGroupMentionsEnabled(value);
                            }),
                    ),
                  ],
                  const Divider(),
                  Text('邀请角色', style: Theme.of(context).textTheme.titleSmall),
                  const SizedBox(height: 8),
                  for (final character in available)
                    CheckboxListTile(
                      contentPadding: EdgeInsets.zero,
                      value: selected.contains(character.id),
                      onChanged: busy
                          ? null
                          : (value) {
                              setSheetState(() {
                                if (value == true) {
                                  selected.add(character.id);
                                } else {
                                  selected.remove(character.id);
                                }
                              });
                            },
                      title: Text(character.name),
                      secondary: CircleAvatar(
                        backgroundImage: character.avatar.trim().isEmpty
                            ? null
                            : NetworkImage(character.avatar),
                        child: character.avatar.trim().isEmpty
                            ? Text(character.name.characters.firstOrNull ?? '?')
                            : null,
                      ),
                    ),
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    value: shareHistory,
                    onChanged: busy
                        ? null
                        : (value) =>
                              setSheetState(() => shareHistory = value == true),
                    title: const Text('允许新成员查看加入前历史'),
                  ),
                  const SizedBox(height: 8),
                  FilledButton(
                    onPressed: busy || selected.isEmpty
                        ? null
                        : () => run(() async {
                            await _runtime.inviteGroupMembers(
                              selected
                                  .map(
                                    (id) => <String, dynamic>{
                                      'characterId': id,
                                      'shareHistory': shareHistory,
                                    },
                                  )
                                  .toList(growable: false),
                            );
                            selected.clear();
                          }),
                    child: Text(group == null ? '创建群聊' : '邀请角色'),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    nameController.dispose();
  }

  String _composerDraftKey() {
    final conversationId = _runtime.conversationId?.trim() ?? '';
    if (conversationId.isNotEmpty) return 'conversation:$conversationId';
    final projectId = _runtime.workspace?.projectId.trim() ?? '';
    return projectId.isEmpty ? 'new:recent' : 'new:project:$projectId';
  }

  void _handleComposerChanged() {
    if (_loadingComposerDraft || _activeComposerDraftKey.isEmpty) return;
    _composerDraftTimer?.cancel();
    _composerDraftTimer = Timer(const Duration(milliseconds: 280), () {
      unawaited(_persistComposerDraftNow(_activeComposerDraftKey));
    });
  }

  Future<void> _persistComposerDraftNow(String key, {String? value}) async {
    final normalizedKey = key.trim();
    if (normalizedKey.isEmpty) return;
    final storageKey = 'webchat_draft:$normalizedKey';
    final draft = value ?? _composerController.text;
    final preferences = await SharedPreferences.getInstance();
    if (draft.trim().isEmpty) {
      await preferences.remove(storageKey);
    } else {
      await preferences.setString(storageKey, draft);
    }
  }

  Future<void> _syncComposerDraft() async {
    final nextKey = _composerDraftKey();
    if (nextKey == _activeComposerDraftKey) return;
    final previousKey = _activeComposerDraftKey;
    if (previousKey.isNotEmpty) {
      await _persistComposerDraftNow(previousKey);
    }
    _activeComposerDraftKey = nextKey;
    final preferences = await SharedPreferences.getInstance();
    final draft = preferences.getString('webchat_draft:$nextKey') ?? '';
    if (!mounted) return;
    _loadingComposerDraft = true;
    _composerController.value = TextEditingValue(
      text: draft,
      selection: TextSelection.collapsed(offset: draft.length),
    );
    _loadingComposerDraft = false;
  }

  Future<void> _startRecordedVoice() async {
    if (_voiceRecording) return;
    await _voiceInputSubscription?.cancel();
    await _cleanupVoiceTemp();
    _voiceWriteError = null;
    _voiceWriteStackTrace = null;
    _voicePcmBytes = 0;
    _voiceWriteChain = Future<void>.value();
    try {
      final directory = await Directory.systemTemp.createTemp(
        'amitia-voice-recording-',
      );
      final file = File(
        '${directory.path}/voice-${DateTime.now().microsecondsSinceEpoch}.wav',
      );
      final writer = await file.open(mode: FileMode.write);
      await writer.writeFrom(_wavHeader(0));
      await writer.flush();
      _voiceTempDirectory = directory;
      _voiceTempFile = file;
      _voicePcmWriter = writer;
      _voiceInputSubscription = _realtimeAudio.inputPcm.listen((chunk) {
        if (_voiceWriteError != null) return;
        _voiceWriteChain = _voiceWriteChain
            .then((_) async {
              final currentWriter = _voicePcmWriter;
              if (currentWriter == null) {
                throw StateError('录音临时文件已关闭');
              }
              await currentWriter.writeFrom(chunk);
              _voicePcmBytes += chunk.length;
            })
            .catchError((Object error, StackTrace stackTrace) {
              _voiceWriteError = error;
              _voiceWriteStackTrace = stackTrace;
              unawaited(
                _realtimeAudio.stopCapture().catchError((Object stopError) {
                  if (mounted) amitiaSnackBar(context, '停止录音失败：$stopError');
                }),
              );
              if (mounted) {
                amitiaSnackBar(context, '录音写入磁盘失败：$error\n$stackTrace');
              }
            });
      });
      await _realtimeAudio.startCapture();
      _voiceRecording = true;
    } catch (error) {
      await _voiceInputSubscription?.cancel();
      _voiceInputSubscription = null;
      await _cleanupVoiceTemp();
      if (mounted) amitiaSnackBar(context, '无法开始录音：$error');
    }
  }

  Future<File?> _stopRecordedVoice() async {
    if (!_voiceRecording) return null;
    _voiceRecording = false;
    try {
      await _realtimeAudio.stopCapture();
    } finally {
      await _voiceInputSubscription?.cancel();
      _voiceInputSubscription = null;
      await _voiceWriteChain;
    }
    final writer = _voicePcmWriter;
    final file = _voiceTempFile;
    _voicePcmWriter = null;
    if (_voiceWriteError != null || writer == null || file == null) {
      if (mounted && _voiceWriteError != null) {
        amitiaSnackBar(
          context,
          '录音写入失败：$_voiceWriteError\n${_voiceWriteStackTrace ?? ''}',
        );
      }
      await _cleanupVoiceTemp();
      return null;
    }
    try {
      await writer.setPosition(0);
      await writer.writeFrom(_wavHeader(_voicePcmBytes));
      await writer.flush();
    } finally {
      await writer.close();
    }
    if (_voicePcmBytes == 0) {
      await _cleanupVoiceTemp();
      return null;
    }
    return file;
  }

  Future<void> _cancelRecordedVoice() async {
    await _stopRecordedVoice();
    await _cleanupVoiceTemp();
    if (mounted) amitiaSnackBar(context, '已取消录音');
  }

  Future<void> _finishRecordedVoice({required bool transcribe}) async {
    final wav = await _stopRecordedVoice();
    if (!mounted || wav == null) return;
    try {
      if (transcribe) {
        await _transcribeRecordedVoice(wav);
      } else {
        await _sendRecordedVoice(wav);
      }
    } finally {
      await _cleanupVoiceTemp();
    }
  }

  Future<void> _sendRecordedVoice(File wav) async {
    try {
      final service = await ref.read(artifactServiceProvider.future);
      final artifact = await service.uploadChatFile(
        filePath: wav.path,
        kind: ArtifactKind.audio,
        fileName: 'voice.wav',
        mimeType: 'audio/wav',
      );
      final attachment = ownedAttachmentFromArtifact(
        artifact,
        kind: ArtifactKind.audio.value,
      );
      if (await ref.read(chatServiceProvider).owned.refresh()) {
        final uri = 'amitia://artifacts/${attachment['artifactId']}';
        if (!mounted) return;
        _autoFollowOutput = true;
        await _runtime.sendVoice(
          resourceUri: uri,
          displayUrl: service.contentUrl(attachment['artifactId'] as String),
          fileName: 'voice.wav',
          attachment: attachment,
          mimeType: 'audio/wav',
          durationMs: _pcmDurationMs(wav),
        );
        return;
      }
      if (!mounted) return;
      _autoFollowOutput = true;
      await _runtime.sendVoice(
        resourceUri: 'amitia://artifacts/${attachment['artifactId']}',
        displayUrl: service.contentUrl(attachment['artifactId'] as String),
        fileName: attachment['name'] as String,
        attachment: attachment,
        mimeType: attachment['mimeType'] as String,
        durationMs: _pcmDurationMs(wav),
      );
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '发送语音失败：$error');
    }
  }

  Future<void> _transcribeRecordedVoice(File wav) async {
    final connection = ref.read(backendConnectionProvider).asData?.value;
    if (connection is! BackendConnectionAvailable) {
      if (mounted) amitiaSnackBar(context, '后端未连接，无法转文字');
      return;
    }
    final dio = createAuthenticatedDio(connection.config);
    try {
      final uploadResponse = await dio.post(
        '/api/asr/upload',
        data: FormData.fromMap({
          'audio': await MultipartFile.fromFile(
            wav.path,
            filename: 'voice.wav',
            contentType: DioMediaType.parse('audio/wav'),
          ),
        }),
      );
      final uploadBody = uploadResponse.data;
      final uploadPayload = uploadBody is Map ? uploadBody['data'] : null;
      final audioUrl = uploadPayload is Map
          ? (uploadPayload['url'] ?? '').toString().trim()
          : '';
      if (audioUrl.isEmpty) throw StateError('后端未返回音频地址');

      final submitResponse = await dio.post(
        '/api/asr/submit',
        data: FormData.fromMap({'audioUrl': audioUrl}),
      );
      final submitBody = submitResponse.data;
      final submitPayload = submitBody is Map ? submitBody['data'] : null;
      final taskId = submitPayload is Map
          ? (submitPayload['taskId'] ?? '').toString().trim()
          : '';
      if (taskId.isEmpty) throw StateError('后端未返回识别任务');

      for (var attempt = 0; attempt < 24; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 1200));
        if (!mounted) return;
        final queryResponse = await dio.get(
          '/api/asr/query',
          queryParameters: <String, dynamic>{'taskId': taskId},
        );
        final queryBody = queryResponse.data;
        final queryPayload = queryBody is Map ? queryBody['data'] : null;
        if (queryPayload is! Map) continue;
        final status = (queryPayload['status'] ?? '').toString().toLowerCase();
        final text = (queryPayload['result'] ?? queryPayload['text'] ?? '')
            .toString()
            .trim();
        if (text.isNotEmpty &&
            (status == 'success' ||
                status == 'completed' ||
                status == 'succeeded')) {
          _composerController.text = text;
          _composerController.selection = TextSelection.collapsed(
            offset: text.length,
          );
          if (mounted) amitiaSnackBar(context, '语音已转为文字');
          return;
        }
        if (status == 'failed' || status == 'error') {
          throw StateError('语音识别失败');
        }
      }
      throw StateError('语音识别超时');
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '转文字失败：$error');
    } finally {
      dio.close(force: true);
    }
  }

  Uint8List _wavHeader(int pcmLength, {int sampleRate = 16000}) {
    final header = ByteData(44);
    void ascii(int offset, String value) {
      for (var index = 0; index < value.length; index++) {
        header.setUint8(offset + index, value.codeUnitAt(index));
      }
    }

    ascii(0, 'RIFF');
    header.setUint32(4, 36 + pcmLength, Endian.little);
    ascii(8, 'WAVE');
    ascii(12, 'fmt ');
    header.setUint32(16, 16, Endian.little);
    header.setUint16(20, 1, Endian.little);
    header.setUint16(22, 1, Endian.little);
    header.setUint32(24, sampleRate, Endian.little);
    header.setUint32(28, sampleRate * 2, Endian.little);
    header.setUint16(32, 2, Endian.little);
    header.setUint16(34, 16, Endian.little);
    ascii(36, 'data');
    header.setUint32(40, pcmLength, Endian.little);
    return header.buffer.asUint8List();
  }

  int _pcmDurationMs(File wav) {
    final length = wav.lengthSync();
    if (length <= 44) return 0;
    return ((length - 44) * 1000 / (16000 * 2)).round();
  }

  Future<void> _cleanupVoiceTemp({bool reportErrors = true}) async {
    final writer = _voicePcmWriter;
    _voicePcmWriter = null;
    if (writer != null) {
      try {
        await writer.close();
      } catch (error, stackTrace) {
        if (reportErrors && mounted) {
          amitiaSnackBar(context, '关闭录音文件失败：$error\n$stackTrace');
        }
      }
    }
    final directory = _voiceTempDirectory;
    _voiceTempDirectory = null;
    _voiceTempFile = null;
    _voicePcmBytes = 0;
    _voiceWriteError = null;
    _voiceWriteStackTrace = null;
    if (directory != null) {
      try {
        await directory.delete(recursive: true);
      } on FileSystemException catch (error, stackTrace) {
        if (reportErrors &&
            !error.message.contains('No such file') &&
            mounted) {
          amitiaSnackBar(context, '清理录音临时文件失败：$error\n$stackTrace');
        }
      }
    }
  }

  String _replyExcerpt(ChatMessage message) {
    final content = message.content;
    final fileName = (message.fileName ?? '').trim();
    if (fileName.isNotEmpty && (content.trim().isEmpty || const ['[文件]', '[图片]', '[视频]', '[语音]'].contains(content))) {
      return '${content.trim().isEmpty ? '[文件]' : content} $fileName';
    }
    if (content.trim().isNotEmpty) {
      return content;
    }
    if (fileName.isNotEmpty) {
      return fileName;
    }
    return switch (message.type) {
      MessageType.image => '[图片]',
      MessageType.video => '[视频]',
      MessageType.audio => '[语音]',
      MessageType.file => '[文件]',
      MessageType.emote => '[表情]',
      MessageType.code => '[代码]',
      _ => '[消息]',
    };
  }

  void _setReplyTarget(ChatMessage? message) {
    if (!mounted) return;
    setState(() => _replyTarget = message);
  }

  Future<List<Map<String, dynamic>>> _loadAgentSkills() {
    return ref.read(extensionServiceProvider).agentSkills();
  }

  Future<void> _pickAndSendFile() async {
    await _withArtifactUpload((service) async {
      final artifact = await service.pickAndUploadFile();
      switch (artifact.kind) {
        case ArtifactKind.image:
          await _sendImageArtifact(service, artifact);
          return;
        case ArtifactKind.video:
          await _sendVideoArtifact(service, artifact);
          return;
        case ArtifactKind.audio:
          await _sendAudioArtifact(service, artifact);
          return;
        case ArtifactKind.file:
          await _runtime.sendFile(
            resourceUri: artifact.resourceUri,
            fileName: artifact.filename,
            sizeBytes: artifact.sizeBytes,
            attachment: ownedAttachmentFromArtifact(artifact),
            mimeType: artifact.mimeType,
          );
          return;
      }
    });
  }

  Future<void> _pickAndSendImage(bool camera) async {
    await _withArtifactUpload((service) async {
      final artifact = await service.pickAndUploadImage(
        source: camera ? ImageSource.camera : ImageSource.gallery,
      );
      await _sendImageArtifact(service, artifact);
    });
  }

  Future<void> _pickAndSendVideo(bool camera) async {
    await _withArtifactUpload((service) async {
      final artifact = await service.pickAndUploadVideo(
        source: camera ? ImageSource.camera : ImageSource.gallery,
      );
      await _sendVideoArtifact(service, artifact);
    });
  }

  Future<void> _pickAndSendAudio() async {
    await _withArtifactUpload((service) async {
      final artifact = await service.pickAndUploadAudio();
      await _sendAudioArtifact(service, artifact);
    });
  }

  Future<void> _sendImageArtifact(
    ArtifactService service,
    ArtifactMetadata artifact,
  ) {
    _autoFollowOutput = true;
    return _runtime.sendImage(
      resourceUri: artifact.resourceUri,
      displayUrl: service.contentUrl(artifact.id),
      fileName: artifact.filename,
      attachment: ownedAttachmentFromArtifact(artifact),
      mimeType: artifact.mimeType,
    );
  }

  Future<void> _sendVideoArtifact(
    ArtifactService service,
    ArtifactMetadata artifact,
  ) {
    _autoFollowOutput = true;
    return _runtime.sendVideo(
      resourceUri: artifact.resourceUri,
      displayUrl: service.contentUrl(artifact.id),
      fileName: artifact.filename,
      attachment: ownedAttachmentFromArtifact(artifact),
      mimeType: artifact.mimeType,
      durationMs: artifact.durationMs,
    );
  }

  Future<void> _sendAudioArtifact(
    ArtifactService service,
    ArtifactMetadata artifact,
  ) {
    _autoFollowOutput = true;
    return _runtime.sendVoice(
      resourceUri: artifact.resourceUri,
      displayUrl: service.contentUrl(artifact.id),
      fileName: artifact.filename,
      attachment: ownedAttachmentFromArtifact(artifact),
      mimeType: artifact.mimeType,
      durationMs: artifact.durationMs,
    );
  }

  Future<void> _withArtifactUpload(
    Future<void> Function(ArtifactService service) action,
  ) async {
    try {
      final service = await ref.read(artifactServiceProvider.future);
      await action(service);
    } on ArtifactServiceException catch (error, stackTrace) {
      if (error.message != 'user_cancelled' && mounted) {
        await _showQueueError(error, stackTrace, title: '附件处理失败');
      }
    } catch (error, stackTrace) {
      if (mounted) {
        await _showQueueError(error, stackTrace, title: '附件处理失败');
      }
    }
  }

  Future<Map<String, dynamic>> _uploadProviderBase64(
    ArtifactService service, {
    required String encoded,
    required ArtifactKind kind,
    required String fallbackMimeType,
    required String fallbackFileName,
  }) async {
    var payload = encoded.trim();
    var mimeType = fallbackMimeType;
    if (payload.startsWith('data:')) {
      final comma = payload.indexOf(',');
      if (comma <= 5) {
        throw ArtifactServiceException('invalid_data_uri');
      }
      final header = payload.substring(5, comma);
      if (!header.toLowerCase().contains(';base64')) {
        throw ArtifactServiceException('unsupported_data_uri_encoding');
      }
      final declaredMime = header.split(';').first.trim();
      if (declaredMime.isNotEmpty) mimeType = declaredMime;
      payload = payload.substring(comma + 1);
    }
    payload = payload.replaceAll(RegExp(r'\s+'), '');
    if (payload.isEmpty) throw ArtifactServiceException('empty_base64_payload');

    try {
      final bytes = base64Decode(payload);
      return await uploadOwnedAttachment(
        service,
        bytes,
        kind: kind,
        name: fallbackFileName,
        mimeType: mimeType,
      );
    } on FormatException {
      throw ArtifactServiceException('invalid_base64_payload');
    }
  }

  String? _providerLocalFilePath(Map<dynamic, dynamic> input) {
    for (final key in const ['filePath', 'localPath', 'path', 'fileUri']) {
      final raw = input[key]?.toString().trim() ?? '';
      if (raw.isEmpty) continue;
      final uri = Uri.tryParse(raw);
      final path = uri?.scheme == 'file' ? uri!.toFilePath() : raw;
      if (path.isNotEmpty && File(path).existsSync()) return path;
    }
    return null;
  }

  Future<void> _sendProviderImage(Map<dynamic, dynamic> input) async {
    final encoded = input['imageBase64']?.toString().trim() ?? '';
    final resourceUri = input['resourceUri']?.toString().trim() ?? '';
    final localPath = _providerLocalFilePath(input);
    final text = input['text']?.toString() ?? '';
    final fileName = (input['fileName'] ?? input['filename'] ?? 'image.png')
        .toString();
    final mimeType = (input['mimeType'] ?? 'image/png').toString();
    if (encoded.isEmpty && resourceUri.isEmpty && localPath == null) {
      final camera = input['source']?.toString() == 'camera';
      await _pickAndSendImage(camera);
      return;
    }
    await _withArtifactUpload((service) async {
      if (localPath != null) {
        final artifact = await uploadOwnedAttachmentFile(
          service,
          filePath: localPath,
          name: fileName,
          kind: ArtifactKind.image,
          mimeType: mimeType,
        );
        await _runtime.sendImage(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          text: text,
        );
        return;
      }
      if (encoded.isNotEmpty) {
        final artifact = await _uploadProviderBase64(
          service,
          encoded: encoded,
          kind: ArtifactKind.image,
          fallbackMimeType: mimeType,
          fallbackFileName: fileName,
        );
        await _runtime.sendImage(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          text: text,
        );
        return;
      }
      final artifactId = parseArtifactUri(resourceUri);
      if (artifactId == null) throw StateError('图片来源不是已保存的聊天制品');
      final artifact = ownedAttachmentFromArtifact(
        await service.getMetadata(artifactId),
      );
      await _runtime.sendImage(
        resourceUri: resourceUri,
        displayUrl: service.contentUrl(artifactId),
        fileName: artifact['name'] as String,
        attachment: artifact,
        mimeType: artifact['mimeType'] as String,
        text: text,
      );
    });
  }

  Future<void> _sendProviderVideo(Map<dynamic, dynamic> input) async {
    final encoded = input['videoBase64']?.toString().trim() ?? '';
    final resourceUri = input['resourceUri']?.toString().trim() ?? '';
    final localPath = _providerLocalFilePath(input);
    final text = input['text']?.toString() ?? '';
    final fileName = (input['fileName'] ?? input['filename'] ?? 'video.mp4')
        .toString();
    final mimeType = (input['mimeType'] ?? 'video/mp4').toString();
    final durationMs =
        int.tryParse((input['durationMs'] ?? '0').toString()) ?? 0;
    if (encoded.isEmpty && resourceUri.isEmpty && localPath == null) {
      final camera = input['source']?.toString() == 'camera';
      await _pickAndSendVideo(camera);
      return;
    }
    await _withArtifactUpload((service) async {
      if (localPath != null) {
        final artifact = await uploadOwnedAttachmentFile(
          service,
          filePath: localPath,
          name: fileName,
          kind: ArtifactKind.video,
          mimeType: mimeType,
        );
        await _runtime.sendVideo(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          durationMs: durationMs,
          text: text,
        );
        return;
      }
      if (encoded.isNotEmpty) {
        final artifact = await _uploadProviderBase64(
          service,
          encoded: encoded,
          kind: ArtifactKind.video,
          fallbackMimeType: mimeType,
          fallbackFileName: fileName,
        );
        await _runtime.sendVideo(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          durationMs: durationMs,
          text: text,
        );
        return;
      }
      final artifactId = parseArtifactUri(resourceUri);
      if (artifactId == null) throw StateError('视频来源不是已保存的聊天制品');
      final artifact = ownedAttachmentFromArtifact(
        await service.getMetadata(artifactId),
      );
      await _runtime.sendVideo(
        resourceUri: resourceUri,
        displayUrl: service.contentUrl(artifactId),
        fileName: artifact['name'] as String,
        attachment: artifact,
        mimeType: artifact['mimeType'] as String,
        durationMs: durationMs,
        text: text,
      );
    });
  }

  Future<void> _sendProviderFile(Map<dynamic, dynamic> input) async {
    final resourceUri = input['resourceUri']?.toString().trim() ?? '';
    final localPath = _providerLocalFilePath(input);
    if (resourceUri.isEmpty && localPath == null) {
      await _pickAndSendFile();
      return;
    }
    await _withArtifactUpload((service) async {
      if (localPath != null) {
        final name = (input['fileName'] ?? input['filename'] ?? 'attachment')
            .toString();
        final mimeType = (input['mimeType'] ?? 'application/octet-stream')
            .toString();
        final artifact = await uploadOwnedAttachmentFile(
          service,
          filePath: localPath,
          name: name,
          kind: ArtifactKind.file,
          mimeType: mimeType,
        );
        await _runtime.sendFile(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          fileName: artifact['name'] as String,
          sizeBytes: artifact['sizeBytes'] as int,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
        );
        return;
      }
      final artifactId = parseArtifactUri(resourceUri);
      if (artifactId == null) throw StateError('文件来源不是已保存的聊天制品');
      final artifact = ownedAttachmentFromArtifact(
        await service.getMetadata(artifactId),
      );
      await _runtime.sendFile(
        resourceUri: resourceUri,
        fileName: artifact['name'] as String,
        sizeBytes: artifact['sizeBytes'] as int,
        attachment: artifact,
        mimeType: artifact['mimeType'] as String,
      );
    });
  }

  Future<void> _sendProviderVoice(Map<dynamic, dynamic> input) async {
    final encoded =
        (input['audioBase64'] ?? input['voiceBase64'])?.toString().trim() ?? '';
    final resourceUri = input['resourceUri']?.toString().trim() ?? '';
    final localPath = _providerLocalFilePath(input);
    final text = input['text']?.toString() ?? '';
    if (encoded.isEmpty && resourceUri.isEmpty && localPath == null) {
      if (text.trim().isNotEmpty) {
        _composerController.text = text;
        _composerController.selection = TextSelection.collapsed(
          offset: _composerController.text.length,
        );
        return;
      }
      await _pickAndSendAudio();
      return;
    }
    final fileName = (input['fileName'] ?? input['filename'] ?? 'voice.webm')
        .toString();
    final mimeType = (input['mimeType'] ?? 'audio/webm').toString();
    final durationMs =
        int.tryParse((input['durationMs'] ?? '0').toString()) ?? 0;
    await _withArtifactUpload((service) async {
      if (localPath != null) {
        final artifact = await uploadOwnedAttachmentFile(
          service,
          filePath: localPath,
          name: fileName,
          kind: ArtifactKind.audio,
          mimeType: mimeType,
        );
        await _runtime.sendVoice(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          durationMs: durationMs,
          text: text,
        );
        return;
      }
      if (encoded.isNotEmpty) {
        final artifact = await _uploadProviderBase64(
          service,
          encoded: encoded,
          kind: ArtifactKind.audio,
          fallbackMimeType: mimeType,
          fallbackFileName: fileName,
        );
        await _runtime.sendVoice(
          resourceUri: 'amitia://artifacts/${artifact['artifactId']}',
          displayUrl: service.contentUrl(artifact['artifactId'] as String),
          fileName: artifact['name'] as String,
          attachment: artifact,
          mimeType: artifact['mimeType'] as String,
          durationMs: durationMs,
          text: text,
        );
        return;
      }
      final artifactId = parseArtifactUri(resourceUri);
      if (artifactId == null) throw StateError('语音来源不是已保存的聊天制品');
      final artifact = ownedAttachmentFromArtifact(
        await service.getMetadata(artifactId),
      );
      await _runtime.sendVoice(
        resourceUri: resourceUri,
        displayUrl: service.contentUrl(artifactId),
        fileName: artifact['name'] as String,
        attachment: artifact,
        mimeType: artifact['mimeType'] as String,
        durationMs: durationMs,
        text: text,
      );
    });
  }

  void _onSendCode(String lang, String code) {
    _autoFollowOutput = true;
    unawaited(_runQueueAction(() => _runtime.sendCode(lang, code)));
  }

  bool _shouldShowAssistantIdentity(int index) {
    if (index < 0 || index >= _runtime.messages.length) return false;
    final message = _runtime.messages[index];
    if (message.type == MessageType.systemNotice) return false;
    return shouldShowAssistantIdentity(
      message,
      index > 0 ? _runtime.messages[index - 1] : null,
    );
  }

  bool _shouldCompactBottom(int index) {
    if (index < 0 || index >= _runtime.messages.length) return false;
    return shouldCompactAfterAssistantMessage(
      _runtime.messages[index],
      index + 1 < _runtime.messages.length
          ? _runtime.messages[index + 1]
          : null,
    );
  }

  AmitiaAgentActivity? _toolActivityForEvent(MobileConversationEvent event) {
    if (event.eventType != 'tool.invocation_completed') return null;
    final toolName = (event.payload['toolName'] ?? '').toString().trim();
    if (toolName.isEmpty) return null;
    return AmitiaAgentActivity(
      id: event.id,
      title: toolName,
      status: (event.payload['status'] ?? 'completed').toString(),
      errorCode: (event.payload['errorCode'] ?? '').toString().trim().isEmpty
          ? null
          : event.payload['errorCode'].toString().trim(),
      time: event.timestamp,
    );
  }

  ({
    Map<String, List<AmitiaAgentActivity>> byMessageId,
    List<AmitiaAgentActivity> unpaired,
  })
  _projectAgentActivities(
    List<ChatMessage> messages,
    List<MobileConversationEvent> events,
  ) {
    final byMessageId = <String, List<AmitiaAgentActivity>>{};
    final unpaired = <AmitiaAgentActivity>[];
    for (final event in events) {
      final activity = _toolActivityForEvent(event);
      if (activity == null) continue;

      var latestUserIndex = -1;
      for (var i = 0; i < messages.length; i++) {
        final message = messages[i];
        if (message.role == MessageRole.user &&
            !message.time.isAfter(
              event.timestamp.add(const Duration(seconds: 2)),
            )) {
          latestUserIndex = i;
        }
      }

      var nextUserIndex = messages.length;
      for (var i = latestUserIndex + 1; i < messages.length; i++) {
        if (messages[i].role == MessageRole.user) {
          nextUserIndex = i;
          break;
        }
      }

      ChatMessage? target;
      for (var i = latestUserIndex + 1; i < nextUserIndex; i++) {
        final message = messages[i];
        if (message.role != MessageRole.assistant ||
            message.type == MessageType.systemNotice) {
          continue;
        }
        if (!message.time.isBefore(
          event.timestamp.subtract(const Duration(seconds: 2)),
        )) {
          target = message;
          break;
        }
      }

      if (target == null) {
        unpaired.add(activity);
      } else {
        byMessageId
            .putIfAbsent(target.id, () => <AmitiaAgentActivity>[])
            .add(activity);
      }
    }
    for (final activities in byMessageId.values) {
      activities.sort((a, b) => a.time.compareTo(b.time));
    }
    unpaired.sort((a, b) => a.time.compareTo(b.time));
    return (byMessageId: byMessageId, unpaired: unpaired);
  }

  Future<void> _handleCallOption(
    String characterId,
    String characterName,
    String characterAvatar,
    String mode,
  ) async {
    switch (mode) {
      case 'voice':
        await _startRealtimeCall(
          characterId,
          characterName,
          characterAvatar: characterAvatar,
          mode: RealtimeCallMode.voice,
        );
      case 'video':
        await _startRealtimeCall(
          characterId,
          characterName,
          characterAvatar: characterAvatar,
          mode: RealtimeCallMode.video,
        );
      case 'screen':
        await _startRealtimeCall(
          characterId,
          characterName,
          characterAvatar: characterAvatar,
          mode: RealtimeCallMode.screen,
        );
    }
  }

  Future<void> _startRealtimeCall(
    String characterId,
    String characterName, {
    String characterAvatar = '',
    RealtimeCallMode mode = RealtimeCallMode.voice,
  }) async {
    var conversationId = _runtime.conversationId;
    if (conversationId == null || conversationId.isEmpty) {
      try {
        final created = await _runtime.createRealtimeConversation(
          characterId,
          projectId: _runtime.workspace?.projectId ?? '',
        );
        if (!created) {
          if (mounted) amitiaSnackBar(context, '无法创建语音通话会话');
          return;
        }
        conversationId = _runtime.conversationId;
      } catch (error) {
        if (mounted) amitiaSnackBar(context, '创建会话失败：$error');
        return;
      }
    }
    if (!mounted || conversationId == null || conversationId.isEmpty) return;
    final savedConversation = await Navigator.of(context).push<String>(
      MaterialPageRoute<String>(
        fullscreenDialog: true,
        builder: (_) => RealtimeCallPage(
          conversationId: conversationId!,
          characterId: characterId,
          executionScope: _runtime.realtimeScope,
          historicalRoleId:
              _runtime.messages
                  .where((message) => message.characterId.isNotEmpty)
                  .map((message) => message.characterId)
                  .firstOrNull ??
              '',
          characterName: characterName,
          characterAvatar: characterAvatar,
          initialMode: mode,
        ),
      ),
    );
    if (mounted && savedConversation != null)
      await _runtime.openConversation(
        savedConversation,
        characterId: characterId,
      );
  }

  Future<void> _copyMessage(ChatMessage message) async {
    final text = message.content.trim();
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    if (mounted) amitiaSnackBar(context, '消息已复制');
  }

  Future<void> _editMessage(ChatMessage message) async {
    final controller = TextEditingController(text: message.content);
    String? content;
    try {
      content = await showDialog<String>(
        context: context,
        builder: (dialogContext) {
          String? errorText;
          return StatefulBuilder(
            builder: (context, setDialogState) => AlertDialog(
              title: const Text('修改消息'),
              content: TextField(
                controller: controller,
                autofocus: true,
                minLines: 1,
                maxLines: 8,
                decoration: InputDecoration(
                  labelText: '消息内容',
                  errorText: errorText,
                ),
              ),
              actions: [
                TextButton(
                  onPressed: () => Navigator.of(dialogContext).pop(),
                  child: const Text('取消'),
                ),
                FilledButton(
                  onPressed: () {
                    final value = controller.text.trim();
                    if (value.isEmpty) {
                      setDialogState(() => errorText = '消息内容不能为空');
                      return;
                    }
                    Navigator.of(dialogContext).pop(value);
                  },
                  child: const Text('保存'),
                ),
              ],
            ),
          );
        },
      );
    } finally {
      controller.dispose();
    }
    if (!mounted ||
        content == null ||
        content.trim() == message.content.trim()) {
      return;
    }
    try {
      await _runtime.editMessage(
        message.id,
        content,
        sourceOwnerId: message.sourceOwnerId,
      );
      if (mounted) amitiaSnackBar(context, '消息已修改');
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '修改失败：$error');
    }
  }

  Future<void> _clearCurrentConversation() async {
    final conversationId = _runtime.conversationId?.trim() ?? '';
    if (conversationId.isEmpty) {
      amitiaSnackBar(context, '当前还没有可清空的会话');
      return;
    }
    try {
      await ref.read(chatServiceProvider).deleteMessages(conversationId);
      _runtime.clear();
      ref.invalidate(conversationListProvider);
      if (mounted) amitiaSnackBar(context, '聊天记录已清空');
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '清空失败：$error');
    }
  }

  Future<void> _exportCurrentConversation(String format) async {
    final conversationId = _runtime.conversationId?.trim() ?? '';
    if (conversationId.isEmpty) {
      amitiaSnackBar(context, '当前还没有可导出的会话');
      return;
    }
    try {
      final service = ref.read(chatServiceProvider);
      final value = await service.exportConversation(
        conversationId,
        format: format,
      );
      if (!mounted || _runtime.conversationId != conversationId) return;
      if (value.isNotEmpty) {
        await Clipboard.setData(ClipboardData(text: value));
        if (mounted)
          amitiaSnackBar(
            context,
            service.owned.enabled ? '导出完成，内容已复制' : '导出完成，资源地址已复制',
          );
      } else if (mounted) {
        amitiaSnackBar(context, '导出完成');
      }
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '导出失败：$error');
    }
  }

  void _showExportSheet(BuildContext context) {
    showAmitiaActionSheet<String>(
      context,
      title: '导出聊天记录',
      actions: const [
        AmitiaActionSheetItem(
          icon: Icons.description_outlined,
          label: 'Markdown',
          value: 'markdown',
        ),
        AmitiaActionSheetItem(
          icon: Icons.data_object_outlined,
          label: 'JSON',
          value: 'json',
        ),
      ],
    ).then((format) {
      if (format == null || !mounted) return;
      _exportCurrentConversation(format);
    });
  }

  Future<void> _showProfileSummary(BuildContext context) async {
    final characterId = ref.read(currentCharacterIdProvider).trim();
    final future = ref
        .read(profileServiceProvider)
        .list(characterId: characterId, page: 1, pageSize: 10);
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: context.surfacePrimary,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetContext) => SafeArea(
        child: FractionallySizedBox(
          heightFactor: 0.72,
          child: FutureBuilder<List<ProfileDto>>(
            future: future,
            builder: (context, snapshot) => MobileExtensionSlot(
              slotId: 'chat.profile_summary.panel',
              context: <String, dynamic>{
                'conversationId': _runtime.conversationId ?? '',
                'characterId': characterId,
                'surface': 'profile-summary',
              },
              fallback: _ChatProfileSummarySheet(
                loading: snapshot.connectionState != ConnectionState.done,
                error: snapshot.hasError ? snapshot.error : null,
                profiles: snapshot.data ?? const <ProfileDto>[],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Future<Map<String, dynamic>> _loadChatMemoryContext(
    String conversationId,
    String characterId,
  ) async {
    Future<List<MemoryDto>> loadMemories() async {
      try {
        if (characterId.isEmpty) return const <MemoryDto>[];
        return await ref
            .read(deviceOwnedMemoryServiceProvider)
            .listMemories(
              characterId: characterId,
              page: 1,
              pageSize: 8,
              sort: 'recently_used',
            );
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
        return const <MemoryDto>[];
      }
    }

    Future<List<ProfileDto>> loadProfiles() async {
      try {
        return await ref
            .read(profileServiceProvider)
            .list(characterId: characterId, page: 1, pageSize: 5);
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
        return const <ProfileDto>[];
      }
    }

    Future<Map<String, dynamic>> loadCompression() async {
      try {
        if (conversationId.isEmpty) return const <String, dynamic>{};
        return await ref
                .read(systemServiceProvider)
                .chatCompressionStatus(conversationId) ??
            const <String, dynamic>{};
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
        return const <String, dynamic>{};
      }
    }

    Future<Map<String, dynamic>> loadPipeline() async {
      try {
        return await ref.read(systemServiceProvider).pipelineStatus() ??
            const <String, dynamic>{};
      } catch (error, stackTrace) {
        print("[original-error] $error\n$stackTrace");
        return const <String, dynamic>{};
      }
    }

    final values = await Future.wait<dynamic>([
      loadMemories(),
      loadProfiles(),
      loadCompression(),
      loadPipeline(),
    ]);
    return <String, dynamic>{
      'memories': values[0] as List<MemoryDto>,
      'profiles': values[1] as List<ProfileDto>,
      'compression': values[2] as Map<String, dynamic>,
      'pipeline': values[3] as Map<String, dynamic>,
    };
  }

  Future<void> _showMemoryContext(BuildContext context) async {
    final conversationId = _runtime.conversationId?.trim() ?? '';
    final characterId = ref.read(currentCharacterIdProvider).trim();
    final future = _loadChatMemoryContext(conversationId, characterId);
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: context.surfacePrimary,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetContext) => SafeArea(
        child: FractionallySizedBox(
          heightFactor: 0.78,
          child: FutureBuilder<Map<String, dynamic>>(
            future: future,
            builder: (context, snapshot) {
              final data = snapshot.data ?? const <String, dynamic>{};
              return MobileExtensionSlot(
                slotId: 'chat.memory_context.panel',
                context: <String, dynamic>{
                  'conversationId': conversationId,
                  'characterId': characterId,
                  'surface': 'memory-context',
                },
                fallback: _ChatMemoryContextSheet(
                  loading: snapshot.connectionState != ConnectionState.done,
                  error: snapshot.hasError ? snapshot.error : null,
                  memories:
                      (data['memories'] as List<MemoryDto>?) ??
                      const <MemoryDto>[],
                  profiles:
                      (data['profiles'] as List<ProfileDto>?) ??
                      const <ProfileDto>[],
                  compression:
                      (data['compression'] as Map<String, dynamic>?) ??
                      const <String, dynamic>{},
                  pipeline:
                      (data['pipeline'] as Map<String, dynamic>?) ??
                      const <String, dynamic>{},
                ),
              );
            },
          ),
        ),
      ),
    );
  }

  Future<void> _handleChatAction(int result) async {
    switch (result) {
      case 0:
        _showExportSheet(context);
      case 1:
        await _showProfileSummary(context);
      case 2:
        await _showMemoryContext(context);
      case 3:
        final confirmed = await showAmitiaConfirmDialog(
          context,
          title: '清空聊天记录',
          message: '确定要清空当前聊天记录吗？此操作不可撤销。',
          confirmLabel: '清空',
          isDestructive: true,
        );
        if (confirmed == true && mounted) {
          await _clearCurrentConversation();
        }
    }
  }

  void _goBack(BuildContext context) {
    final router = GoRouter.of(context);
    if (router.canPop()) {
      router.pop();
    } else {
      router.go(AppRoutes.conversations);
    }
  }

  Map<String, dynamic> _providerMessage(ChatMessage message) =>
      _runtime.serializeMessage(message);

  Map<String, FutureOr<dynamic> Function(dynamic)> _providerActions(
    String characterId,
  ) {
    if (_cachedProviderActions != null &&
        _cachedProviderActionsCharacterId == characterId) {
      return _cachedProviderActions!;
    }
    _cachedProviderActionsCharacterId = characterId;
    return _cachedProviderActions =
        <String, FutureOr<dynamic> Function(dynamic)>{
          ConversationUIAction.send: (input) async {
            if (input is Map) {
              final videoBase64 = input['videoBase64']?.toString().trim() ?? '';
              final imageBase64 = input['imageBase64']?.toString().trim() ?? '';
              final mimeType =
                  input['mimeType']?.toString().toLowerCase() ?? '';
              final hasResource = [
                input['resourceUri'],
                input['filePath'],
                input['localPath'],
                input['path'],
                input['fileUri'],
              ].any((value) => (value?.toString().trim() ?? '').isNotEmpty);
              if (videoBase64.isNotEmpty ||
                  hasResource &&
                      (mimeType.startsWith('video/') ||
                          input['videoBase64'] != null)) {
                await _sendProviderVideo(input);
                return null;
              }
              if (imageBase64.isNotEmpty ||
                  hasResource &&
                      (mimeType.startsWith('image/') ||
                          input['imageBase64'] != null)) {
                await _sendProviderImage(input);
                return null;
              }
              if (hasResource &&
                  (mimeType.startsWith('audio/') ||
                      input['audioBase64'] != null ||
                      input['voiceBase64'] != null)) {
                await _sendProviderVoice(input);
                return null;
              }
              if (hasResource && mimeType == 'application/pdf') {
                await _sendProviderFile(input);
                return null;
              }
              final text = input['text']?.toString() ?? '';
              if (text.trim().isNotEmpty) _onSend(text);
              return null;
            }
            final text = input?.toString() ?? '';
            if (text.trim().isNotEmpty) _onSend(text);
            return null;
          },
          ConversationUIAction.retry: (input) {
            final id = input is Map
                ? input['messageId']?.toString()
                : input?.toString();
            final index = _runtime.messages.indexWhere(
              (message) => message.id == id,
            );
            if (index >= 0) _retryMessage(index);
            return null;
          },
          ConversationUIAction.stop: (_) => _runtime.stop(),
          ConversationUIAction.delete: (input) async {
            final id = input is Map
                ? input['messageId']?.toString()
                : input?.toString();
            if (id != null && id.isNotEmpty)
              await _runtime.deleteMessage(
                id,
                sourceOwnerId: input is Map
                    ? input['sourceOwnerId']?.toString()
                    : null,
              );
            return null;
          },
          ConversationUIAction.newConversation: (_) async {
            _runtime.startDraft();
            _routeSyncedConversationId = '';
            context.go(AppRoutes.chat);
            return null;
          },
          ConversationUIAction.openDrawer: (_) => _goBack(context),
          ConversationUIAction.clear: (_) => _clearCurrentConversation(),
          ConversationUIAction.reply: (input) {
            final id = input is Map
                ? input['messageId']?.toString()
                : input?.toString();
            if (id == null || id.isEmpty) return null;
            final message = _runtime.messages
                .where((row) => row.id == id)
                .firstOrNull;
            if (message != null) _setReplyTarget(message);
            return null;
          },
          ConversationUIAction.sendFile: (input) =>
              input is Map ? _sendProviderFile(input) : _pickAndSendFile(),
          ConversationUIAction.sendImage: (input) => input is Map
              ? _sendProviderImage(input)
              : _pickAndSendImage(false),
          ConversationUIAction.sendCode: (input) {
            final row = input is Map ? input : const <String, dynamic>{};
            final language = row['language']?.toString() ?? 'text';
            final code = row['code']?.toString() ?? '';
            if (code.isNotEmpty) _runtime.sendCode(language, code);
            return null;
          },
          ConversationUIAction.sendVoice: (input) =>
              input is Map ? _sendProviderVoice(input) : _pickAndSendAudio(),
          ConversationUIAction.chooseWorkspace: (_) => _showWorkspacePicker(),
          ConversationUIAction.selectWorkspace: (input) async {
            final rawWorkspaceId = input is Map ? input['workspaceId'] : input;
            final workspaceId = rawWorkspaceId?.toString().trim() ?? '';
            if (workspaceId.isEmpty) {
              await _showWorkspacePicker();
              return null;
            }
            WorkspaceMountDto? mount = _recentWorkspaces
                .where((item) => item.id == workspaceId)
                .firstOrNull;
            if (mount == null) {
              await _refreshRecentWorkspaces();
              mount = _recentWorkspaces
                  .where((item) => item.id == workspaceId)
                  .firstOrNull;
            }
            if (mount != null) await _selectWorkspaceMount(mount);
            return null;
          },
          ConversationUIAction.clearWorkspace: (_) => _clearWorkspace(),
          ConversationUIAction.refreshWorkspaces: (_) =>
              _refreshRecentWorkspaces(),
        };
  }

  @override
  Widget build(BuildContext context) {
    if (!_diagnosticLogged) {
      _diagnosticLogged = true;
      debugPrint(
        '[diag] ChatPage build conversation=${_runtime.conversationId} '
        'messages=${_runtime.messages.length}',
      );
    }
    final selectedCharacterId = ref.watch(currentCharacterIdProvider);
    final mobileBackendStatus = ref
        .watch(mobileBackendStatusProvider)
        .valueOrNull;
    final showCenterUnavailable = shouldShowMobileBackendUnavailableBanner(
      mobileBackendStatus,
    );
    final contentTopInset =
        _chatTopBarHeight + (showCenterUnavailable ? 52 : 0);
    final characters =
        ref.watch(characterListProvider).valueOrNull ?? const <CharacterDto>[];
    final modelConfigs =
        ref.watch(modelConfigListProvider).valueOrNull ??
        const <ModelConfigDto>[];
    final selectedModelConfigId = _runtime.modelConfigId > 0
        ? _runtime.modelConfigId
        : int.tryParse(
                modelConfigs
                        .where((model) => model.isActive == 1)
                        .firstOrNull
                        ?.id ??
                    '',
              ) ??
              0;
    final selectedModelConfig = modelConfigs
        .where((model) => int.tryParse(model.id) == selectedModelConfigId)
        .firstOrNull;
    CharacterDto? character = characters
        .where((item) => item.id == selectedCharacterId)
        .firstOrNull;
    character ??= characters.where((item) => item.isActive == 1).firstOrNull;
    character ??= characters.where((item) => item.isDefault).firstOrNull;
    character ??= characters.firstOrNull;
    final characterId = character?.id ?? selectedCharacterId;
    if (characterId.isNotEmpty && characterId != selectedCharacterId) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && ref.read(currentCharacterIdProvider) != characterId) {
          ref.read(currentCharacterIdProvider.notifier).state = characterId;
        }
      });
    }
    if (characterId.isNotEmpty) _runtime.setCharacterId(characterId);
    ref.listen<AsyncValue<MobileBackendStatus>>(mobileBackendStatusProvider, (
      previous,
      next,
    ) {
      final recovered =
          shouldShowMobileBackendUnavailableBanner(previous?.valueOrNull) &&
          !shouldShowMobileBackendUnavailableBanner(next.valueOrNull);
      final conversationId = _runtime.conversationId;
      if (!recovered || conversationId == null || conversationId.isEmpty) {
        return;
      }
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _runtime.conversationId == conversationId) {
          unawaited(
            _runtime.openConversation(conversationId, characterId: characterId),
          );
        }
      });
    });

    final characterName = (character?.name ?? '').trim();
    final avatarInitial = characterName.isNotEmpty
        ? characterName.characters.first
        : 'A';
    final avatarColor =
        '#${context.accentPrimary.toARGB32().toRadixString(16).substring(2)}';
    final spaceProfile = ref.watch(currentSpaceProfileProvider).valueOrNull;
    final userName = (spaceProfile?.displayName ?? '').trim().isEmpty
        ? '我'
        : spaceProfile!.displayName.trim();
    final userInitial = userName.characters.first;
    const userAvatarColor = '#5F6872';
    final lastMessage = _runtime.messages.isEmpty
        ? null
        : _runtime.messages.last;
    final pendingRoleSwitch =
        lastMessage != null &&
        characterId.isNotEmpty &&
        shouldShowRoleSwitch(
          lastMessage,
          ChatMessage(
            id: '__role_switch_pending__',
            characterId: characterId,
            role: MessageRole.assistant,
            type: MessageType.text,
            content: '',
            time: DateTime.now(),
          ),
        );

    final providerContext = _buildProviderContext(
      characterId,
      characterName,
      avatarInitial,
      avatarColor,
      character?.avatar ?? '',
    );
    providerContext['user'] = {
      'name': userName,
      'avatarInitial': userInitial,
      'avatarColor': userAvatarColor,
    };
    providerContext['conversationState'] = _runtime.state;
    providerContext['sending'] = _runtime.sending;
    providerContext['conversationId'] = _runtime.conversationId;
    final providerActions = _providerActions(characterId);

    final uiSnapshot = ref.watch(uiRuntimeProvider).valueOrNull;
    final conversationId = _runtime.conversationId?.trim() ?? '';
    providerContext['sessionId'] = conversationId;
    providerContext['session'] = {
      'id': conversationId,
      'sessionId': conversationId,
      'characterId': characterId,
      'channel': 'mobile',
      'state': _runtime.sending ? 'running' : 'idle',
      'status': _runtime.sending ? 'running' : 'idle',
    };
    providerContext['input'] = {
      'draft': _composerController.text,
      'attachmentIds': <String>[],
      'draftRev': _composerController.text.length,
      'phase': _runtime.sending ? 'sending' : 'plain',
      'occurrences': <Object>[],
      'queue': <Object>[],
    };
    providerContext['model'] = {
      'id': selectedModelConfigId,
      'name': selectedModelConfig?.name ?? '',
      'modelName': selectedModelConfig?.model ?? '',
      'provider': selectedModelConfig?.provider ?? '',
      'reasoningEffort': _runtime.reasoningEffort,
      'reasoningEnabled': _runtime.reasoningEnabled,
      'options': modelConfigs
          .map(
            (model) => <String, dynamic>{
              'id': model.id,
              'name': model.name,
              'modelName': model.model,
              'provider': model.provider,
              'supportsReasoning': model.supportsReasoning,
            },
          )
          .toList(growable: false),
    };
    providerContext['inputActions'] = {
      'insertQuote': (String value, [Object? summary]) {
        final quote = value.trim();
        if (quote.isEmpty) return false;
        final block = quote.split('\n').map((line) => '> $line').join('\n');
        final selection = _composerController.selection.isValid
            ? _composerController.selection
            : TextSelection.collapsed(offset: _composerController.text.length);
        final current = _composerController.text;
        final next =
            '${current.substring(0, selection.start)}$block\n${current.substring(selection.end)}';
        _composerController.value = TextEditingValue(
          text: next,
          selection: TextSelection.collapsed(
            offset: selection.start + block.length + 1,
          ),
        );
        return true;
      },
      'captureInsertion': () {
        final selection = _composerController.selection.isValid
            ? _composerController.selection
            : TextSelection.collapsed(offset: _composerController.text.length);
        return {
          'start': selection.start,
          'end': selection.end,
          'draftRev': _composerController.text.length,
        };
      },
      'insertText': (String value, Map<String, dynamic> span) {
        final current = _composerController.text;
        final start =
            (span['start'] as num?)?.toInt().clamp(0, current.length) ??
            current.length;
        final end =
            (span['end'] as num?)?.toInt().clamp(start, current.length) ??
            start;
        _composerController.value = TextEditingValue(
          text: '${current.substring(0, start)}$value${current.substring(end)}',
          selection: TextSelection.collapsed(offset: start + value.length),
        );
        return true;
      },
      'setDraft': (String value) {
        _composerController.value = TextEditingValue(
          text: value,
          selection: TextSelection.collapsed(offset: value.length),
        );
      },
      'persistDraft': () {},
      'addAttachments': (List<Object?> ids) => false,
      'removeAttachment': (String id) {},
      'pruneAttachments': (List<Object?> ids) {},
      'submit': () {
        final value = _composerController.text.trim();
        if (value.isNotEmpty) _onSend(value);
      },
    };
    final runtimeSessionState = conversationId.isEmpty
        ? null
        : ref
              .watch(clientRuntimeSessionStateProvider(conversationId))
              .valueOrNull;
    bool hasExtensionSlot(String slotId) {
      if (uiSnapshot == null) return false;
      if (uiSnapshot.contributionsForSlot(slotId).isNotEmpty) return true;
      return MobileDynamicRuntime.slotContributions(
        snapshot: uiSnapshot,
        sessionState: runtimeSessionState,
        slotId: slotId,
      ).isNotEmpty;
    }

    bool externalProvider(String capability) {
      final provider = uiSnapshot?.resolve(capability);
      return provider != null && provider.enabled && !provider.builtin;
    }

    final hasSidebarProvider = externalProvider(
      UICapability.conversationSidebar,
    );
    final hasSidebarExtensions = hasExtensionSlot('chat.sidebar.panel');
    final hasOverlayProvider = externalProvider(
      UICapability.conversationOverlay,
    );

    final visibleMessages = _runtime.messages;
    final serializedMessages = visibleMessages
        .map(_providerMessage)
        .toList(growable: false);
    final durableConversationRecords =
        ref
            .watch(conversationUIEventWindowProvider(conversationId))
            .valueOrNull ??
        const <Map<String, dynamic>>[];
    final durableEvents = MobileConversationProjection.durableEvents(
      conversationId: conversationId,
      records: durableConversationRecords,
    );
    final agentActivityProjection = _projectAgentActivities(
      visibleMessages,
      durableEvents,
    );
    String liveAssistantMessageId = '';
    for (final message in visibleMessages.reversed) {
      if (message.role != MessageRole.assistant) continue;
      if (message.status != MessageStatus.queued &&
          message.status != MessageStatus.streaming &&
          message.status != MessageStatus.sending) {
        continue;
      }
      liveAssistantMessageId = message.id;
      break;
    }
    List<AmitiaAgentActivity> activitiesForMessage(ChatMessage message) {
      final mapped = agentActivityProjection.byMessageId[message.id];
      if (mapped != null && mapped.isNotEmpty) return mapped;
      if (message.id == liveAssistantMessageId) {
        return agentActivityProjection.unpaired;
      }
      return const <AmitiaAgentActivity>[];
    }

    final projectionContributions = uiSnapshot == null
        ? const <UIContributionSnapshotEntry>[]
        : <UIContributionSnapshotEntry>[
            ...uiSnapshot.contributionsForSlot('chat.conversation.node'),
            ...MobileDynamicRuntime.conversationNodeContributions(
              snapshot: uiSnapshot,
              sessionState: runtimeSessionState,
            ),
          ];
    final conversationNodes = MobileConversationProjection.assemble(
      events: MobileConversationProjection.mergeEvents([
        MobileConversationProjection.messageEvents(
          conversationId: conversationId,
          messages: serializedMessages,
        ),
        durableEvents,
      ]),
      contributions: projectionContributions,
    );
    final flowItems = <_MobileChatFlowItem>[];
    var nextNode = 0;
    for (var index = 0; index < visibleMessages.length; index++) {
      final message = visibleMessages[index];
      while (nextNode < conversationNodes.length) {
        final node = conversationNodes[nextNode];
        final order = MobileConversationProjection.compareTimeline(
          node.anchorSeq,
          node.anchorTimestamp,
          message.sequence,
          message.time,
        );
        if (order >= 0) break;
        flowItems.add(_MobileChatFlowItem.node(node));
        nextNode++;
      }
      flowItems.add(
        _MobileChatFlowItem.message(message: message, messageIndex: index),
      );
    }
    for (; nextNode < conversationNodes.length; nextNode++) {
      flowItems.add(_MobileChatFlowItem.node(conversationNodes[nextNode]));
    }
    final lastVisibleMessage = visibleMessages.isEmpty
        ? null
        : visibleMessages.last;
    final lastAssistantHasError =
        lastVisibleMessage?.role == MessageRole.assistant &&
        (lastVisibleMessage?.status == MessageStatus.error ||
            lastVisibleMessage!.runtimeErrorDetail.trim().isNotEmpty ||
            lastVisibleMessage.assistantTurn?.items.any(
                  (item) =>
                      item.type == 'error' &&
                      item.status.toLowerCase() != 'interrupted',
                ) ==
                true);
    if (lastAssistantHasError) {
      final messageIndex = flowItems.indexWhere(
        (item) => item.message?.id == lastVisibleMessage!.id,
      );
      if (messageIndex >= 0) {
        flowItems.insert(
          messageIndex + 1,
          _MobileChatFlowItem.error(
            key:
                'error:${lastVisibleMessage!.assistantTurn?.id ?? lastVisibleMessage.id}',
            detail: _messageErrorDetail(lastVisibleMessage),
          ),
        );
      }
    } else if (lastVisibleMessage?.role == MessageRole.user &&
        lastVisibleMessage?.status == MessageStatus.error) {
      final failedMessage = lastVisibleMessage!;
      final messageIndex = flowItems.indexWhere(
        (item) => item.message?.id == failedMessage.id,
      );
      if (messageIndex >= 0) {
        final error = _runtime.lastError;
        final detail = error is ServiceApiException
            ? error.message
            : error?.toString().trim() ?? '';
        flowItems.insert(
          messageIndex + 1,
          _MobileChatFlowItem.error(
            key: 'error:send:${failedMessage.id}',
            detail: detail.isEmpty ? '发送失败' : detail,
            messageIndex: _runtime.messages.indexWhere(
              (candidate) => candidate.id == failedMessage.id,
            ),
          ),
        );
      }
    }

    final showEmptyState = flowItems.isEmpty;
    final showHistoryLoader =
        _runtime.hasMoreHistory || _runtime.isLoadingOlderMessages;
    final flowIndexByKey = <String, int>{
      for (var index = 0; index < flowItems.length; index++)
        flowItems[index].key: index + (showHistoryLoader ? 1 : 0),
    };
    final workspaceName = _runtime.workspace?.workspaceName.trim() ?? '';
    final currentConversationTitle = conversationId.isEmpty
        ? '新对话'
        : _runtime.conversationTitle.trim().isNotEmpty
        ? _runtime.conversationTitle.trim()
        : _runtime.group?.title.trim().isNotEmpty == true
        ? _runtime.group!.title.trim()
        : characterName.isNotEmpty
        ? characterName
        : '新对话';
    final memberRoles =
        _runtime.group?.activeMembers ?? const <OwnedGroupMember>[];
    final roleIDs = memberRoles.isEmpty
        ? <String>[if (characterId.isNotEmpty) characterId]
        : <String>[
            if (characterId.isNotEmpty) characterId,
            ...memberRoles
                .map((member) => member.characterId)
                .where((id) => id != characterId),
          ];
    final roleModelConfigs = roleIDs
        .map((roleId) {
          final member = memberRoles
              .where((item) => item.characterId == roleId)
              .firstOrNull;
          final character = characters
              .where((item) => item.id == roleId)
              .firstOrNull;
          return <String, dynamic>{
            'roleId': roleId,
            'memberId': member?.memberId ?? '',
            'name': member?.characterName ?? character?.name ?? roleId,
            'avatar': member?.characterAvatar ?? character?.avatar ?? '',
            'modelConfigId': character?.modelConfigId ?? 0,
            'reasoningEffort': character?.reasoningEffort ?? '',
            'reasoningEnabled': character?.reasoningEnabled ?? -1,
          };
        })
        .toList(growable: false);

    final conversationComposer = Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (conversationId.isNotEmpty)
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 6),
            child: Row(
              children: [
                for (final member
                    in _runtime.group?.activeMembers ??
                        const <OwnedGroupMember>[])
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: ActionChip(
                      avatar: CircleAvatar(
                        backgroundImage: member.characterAvatar.isEmpty
                            ? null
                            : NetworkImage(member.characterAvatar),
                        child: member.characterAvatar.isEmpty
                            ? Text(
                                member.characterName.characters.firstOrNull ??
                                    '?',
                                style: const TextStyle(fontSize: 10),
                              )
                            : null,
                      ),
                      label: Text('@${member.characterName}'),
                      onPressed: () => _insertGroupMention(member),
                    ),
                  ),
                if (_runtime.group != null)
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: FilterChip(
                      avatar: const Icon(Icons.groups_outlined, size: 16),
                      label: const Text('多角色讨论'),
                      selected: _runtime.groupDiscussionMode,
                      onSelected:
                          _runtime.group!.allowCharacterMentions &&
                              _runtime.group!.activeMembers.length >= 2
                          ? _runtime.setGroupDiscussionMode
                          : null,
                    ),
                  ),
              ],
            ),
          ),
        if (_editingQueuedMessage != null) _buildQueueEditBar(),
        _buildQueuedMessages(),
        UIProviderHost(
          capability: UICapability.conversationComposer,
          context: providerContext,
          actions: providerActions,
          fallback: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              MobileExtensionSlot(
                slotId: 'chat.composer.dock.top',
                context: {...providerContext, 'surface': 'composer-dock-top'},
                actions: providerActions,
              ),
              MobileExtensionSlot(
                slotId: 'chat.composer.hint',
                context: {...providerContext, 'surface': 'composer-hint'},
                actions: providerActions,
              ),
              AmitiaChatInput(
                sendOnEnter: ref.watch(chatInputPreferencesProvider),
                controller: _composerController,
                models: modelConfigs
                    .map(
                      (model) => <String, dynamic>{
                        'id': model.id,
                        'name': model.name,
                        'modelName': model.model,
                        'apiType': model.provider,
                        'supportsReasoning': model.supportsReasoning,
                        'defaultReasoningEffort': model.defaultReasoningEffort,
                      },
                    )
                    .toList(growable: false),
                roleModelConfigs: roleModelConfigs,
                selectedModelId: selectedModelConfigId,
                reasoningEffort: _runtime.reasoningEffort,
                reasoningEnabled: _runtime.reasoningEnabled,
                permissionMode: _runtime.permissionMode,
                supportsReasoning:
                    selectedModelConfig?.supportsReasoning ?? false,
                onModelPreviewChanged: (modelId, effort, enabled) {
                  _runtime.previewModelSettings(modelId, effort, enabled);
                },
                onModelChanged: (modelId, effort, enabled) {
                  _runtime
                      .updateModelSettings(modelId, effort, enabled)
                      .catchError((Object error, StackTrace stackTrace) {
                        print("[original-error] $error\n$stackTrace");
                      });
                },
                onRoleModelPreviewChanged: (roleId, modelId, effort, enabled) {
                  if (roleId == characterId) {
                    _runtime.previewModelSettings(modelId, effort, enabled);
                  }
                },
                onRoleModelChanged: (roleId, modelId, effort, enabled) async {
                  try {
                    final character = characters
                        .where((item) => item.id == roleId)
                        .firstOrNull;
                    if (character == null) {
                      throw StateError('角色已变化，请重新选择');
                    }
                    await ref
                        .read(characterDetailServiceProvider)
                        .updateCharacter(roleId, {
                          'modelConfigId': modelId,
                          'reasoningEffort': effort,
                          'reasoningEnabled': enabled ? 1 : 0,
                        }, roleAuthority: character.roleAuthority);
                    ref.invalidate(characterListProvider);
                    if (roleId == characterId) {
                      _runtime.previewModelSettings(modelId, effort, enabled);
                    }
                  } catch (error, stackTrace) {
                    print('[original-error] $error\n$stackTrace');
                    if (mounted) {
                      amitiaSnackBar(this.context, '角色模型设置保存失败：$error');
                    }
                  }
                },
                onPermissionChanged: (mode) {
                  _runtime.updatePermissionMode(mode).catchError((
                    Object error,
                    StackTrace stackTrace,
                  ) {
                    print("[original-error] $error\n$stackTrace");
                  });
                },
                onSend: _onSend,
                onStop: _runtime.stop,
                generating: _runtime.sending,
                recipientName: characterName,
                workspaceSelector: _buildWorkspaceBar(context),
                onPickFile: _pickAndSendFile,
                onPickImage: _pickAndSendImage,
                onPickVideo: _pickAndSendVideo,
                onSendCode: _onSendCode,
                onLoadAgentSkills: _loadAgentSkills,
                onLoadAgentSkillsPage: (page, query) => ref
                    .read(extensionServiceProvider)
                    .agentSkills(page: page, pageSize: 50, query: query),
                isGroup: _runtime.group != null,
                groupMembers:
                    _runtime.group?.activeMembers
                        .map(
                          (member) => {
                            ...member.toJson(),
                            'characterName': member.characterName,
                          },
                        )
                        .toList() ??
                    const [],
                onGroupMention: (memberId) {
                  final members =
                      _runtime.group?.activeMembers ??
                      const <OwnedGroupMember>[];
                  final selected = memberId == null
                      ? members
                      : members.where((member) => member.memberId == memberId);
                  final mentions = [..._runtime.groupMentions];
                  for (final member in selected) {
                    mentions.removeWhere(
                      (mention) => mention['memberId'] == member.memberId,
                    );
                    mentions.add(member.toJson());
                  }
                  _runtime.setGroupMentions(mentions);
                },
                onStartVoiceRecording: _startRecordedVoice,
                onFinishVoiceRecording: _finishRecordedVoice,
                onCancelVoiceRecording: _cancelRecordedVoice,
                replyPreview: _replyTarget == null
                    ? null
                    : _replyExcerpt(_replyTarget!),
                onCancelReply: () => _setReplyTarget(null),
                extensionActions: MobileExtensionSlot(
                  slotId: 'chat.composer.action',
                  context: {...providerContext, 'surface': 'composer-action'},
                  actions: providerActions,
                ),
                extensionAttachments: MobileExtensionSlot(
                  slotId: 'chat.composer.attachment',
                  context: {
                    ...providerContext,
                    'surface': 'composer-attachment',
                  },
                  actions: providerActions,
                ),
                extensionLeading: MobileExtensionSlot(
                  slotId: 'chat.composer.left',
                  context: {...providerContext, 'surface': 'composer-left'},
                  actions: providerActions,
                ),
                extensionTrailing: MobileExtensionSlot(
                  slotId: 'chat.composer.right',
                  context: {...providerContext, 'surface': 'composer-right'},
                  actions: providerActions,
                ),
                extensionOverlay: MobileExtensionSlot(
                  slotId: 'chat.composer.overlay',
                  context: {...providerContext, 'surface': 'composer-overlay'},
                  actions: providerActions,
                ),
                extensionModel: (fallback) => MobileExtensionSlot(
                  slotId: 'chat.composer.model',
                  context: {...providerContext, 'surface': 'composer-model'},
                  actions: providerActions,
                  fallback: fallback,
                ),
                extensionModelLabel: (fallback) => MobileExtensionSlot(
                  slotId: 'chat.composer.model.label',
                  context: {
                    ...providerContext,
                    'surface': 'composer-model-label',
                  },
                  actions: providerActions,
                  fallback: fallback,
                  declaredBySlotId: 'chat.composer.model',
                ),
                extensionModelOptions: MobileExtensionSlot(
                  slotId: 'chat.composer.model.options',
                  context: {
                    ...providerContext,
                    'surface': 'composer-model-options',
                  },
                  actions: providerActions,
                  declaredBySlotId: 'chat.composer.model',
                ),
                extensionPermission: (fallback) => MobileExtensionSlot(
                  slotId: 'chat.composer.permission',
                  context: {
                    ...providerContext,
                    'surface': 'composer-permission',
                  },
                  actions: providerActions,
                  fallback: fallback,
                ),
              ),
              MobileExtensionSlot(
                slotId: 'chat.composer.dock.bottom',
                context: {
                  ...providerContext,
                  'surface': 'composer-dock-bottom',
                },
                actions: providerActions,
              ),
            ],
          ),
        ),
        MobileExtensionSlot(
          slotId: 'chat.status.item',
          context: {...providerContext, 'surface': 'status'},
          actions: providerActions,
        ),
      ],
    );

    final builtinConversation = AmitiaScaffold(
      key: const ValueKey('chat-scaffold'),
      resizeToAvoidBottomInset: true,
      body: Stack(
        key: const ValueKey('ime-single-scaffold-20260805-0325'),
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            child: FloatingChatComposerLayout(
              composer: conversationComposer,
              onComposerHeightChanged: _scrollToBottom,
              contentBuilder: (context, composerHeight) => Stack(
                children: [
                  Positioned.fill(
                    child: SafeArea(
                      child: Stack(
                        children: [
                          Positioned.fill(
                            child: AnimatedSwitcher(
                                duration: AppMotion.standard,
                                reverseDuration: AppMotion.quick,
                                switchInCurve: AppMotion.enterCurve,
                                switchOutCurve: AppMotion.exitCurve,
                                layoutBuilder:
                                    (currentChild, previousChildren) {
                                      return Stack(
                                        fit: StackFit.expand,
                                        children: [
                                          ...previousChildren,
                                          ?currentChild,
                                        ],
                                      );
                                    },
                                transitionBuilder: (child, animation) {
                                  return FadeTransition(
                                    opacity: animation,
                                    child: child,
                                  );
                                },
                                child: KeyedSubtree(
                                  key: ValueKey<String>(
                                    'conversation-messages:${conversationId.isEmpty ? 'draft' : conversationId}',
                                  ),
                                  child: showEmptyState
                                      ? _buildEmptyChatState(
                                          context,
                                          characterName,
                                          workspaceName,
                                        )
                                      : Scrollbar(
                                          controller: _scrollController,
                                          child: ListView.builder(
                                            controller: _scrollController,
                                            padding: EdgeInsets.fromLTRB(
                                            0,
                                            contentTopInset + 24,
                                            0,
                                            (composerHeight -
                                                        MediaQuery.paddingOf(
                                                          context,
                                                        ).bottom)
                                                    .clamp(
                                                      0.0,
                                                      double.infinity,
                                                    ) +
                                                32,
                                          ),
                                          itemCount:
                                              flowItems.length +
                                              (pendingRoleSwitch ? 1 : 0) +
                                              (showHistoryLoader ? 1 : 0),
                                          findChildIndexCallback: (key) {
                                            if (key is! ValueKey<String>) {
                                              return null;
                                            }
                                            if (pendingRoleSwitch &&
                                                key.value ==
                                                    'role-switch-pending') {
                                              return flowItems.length +
                                                  (showHistoryLoader ? 1 : 0);
                                            }
                                            return flowIndexByKey[key.value];
                                          },
                                          itemBuilder: (context, contentIndex) {
                                            if (showHistoryLoader &&
                                                contentIndex == 0) {
                                              return SizedBox(
                                                height: 56,
                                                child: Center(
                                                  child:
                                                      _runtime
                                                          .isLoadingOlderMessages
                                                      ? const SizedBox(
                                                          width: 18,
                                                          height: 18,
                                                          child:
                                                              CircularProgressIndicator(
                                                                strokeWidth: 2,
                                                              ),
                                                        )
                                                      : Text(
                                                          '正在加载更早消息…',
                                                          style:
                                                              AppTypography.caption(
                                                                context,
                                                              ),
                                                        ),
                                                ),
                                              );
                                            }
                                            final adjustedIndex =
                                                showHistoryLoader
                                                ? contentIndex - 1
                                                : contentIndex;
                                            final pendingRoleSwitchIndex =
                                                flowItems.length;
                                            if (pendingRoleSwitch &&
                                                adjustedIndex ==
                                                    pendingRoleSwitchIndex) {
                                              return AmitiaRoleSwitchDivider(
                                                key: const ValueKey(
                                                  'role-switch-pending',
                                                ),
                                                characterName: characterName,
                                              );
                                            }
                                            final item =
                                                flowItems[adjustedIndex];
                                            if (item.errorDetail != null) {
                                              return KeyedSubtree(
                                                key: ValueKey(item.key),
                                                child: ChatErrorNotice(
                                                  detail: item.errorDetail!,
                                                  onRetry:
                                                      item.messageIndex !=
                                                              null &&
                                                          item.messageIndex! >=
                                                              0 &&
                                                          _runtime.canRetryMessage(
                                                            item.messageIndex!,
                                                          )
                                                      ? () => _retryMessage(
                                                          item.messageIndex!,
                                                        )
                                                      : null,
                                                ),
                                              );
                                            }
                                            if (!item.isMessage) {
                                              final node = item.node!;
                                              return KeyedSubtree(
                                                key: ValueKey(item.key),
                                                child: MobileExtensionSlot(
                                                  slotId:
                                                      'chat.conversation.node',
                                                  contributionId:
                                                      node.contributionId,
                                                  context: {
                                                    ...providerContext,
                                                    'conversationNode': node
                                                        .toJson(),
                                                    'eventType': node.eventType,
                                                  },
                                                  actions: providerActions,
                                                ),
                                              );
                                            }

                                            final index = item.messageIndex!;
                                            final message = item.message!;
                                            final messageCharacter = characters
                                                .where(
                                                  (item) =>
                                                      item.id ==
                                                      message.characterId,
                                                )
                                                .firstOrNull;
                                            final messageCharacterName =
                                                message.characterName
                                                    .trim()
                                                    .isNotEmpty
                                                ? message.characterName.trim()
                                                : messageCharacter?.name
                                                          .trim()
                                                          .isNotEmpty ==
                                                      true
                                                ? messageCharacter!.name.trim()
                                                : message.characterId
                                                      .trim()
                                                      .isEmpty
                                                ? characterName
                                                : '未知角色';
                                            final messageAvatarInitial =
                                                messageCharacterName.isNotEmpty
                                                ? messageCharacterName
                                                      .characters
                                                      .first
                                                : '?';
                                            final isAgentTask =
                                                message.type ==
                                                MessageType.agentTask;
                                            final messagePayload =
                                                _providerMessage(message);
                                            final messageContext =
                                                <String, dynamic>{
                                                  ...providerContext,
                                                  'messageId': message.id,
                                                  'sourceOwnerId':
                                                      message.sourceOwnerId,
                                                  'messageType':
                                                      message.type.name,
                                                  'direction':
                                                      message.role ==
                                                          MessageRole.user
                                                      ? 'outgoing'
                                                      : message.role ==
                                                            MessageRole.system
                                                      ? 'system'
                                                      : 'incoming',
                                                  'senderType':
                                                      message.role ==
                                                          MessageRole.user
                                                      ? 'user'
                                                      : message.role ==
                                                            MessageRole.system
                                                      ? 'system'
                                                      : 'character',
                                                  'extensionType':
                                                      messagePayload['extensionType'] ??
                                                      '',
                                                  'message': messagePayload,
                                                  'messageIndex': index,
                                                };
                                            final builtinMessage = RepaintBoundary(
                                              child: AmitiaMessageBubble(
                                                aiNameEnabled: ref.watch(
                                                  aiNamePreferencesProvider,
                                                ),
                                                aiAvatarEnabled: ref.watch(
                                                  aiAvatarPreferencesProvider,
                                                ),
                                                aiAvatarShape: ref.watch(
                                                  aiAvatarShapeProvider,
                                                ),
                                                userMessageMaterial: ref.watch(
                                                  userMessageMaterialProvider,
                                                ),
                                                message: message,
                                                messageStyle: ref.watch(
                                                  chatAppearancePreferencesProvider,
                                                ),
                                                showAvatar:
                                                    _shouldShowAssistantIdentity(
                                                      index,
                                                    ),
                                                showHeader:
                                                    _shouldShowAssistantIdentity(
                                                      index,
                                                    ),
                                                compactBottom:
                                                    _shouldCompactBottom(index),
                                                avatarInitial:
                                                    messageAvatarInitial,
                                                avatarColor: avatarColor,
                                                avatarCharacterId:
                                                    messageCharacter?.id ??
                                                    (message.characterId
                                                            .trim()
                                                            .isEmpty
                                                        ? characterId
                                                        : message.characterId),
                                                avatarUrl:
                                                    message.characterAvatar
                                                        .trim()
                                                        .isNotEmpty
                                                    ? message.characterAvatar
                                                    : messageCharacter
                                                              ?.avatar ??
                                                          (message.characterId
                                                                  .trim()
                                                                  .isEmpty
                                                              ? character
                                                                        ?.avatar ??
                                                                    ''
                                                              : ''),
                                                characterName:
                                                    messageCharacterName,
                                                userInitial: userInitial,
                                                userAvatarColor:
                                                    userAvatarColor,
                                                userName: userName,
                                                agentActivities:
                                                    activitiesForMessage(
                                                      message,
                                                    ),
                                                extensionImages: (fallback) =>
                                                    MobileExtensionSlot(
                                                      slotId:
                                                          message.role ==
                                                              MessageRole.user
                                                          ? 'chat.message.user.images'
                                                          : 'chat.message.images',
                                                      context: {
                                                        ...messageContext,
                                                        'message':
                                                            messagePayload,
                                                        'surface':
                                                            message.role ==
                                                                MessageRole.user
                                                            ? 'message-user-images'
                                                            : 'message-images',
                                                      },
                                                      actions: providerActions,
                                                      fallback: fallback,
                                                    ),
                                                onRetry:
                                                    _runtime.canRetryMessage(
                                                      index,
                                                    )
                                                    ? () => _retryMessage(index)
                                                    : null,
                                                onReply:
                                                    message.type ==
                                                        MessageType.systemNotice
                                                    ? null
                                                    : () => _setReplyTarget(
                                                        message,
                                                      ),
                                                onCopy:
                                                    message.type ==
                                                            MessageType
                                                                .systemNotice ||
                                                        message.content
                                                            .trim()
                                                            .isEmpty
                                                    ? null
                                                    : () =>
                                                          _copyMessage(message),
                                                onEdit:
                                                    message.role ==
                                                        MessageRole.user
                                                    ? () =>
                                                          _editMessage(message)
                                                    : null,
                                                onAgentTaskTap: isAgentTask
                                                    ? () {
                                                        final taskId =
                                                            message.agentTaskId
                                                                ?.trim() ??
                                                            '';
                                                        context.push(
                                                          taskId.isEmpty
                                                              ? AppRoutes.agent
                                                              : AppRoutes.agentTask(
                                                                  taskId,
                                                                ),
                                                        );
                                                      }
                                                    : null,
                                              ),
                                            );
                                            final messageRenderer =
                                                UIMessageRendererRegistry.resolve(
                                                  uiSnapshot,
                                                  messageType:
                                                      message.type.name,
                                                  role: message.role.name,
                                                );
                                            final providerMessage = UIProviderHost(
                                              capability: UICapability
                                                  .conversationMessageRenderer,
                                              providerId:
                                                  messageRenderer?.providerId,
                                              fallback: builtinMessage,
                                              context: {
                                                ...providerContext,
                                                'message': messagePayload,
                                                'messageIndex': index,
                                              },
                                              actions: providerActions,
                                            );
                                            final slotMessage =
                                                MobileExtensionSlot(
                                                  slotId:
                                                      'chat.message.renderer',
                                                  context: messageContext,
                                                  actions: providerActions,
                                                  fallback: providerMessage,
                                                );
                                            final renderedMessage =
                                                (messageContext['extensionType']
                                                            ?.toString() ??
                                                        '')
                                                    .trim()
                                                    .isEmpty
                                                ? slotMessage
                                                : MobileExtensionSlot(
                                                    slotId:
                                                        'chat.message.custom_renderer',
                                                    context: messageContext,
                                                    actions: providerActions,
                                                    fallback: slotMessage,
                                                  );
                                            final hasAttachment =
                                                (message.resourceUri ?? '')
                                                    .trim()
                                                    .isNotEmpty ||
                                                (message.fileName ?? '')
                                                    .trim()
                                                    .isNotEmpty;
                                            return KeyedSubtree(
                                              key: ValueKey(item.key),
                                              child: Column(
                                                mainAxisSize: MainAxisSize.min,
                                                crossAxisAlignment:
                                                    CrossAxisAlignment.stretch,
                                                children: [
                                                  if (index > 0 &&
                                                      shouldShowRoleSwitch(
                                                        _runtime
                                                            .messages[index -
                                                            1],
                                                        message,
                                                      ))
                                                    AmitiaRoleSwitchDivider(
                                                      characterName:
                                                          messageCharacterName,
                                                    ),
                                                  renderedMessage,
                                                  if (hasAttachment)
                                                    Padding(
                                                      padding:
                                                          const EdgeInsets.fromLTRB(
                                                            52,
                                                            2,
                                                            12,
                                                            2,
                                                          ),
                                                      child: MobileExtensionSlot(
                                                        slotId:
                                                            'chat.message.attachment_renderer',
                                                        context: messageContext,
                                                        actions:
                                                            providerActions,
                                                      ),
                                                    ),
                                                  Padding(
                                                    padding:
                                                        const EdgeInsets.fromLTRB(
                                                          52,
                                                          0,
                                                          12,
                                                          2,
                                                        ),
                                                    child: MobileExtensionSlot(
                                                      slotId:
                                                          'chat.message.badge',
                                                      context: messageContext,
                                                      actions: providerActions,
                                                    ),
                                                  ),
                                                  Padding(
                                                    padding:
                                                        const EdgeInsets.fromLTRB(
                                                          52,
                                                          0,
                                                          12,
                                                          6,
                                                        ),
                                                    child: MobileExtensionSlot(
                                                      slotId:
                                                          'chat.message.action',
                                                      context: messageContext,
                                                      actions: providerActions,
                                                    ),
                                                  ),
                                                ],
                                              ),
                                            );
                                          },
                                        ),
                                        ),
                                ),
                              ),
                          ),
                          _ChatScrollFade(
                            alignment: Alignment.topCenter,
                            begin: Alignment.topCenter,
                            end: Alignment.bottomCenter,
                            color: context.backgroundPrimary,
                            height: _chatTopBarHeight,
                          ),
                          _ChatScrollFade(
                            alignment: Alignment.bottomCenter,
                            begin: Alignment.bottomCenter,
                            end: Alignment.topCenter,
                            color: context.backgroundPrimary,
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          Positioned(
            top: 0,
            left: 0,
            right: 0,
            child: UIProviderHost(
              capability: UICapability.conversationHeader,
              context: providerContext,
              actions: providerActions,
              fallback: _ChatTopBar(
                onBack: () => _goBack(context),
                title: currentConversationTitle,
                currentRoleId: characterId,
                currentRoleName: characterName,
                currentRoleAvatar: character?.avatar ?? '',
                isGroup: _runtime.group != null,
                groupMembers:
                    _runtime.group?.activeMembers ?? const <OwnedGroupMember>[],
                onManageMembers: () =>
                    _showGroupManager(characters, characterId),
                onOpenWorkbench: () => showModalBottomSheet<void>(
                  context: context,
                  isScrollControlled: true,
                  useSafeArea: true,
                  showDragHandle: true,
                  backgroundColor: Theme.of(context).colorScheme.surface,
                  shape: const RoundedRectangleBorder(
                    borderRadius: BorderRadius.vertical(
                      top: Radius.circular(16),
                    ),
                  ),
                  builder: (sheetContext) => SizedBox(
                    height: MediaQuery.sizeOf(sheetContext).height * 0.92,
                    child: WorkbenchPage(
                      characterId: characterId,
                      conversationId: conversationId,
                      onExpand: () {
                        Navigator.of(sheetContext).pop();
                        Navigator.of(context).push(
                          amitiaSlideRoute<void>(
                            builder: (_) => WorkbenchPage(
                              conversationId: conversationId,
                              characterId: characterId,
                              fullscreen: true,
                            ),
                          ),
                        );
                      },
                    ),
                  ),
                ),
                onCallSelected: (mode) => _handleCallOption(
                  characterId,
                  characterName,
                  character?.avatar ?? '',
                  mode,
                ),
                onMoreSelected: _handleChatAction,
                extensionActions: MobileExtensionSlot(
                  slotId: 'chat.header.action',
                  context: {...providerContext, 'surface': 'header'},
                  actions: providerActions,
                ),
                extensionLeading: MobileExtensionSlot(
                  slotId: 'chat.header.leading',
                  context: {...providerContext, 'surface': 'header-leading'},
                  actions: providerActions,
                ),
                extensionLineage: (fallback) => conversationId.isEmpty
                    ? fallback
                    : MobileExtensionSlot(
                      slotId: 'chat.header.lineage',
                      context: {
                        ...providerContext,
                        'surface': 'header-lineage',
                        'lineageSessionId': conversationId,
                        'displayTitle': currentConversationTitle,
                      },
                      actions: providerActions,
                      fallback: fallback,
                    ),
                extensionCorner: MobileExtensionSlot(
                  slotId: 'chat.header.corner',
                  context: {...providerContext, 'surface': 'header-corner'},
                  actions: providerActions,
                ),
              ),
            ),
          ),
          if (showCenterUnavailable)
            Positioned(
              top: MediaQuery.paddingOf(context).top + _chatTopBarHeight,
              left: 12,
              right: 12,
              child: Container(
                key: const ValueKey('chat-center-unavailable'),
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 8,
                ),
                decoration: BoxDecoration(
                  color: Theme.of(context).colorScheme.errorContainer,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: Text(
                  '统筹中心不可达 · 当前仅显示已确认数据\n'
                  '${mobileBackendStatus?.businessCore.message ?? '远端 Core 连接失败'}',
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: AppTypography.caption(context).copyWith(
                    color: Theme.of(context).colorScheme.onErrorContainer,
                  ),
                ),
              ),
            ),
          AgentApprovalGuard(conversationId: _runtime.conversationId ?? ''),
          Positioned(
            top: contentTopInset + 8,
            left: 12,
            right: 12,
            child: RsiTaskTray(key: const ValueKey('chat-rsi-task-tray')),
          ),
          if (_runtime.automationStatus case final status?)
            Positioned.fill(child: AutomationStatusIndicator(status: status)),
          if (hasSidebarProvider || hasSidebarExtensions)
            Positioned(
              top: MediaQuery.paddingOf(context).top + _chatTopBarHeight,
              right: 0,
              bottom: 0,
              child: SizedBox(
                width: MediaQuery.sizeOf(
                  context,
                ).width.clamp(240.0, 360.0).toDouble(),
                child: UIProviderHost(
                  capability: UICapability.conversationSidebar,
                  context: {...providerContext, 'surface': 'sidebar'},
                  actions: providerActions,
                  fallback: MobileExtensionSlot(
                    slotId: 'chat.sidebar.panel',
                    context: {...providerContext, 'surface': 'sidebar'},
                    actions: providerActions,
                  ),
                ),
              ),
            ),
          if (hasOverlayProvider)
            Positioned.fill(
              child: UIProviderHost(
                capability: UICapability.conversationOverlay,
                context: {...providerContext, 'surface': 'overlay'},
                actions: providerActions,
                fallback: const SizedBox.shrink(),
              ),
            ),
        ],
      ),
    );

    return UIProviderHost(
      capability: UICapability.conversationShell,
      fallback: builtinConversation,
      context: providerContext,
      actions: providerActions,
    );
  }
}

const double _chatTopBarHeight = AmitiaAppBar.rootPageToolbarHeight;

class _ChatProfileSummarySheet extends StatelessWidget {
  const _ChatProfileSummarySheet({
    required this.loading,
    required this.error,
    required this.profiles,
  });

  final bool loading;
  final Object? error;
  final List<ProfileDto> profiles;

  String _categoryLabel(String category) {
    const labels = <String, String>{
      'personal_info': '个人信息',
      'preference': '偏好',
      'habit': '习惯',
      'fear': '恐惧',
      'relationship': '关系',
      'health': '健康',
      'plan': '计划',
    };
    return labels[category] ?? (category.isEmpty ? '画像' : category);
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text('用户画像摘要', style: AppTypography.pageTitle(context)),
          const SizedBox(height: 4),
          Text('当前角色可用于上下文注入的用户画像事实', style: AppTypography.caption(context)),
          const SizedBox(height: 16),
          Expanded(
            child: loading
                ? const Center(child: CircularProgressIndicator())
                : error != null
                ? Center(
                    child: Text(
                      '画像加载失败：$error',
                      style: AppTypography.bodySmall(
                        context,
                      ).copyWith(color: context.error),
                      textAlign: TextAlign.center,
                    ),
                  )
                : profiles.isEmpty
                ? Center(
                    child: Text(
                      '暂无画像数据。对话完成后系统会自动提取可用画像。',
                      style: AppTypography.caption(context),
                      textAlign: TextAlign.center,
                    ),
                  )
                : ListView.separated(
                    itemCount: profiles.length,
                    separatorBuilder: (_, _) => const SizedBox(height: 8),
                    itemBuilder: (context, index) {
                      final profile = profiles[index];
                      final confidence = profile.confidence.clamp(0, 100);
                      return AmitiaCard(
                        padding: const EdgeInsets.all(12),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 8,
                                    vertical: 3,
                                  ),
                                  decoration: BoxDecoration(
                                    color: context.accentPrimary.withValues(
                                      alpha: 0.10,
                                    ),
                                    borderRadius: BorderRadius.circular(999),
                                  ),
                                  child: Text(
                                    _categoryLabel(profile.category),
                                    style: AppTypography.label(
                                      context,
                                    ).copyWith(color: context.accentPrimary),
                                  ),
                                ),
                                const Spacer(),
                                Text(
                                  '置信度 $confidence%',
                                  style: AppTypography.label(context).copyWith(
                                    color: confidence >= 80
                                        ? context.success
                                        : context.warning,
                                  ),
                                ),
                              ],
                            ),
                            const SizedBox(height: 8),
                            Text(
                              profile.attributeName.isEmpty
                                  ? '未命名画像'
                                  : profile.attributeName,
                              style: AppTypography.cardTitle(context),
                            ),
                            if (profile.attributeValue.isNotEmpty) ...[
                              const SizedBox(height: 4),
                              Text(
                                profile.attributeValue,
                                style: AppTypography.bodySmall(context),
                              ),
                            ],
                          ],
                        ),
                      );
                    },
                  ),
          ),
        ],
      ),
    );
  }
}

class _ChatMemoryContextSheet extends StatelessWidget {
  const _ChatMemoryContextSheet({
    required this.loading,
    required this.error,
    required this.memories,
    required this.profiles,
    required this.compression,
    required this.pipeline,
  });

  final bool loading;
  final Object? error;
  final List<MemoryDto> memories;
  final List<ProfileDto> profiles;
  final Map<String, dynamic> compression;
  final Map<String, dynamic> pipeline;

  String _memoryTypeLabel(String type) {
    const labels = <String, String>{
      'fact': '事实',
      'preference': '偏好',
      'episodic': '情景',
      'relationship': '关系',
      'custom': '记忆',
    };
    return labels[type] ?? (type.isEmpty ? '记忆' : type);
  }

  int _asInt(dynamic value) {
    if (value is int) return value;
    if (value is num) return value.round();
    return int.tryParse(value?.toString() ?? '') ?? 0;
  }

  Color _pipelineStatusColor(BuildContext context, String status) {
    switch (status) {
      case 'completed':
        return context.success;
      case 'failed':
      case 'cancelled':
        return context.error;
      case 'skipped':
        return context.textTertiary;
      default:
        return context.accentPrimary;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (error != null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text(
            '记忆上下文加载失败：$error',
            style: AppTypography.bodySmall(
              context,
            ).copyWith(color: context.error),
            textAlign: TextAlign.center,
          ),
        ),
      );
    }

    final compressedRounds = _asInt(compression['compressedRounds']);
    final totalRounds = _asInt(compression['totalRounds']);
    final lastCompressedAt =
        compression['lastCompressedAt']?.toString().trim() ?? '';
    final rawLayers = pipeline['layers'];
    final layers = rawLayers is List
        ? rawLayers
              .whereType<Map>()
              .map((row) => Map<String, dynamic>.from(row))
              .toList(growable: false)
        : const <Map<String, dynamic>>[];

    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text('记忆上下文', style: AppTypography.pageTitle(context)),
          const SizedBox(height: 12),
          Expanded(
            child: ListView(
              children: [
                Text(
                  '相关记忆 (${memories.length})',
                  style: AppTypography.sectionTitle(context),
                ),
                const SizedBox(height: 8),
                if (memories.isEmpty)
                  Text('暂无相关记忆', style: AppTypography.caption(context))
                else
                  ...memories.map(
                    (memory) => Padding(
                      padding: const EdgeInsets.only(bottom: 8),
                      child: AmitiaCard(
                        padding: const EdgeInsets.all(12),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Text(
                                  _memoryTypeLabel(memory.memoryType),
                                  style: AppTypography.label(
                                    context,
                                  ).copyWith(color: context.accentPrimary),
                                ),
                                const Spacer(),
                                Text(
                                  '置信度 ${memory.confidence.clamp(0, 100)}%',
                                  style: AppTypography.label(context),
                                ),
                              ],
                            ),
                            if (memory.key.isNotEmpty) ...[
                              const SizedBox(height: 6),
                              Text(
                                memory.key,
                                style: AppTypography.cardTitle(context),
                              ),
                            ],
                            if (memory.value.isNotEmpty) ...[
                              const SizedBox(height: 4),
                              Text(
                                memory.value,
                                style: AppTypography.bodySmall(context),
                              ),
                            ],
                          ],
                        ),
                      ),
                    ),
                  ),
                const SizedBox(height: 12),
                Text(
                  '用户画像 (${profiles.length})',
                  style: AppTypography.sectionTitle(context),
                ),
                const SizedBox(height: 8),
                if (profiles.isEmpty)
                  Text('暂无用户画像', style: AppTypography.caption(context))
                else
                  AmitiaCard(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 6,
                    ),
                    child: Column(
                      children: profiles
                          .map(
                            (profile) => Padding(
                              padding: const EdgeInsets.symmetric(vertical: 7),
                              child: Row(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Expanded(
                                    child: Text(
                                      '${profile.attributeName}: ${profile.attributeValue}',
                                      style: AppTypography.bodySmall(context),
                                    ),
                                  ),
                                  const SizedBox(width: 8),
                                  Text(
                                    '${profile.confidence.clamp(0, 100)}%',
                                    style: AppTypography.label(context)
                                        .copyWith(
                                          color: profile.confidence >= 80
                                              ? context.success
                                              : context.warning,
                                        ),
                                  ),
                                ],
                              ),
                            ),
                          )
                          .toList(growable: false),
                    ),
                  ),
                const SizedBox(height: 18),
                Text('压缩状态', style: AppTypography.sectionTitle(context)),
                const SizedBox(height: 8),
                AmitiaCard(
                  padding: const EdgeInsets.all(12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        '已压缩 $compressedRounds / $totalRounds 轮',
                        style: AppTypography.bodySmall(context),
                      ),
                      if (lastCompressedAt.isNotEmpty) ...[
                        const SizedBox(height: 4),
                        Text(
                          '上次压缩：$lastCompressedAt',
                          style: AppTypography.caption(context),
                        ),
                      ],
                    ],
                  ),
                ),
                const SizedBox(height: 18),
                Text('管线状态', style: AppTypography.sectionTitle(context)),
                const SizedBox(height: 8),
                if (layers.isEmpty)
                  Text('暂无管线状态', style: AppTypography.caption(context))
                else
                  AmitiaCard(
                    padding: const EdgeInsets.all(12),
                    child: Column(
                      children: layers
                          .map((layer) {
                            final status =
                                layer['status']?.toString() ?? 'unknown';
                            final name = layer['name']?.toString() ?? '未命名层';
                            final duration = _asInt(layer['durationMs']);
                            return Padding(
                              padding: const EdgeInsets.symmetric(vertical: 5),
                              child: Row(
                                children: [
                                  Container(
                                    width: 8,
                                    height: 8,
                                    decoration: BoxDecoration(
                                      color: _pipelineStatusColor(
                                        context,
                                        status,
                                      ),
                                      shape: BoxShape.circle,
                                    ),
                                  ),
                                  const SizedBox(width: 8),
                                  Expanded(
                                    child: Text(
                                      name,
                                      style: AppTypography.bodySmall(context),
                                    ),
                                  ),
                                  Text(
                                    '$status · ${duration}ms',
                                    style: AppTypography.label(context),
                                  ),
                                ],
                              ),
                            );
                          })
                          .toList(growable: false),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _ChatScrollFade extends StatelessWidget {
  final Alignment alignment;
  final Alignment begin;
  final Alignment end;
  final Color color;
  final double height;

  const _ChatScrollFade({
    required this.alignment,
    required this.begin,
    required this.end,
    required this.color,
    this.height = 32,
  });

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      child: Align(
        alignment: alignment,
        child: Container(
          width: double.infinity,
          height: height,
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: begin,
              end: end,
              colors: [color, color.withValues(alpha: 0)],
            ),
          ),
        ),
      ),
    );
  }
}

class _ChatTopBar extends StatelessWidget implements PreferredSizeWidget {
  final VoidCallback onBack;
  final VoidCallback onManageMembers;
  final VoidCallback onOpenWorkbench;
  final ValueChanged<String> onCallSelected;
  final ValueChanged<int> onMoreSelected;
  final String title;
  final String currentRoleId;
  final String currentRoleName;
  final String currentRoleAvatar;
  final List<OwnedGroupMember> groupMembers;
  final bool isGroup;
  final Widget? extensionActions;
  final Widget? extensionLeading;
  final Widget? extensionCorner;
  final Widget Function(Widget fallback)? extensionLineage;

  const _ChatTopBar({
    required this.onBack,
    required this.onManageMembers,
    required this.onOpenWorkbench,
    required this.onCallSelected,
    required this.onMoreSelected,
    required this.title,
    required this.currentRoleId,
    required this.currentRoleName,
    required this.currentRoleAvatar,
    required this.groupMembers,
    required this.isGroup,
    this.extensionActions,
    this.extensionLeading,
    this.extensionCorner,
    this.extensionLineage,
  });

  @override
  Size get preferredSize => const Size.fromHeight(_chatTopBarHeight);

  @override
  Widget build(BuildContext context) {
    final background = context.surfacePrimary;
    final backgroundBrightness = ThemeData.estimateBrightnessForColor(
      background,
    );
    return AnnotatedRegion<SystemUiOverlayStyle>(
      value: SystemUiOverlayStyle(
        statusBarColor: Colors.transparent,
        statusBarBrightness: backgroundBrightness,
        statusBarIconBrightness: backgroundBrightness == Brightness.dark
            ? Brightness.light
            : Brightness.dark,
        systemStatusBarContrastEnforced: false,
      ),
      child: ColoredBox(
        color: background,
        child: SafeArea(
          bottom: false,
          child: SizedBox(
            height: _chatTopBarHeight,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12),
              child: Row(
                children: [
                  Tooltip(
                    message: '返回',
                    child: GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTap: onBack,
                      child: const _ChatTopBarButton(
                        icon: AmitiaIconGlyph.back,
                        size: 44,
                        iconSize: 20,
                      ),
                    ),
                  ),
                  const SizedBox(width: 4),
                  if (extensionLeading != null) ...[
                    extensionLeading!,
                    const SizedBox(width: 4),
                  ],
                  Expanded(
                    child: Row(
                      children: [
                        Flexible(
                          child:
                              extensionLineage?.call(
                                Text(
                                  title,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: AppTypography.body(context).copyWith(
                                    fontSize: 16,
                                    fontWeight: FontWeight.w500,
                                  ),
                                ),
                              ) ??
                              Text(
                                title,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: AppTypography.body(context).copyWith(
                                  fontSize: 16,
                                  fontWeight: FontWeight.w500,
                                ),
                              ),
                        ),
                        const SizedBox(width: 8),
                        _ChatHeaderAvatars(
                          isGroup: isGroup,
                          members: groupMembers,
                          roleId: currentRoleId,
                          roleName: currentRoleName,
                          roleAvatar: currentRoleAvatar,
                        ),
                      ],
                    ),
                  ),
                  if (extensionActions != null) ...[
                    ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 120),
                      child: extensionActions!,
                    ),
                    const SizedBox(width: 8),
                  ],
                  AmitiaPopupMenuButton<String>(
                    tooltip: '更多',
                    menuWidth: 220,
                    itemVerticalPadding: 0,
                    itemFontSize: 14.5,
                    itemIconSize: 18,
                    itemHorizontalPadding: 14,
                    itemHorizontalMargin: 0,
                    itemMinHeight: 46,
                    onSelected: (action) {
                      switch (action) {
                        case 'member':
                          onManageMembers();
                        case 'workspace':
                          onOpenWorkbench();
                        case 'video':
                          onCallSelected('video');
                        case 'voice':
                          onCallSelected('voice');
                        case 'screen':
                          onCallSelected('screen');
                        case 'export':
                          onMoreSelected(0);
                        case 'profile':
                          onMoreSelected(1);
                        case 'memory':
                          onMoreSelected(2);
                        case 'clear':
                          onMoreSelected(3);
                      }
                    },
                    itemBuilder: (context) => [
                      PopupMenuItem(
                        value: 'member',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.group_add_outlined,
                          label: isGroup ? '管理群成员' : '添加角色',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'workspace',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.space_dashboard_outlined,
                          label: '工作区',
                        ),
                      ),
                      const PopupMenuDivider(),
                      const PopupMenuItem(
                        value: 'video',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.videocam_outlined,
                          label: '视频通话',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'voice',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.phone_in_talk_outlined,
                          label: '语音通话',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'screen',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.screen_share_outlined,
                          label: '屏幕通话',
                        ),
                      ),
                      const PopupMenuDivider(),
                      const PopupMenuItem(
                        value: 'export',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.file_download_outlined,
                          label: '导出聊天记录',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'profile',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.badge_outlined,
                          label: '用户画像摘要',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'memory',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.psychology_alt_outlined,
                          label: '记忆上下文',
                        ),
                      ),
                      const PopupMenuItem(
                        value: 'clear',
                        child: AmitiaPopupMenuLabel(
                          icon: Icons.cleaning_services_outlined,
                          label: '清空聊天记录',
                        ),
                      ),
                    ],
                    child: _ChatTopBarButton(
                      icon: AmitiaIconGlyph.more,
                      size: 44,
                      iconSize: 22,
                    ),
                  ),
                  if (extensionCorner != null) extensionCorner!,
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _ChatHeaderAvatars extends StatelessWidget {
  const _ChatHeaderAvatars({
    required this.isGroup,
    required this.members,
    required this.roleId,
    required this.roleName,
    required this.roleAvatar,
  });

  final bool isGroup;
  final List<OwnedGroupMember> members;
  final String roleId;
  final String roleName;
  final String roleAvatar;

  @override
  Widget build(BuildContext context) {
    if (!isGroup || members.isEmpty) {
      if (roleName.trim().isEmpty) return const SizedBox.shrink();
      return Semantics(
        image: true,
        label: '当前角色 ${roleName.trim()}',
        child: _ChatHeaderAvatar(
          characterId: roleId,
          name: roleName,
          avatar: roleAvatar,
          size: 24,
        ),
      );
    }
    final visibleMembers = members.take(3).toList(growable: false);
    final remaining = members.length - visibleMembers.length;
    final width = remaining > 0
        ? visibleMembers.length * 14.0 + 22
        : 24 + (visibleMembers.length - 1) * 14.0;
    return Semantics(
      image: true,
      label: '参与角色 ${members.length} 位',
      child: SizedBox(
        width: width,
        height: 24,
        child: Stack(
          clipBehavior: Clip.none,
          children: [
            for (var index = 0; index < visibleMembers.length; index++)
              Positioned(
                left: index * 14,
                child: _ChatHeaderAvatar(
                  characterId: visibleMembers[index].characterId,
                  name: visibleMembers[index].characterName,
                  avatar: visibleMembers[index].characterAvatar,
                  size: 24,
                ),
              ),
            if (remaining > 0)
              Positioned(
                left: visibleMembers.length * 14,
                child: Container(
                  width: 22,
                  height: 22,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: context.surfaceSecondary,
                    shape: BoxShape.circle,
                    border: Border.all(
                      color: context.surfacePrimary,
                      width: 1.5,
                    ),
                  ),
                  child: Text(
                    '+$remaining',
                    style: AppTypography.label(context).copyWith(fontSize: 8),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _ChatHeaderAvatar extends StatelessWidget {
  const _ChatHeaderAvatar({
    required this.characterId,
    required this.name,
    required this.avatar,
    required this.size,
  });

  final String characterId;
  final String name;
  final String avatar;
  final double size;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: size,
      height: size,
      padding: const EdgeInsets.all(1.5),
      decoration: BoxDecoration(
        color: context.surfacePrimary,
        shape: BoxShape.circle,
      ),
      child: CharacterAvatar(
        characterId: characterId,
        avatar: avatar,
        initial: name,
        size: size - 3,
        color: context.accentPrimary,
      ),
    );
  }
}

class _ChatTopBarButton extends StatelessWidget {
  final AmitiaIconGlyph icon;
  final double size;
  final double iconSize;

  const _ChatTopBarButton({
    required this.icon,
    required this.size,
    required this.iconSize,
  });

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: size,
      height: size,
      child: Center(
        child: AmitiaIcon(icon, size: iconSize, color: context.textPrimary),
      ),
    );
  }
}

class _MobileChatFlowItem {
  const _MobileChatFlowItem._({
    required this.key,
    this.message,
    this.messageIndex,
    this.node,
    this.errorDetail,
  });

  factory _MobileChatFlowItem.message({
    required ChatMessage message,
    required int messageIndex,
  }) {
    final renderId = message.renderId;
    final owner =
        renderId.startsWith('mobile-') || renderId.startsWith('request:mobile-')
        ? ''
        : message.sourceOwnerId;
    return _MobileChatFlowItem._(
      key: 'message:$owner:${message.role.name}:$renderId',
      message: message,
      messageIndex: messageIndex,
    );
  }

  factory _MobileChatFlowItem.node(MobileConversationNode node) =>
      _MobileChatFlowItem._(key: 'node:${node.nodeId}', node: node);

  factory _MobileChatFlowItem.error({
    required String key,
    required String detail,
    int? messageIndex,
  }) => _MobileChatFlowItem._(
    key: key,
    errorDetail: detail,
    messageIndex: messageIndex,
  );

  final String key;
  final ChatMessage? message;
  final int? messageIndex;
  final MobileConversationNode? node;
  final String? errorDetail;

  bool get isMessage => message != null;
}

String _messageErrorDetail(ChatMessage message) {
  final turnDetail = _turnErrorDetail(message.assistantTurn);
  if (turnDetail.isNotEmpty) return turnDetail;
  if (message.runtimeErrorDetail.trim().isNotEmpty) {
    return message.runtimeErrorDetail;
  }
  return '';
}

String _turnErrorDetail(AssistantTurnDto? turn) {
  final items =
      turn?.items.where((candidate) => candidate.type == 'error').toList() ??
      const <AssistantTurnItemDto>[];
  if (items.isEmpty) return '';
  final item = items.last;
  dynamic decoded;
  try {
    decoded = jsonDecode(item.resultJson);
  } catch (error, stackTrace) {
    return '${item.content}\n\nresultJson:\n${item.resultJson}\n\n$error\n$stackTrace';
  }
  if (decoded is! Map) {
    return <String>[
      if (item.errorCode.trim().isNotEmpty) 'errorCode: ${item.errorCode}',
      if (item.content.trim().isNotEmpty) item.content,
      if (item.resultJson.trim().isNotEmpty) 'resultJson:\n${item.resultJson}',
    ].join('\n\n');
  }
  final payload = Map<String, dynamic>.from(decoded);
  if (item.errorCode.trim().isNotEmpty && !payload.containsKey('errorCode')) {
    payload['errorCode'] = item.errorCode;
  }
  return formatRuntimeErrorDetail(payload, fallback: item.content);
}
