import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../app/theme/app_radius.dart';
import '../../../../core/widgets/amitia_scaffold.dart';
import '../../../../core/widgets/amitia_icons.dart';
import '../../../../core/widgets/amitia_misc.dart';
import '../../../../core/widgets/amitia_popup_menu.dart';
import '../../../../core/services/providers.dart';
import '../../../../core/models/character.dart';
import '../../../../core/models/conversation.dart';
import '../../../../core/models/project.dart';
import '../../../../core/services/chat_service.dart';
import '../../../../core/services/device_owned_chat_service.dart';
import '../../../chat/presentation/widgets/group_chat_invite_sheet.dart';
import '../../../characters/presentation/widgets/team_create_sheet.dart';
import '../../../chat/runtime/conversation_runtime_controller.dart';
import '../widgets/conversation_list_scroll.dart';
import '../widgets/conversation_list_tile.dart';
import '../widgets/conversation_swipe_tile.dart';
import '../widgets/project_dialogs.dart';
import '../widgets/project_group_tile.dart';
import '../widgets/project_workspace_picker.dart';

class ConversationListPage extends ConsumerStatefulWidget {
  const ConversationListPage({super.key});

  @override
  ConsumerState<ConversationListPage> createState() =>
      _ConversationListPageState();
}

class _ConversationListPageState extends ConsumerState<ConversationListPage> {
  static const _projectModePreferenceKey = 'conversations_project_mode';
  bool _projectMode = false;
  bool _projectBusy = false;
  bool _selecting = false;
  bool _batchBusy = false;
  final Map<String, ConversationDto> _selected = {};
  final _conversationScroll = ScrollController();
  final _projectScroll = ScrollController();
  final Set<String> _expandedProjects = <String>{};
  final _projectPages = <String, _ProjectConversationPaging>{};
  late final bool Function() _backHandler;
  late final ConversationBackHandler _backRegistry;
  late final ProviderSubscription<ConversationRuntimeRegistry>
  _runtimeRegistrySubscription;
  int _lastRuntimeCollectionRevision = 0;
  Timer? _conversationRetryTimer;
  int _conversationRetryAttempt = 0;

  @override
  void initState() {
    super.initState();
    _backHandler = _handleSelectionBack;
    _backRegistry = ref.read(conversationBackHandlerProvider);
    _backRegistry.onBack = _backHandler;
    final runtimeRegistry = ref.read(conversationRuntimeRegistryProvider);
    _lastRuntimeCollectionRevision = runtimeRegistry.collectionRevision;
    _runtimeRegistrySubscription = ref
        .listenManual<ConversationRuntimeRegistry>(
          conversationRuntimeRegistryProvider,
          (previous, next) {
            if (next.collectionRevision == _lastRuntimeCollectionRevision)
              return;
            _lastRuntimeCollectionRevision = next.collectionRevision;
            ref.invalidate(conversationListProvider);
            ref.invalidate(conversationSidebarProvider);
            ref.read(conversationCollectionRevisionProvider.notifier).state++;
          },
        );
    _loadViewMode();
  }

  @override
  void dispose() {
    _conversationRetryTimer?.cancel();
    _conversationScroll.dispose();
    _projectScroll.dispose();
    _runtimeRegistrySubscription.close();
    if (identical(_backRegistry.onBack, _backHandler))
      _backRegistry.onBack = null;
    super.dispose();
  }

  void _scheduleConversationRetry() {
    if (_conversationRetryTimer?.isActive ?? false) return;
    const delays = <Duration>[
      Duration(seconds: 2),
      Duration(seconds: 4),
      Duration(seconds: 8),
      Duration(seconds: 16),
      Duration(seconds: 30),
    ];
    final index = _conversationRetryAttempt.clamp(0, delays.length - 1);
    _conversationRetryAttempt++;
    _conversationRetryTimer = Timer(delays[index], () {
      if (!mounted) return;
      ref.invalidate(conversationListProvider);
      ref.invalidate(conversationSidebarProvider);
    });
  }

  void _cancelConversationRetry() {
    _conversationRetryTimer?.cancel();
    _conversationRetryTimer = null;
    _conversationRetryAttempt = 0;
  }

  void _retryConversations({bool projects = false}) {
    _cancelConversationRetry();
    if (projects) {
      ref.invalidate(conversationSidebarProvider);
    } else {
      ref.invalidate(conversationListProvider);
    }
  }

  bool _handleSelectionBack() {
    if (!_selecting) return false;
    if (!_batchBusy)
      setState(() {
        _selecting = false;
        _selected.clear();
      });
    return true;
  }

  void _toggleSelection(ConversationDto conversation) {
    if (_batchBusy) return;
    setState(() {
      if (_selected.containsKey(conversation.id)) {
        _selected.remove(conversation.id);
      } else {
        _selected[conversation.id] = conversation;
      }
    });
  }

  Future<void> _showBatchMenu(Offset position) async {
    if (_batchBusy) return;
    final conversations = _projectMode
        ? (ref
                  .read(conversationSidebarProvider)
                  .valueOrNull
                  ?.projects
                  .where((project) => project.hiddenAt.isEmpty)
                  .where((project) => _expandedProjects.contains(project.id))
                  .expand(_loadedProjectConversations)
                  .toList() ??
              <ConversationDto>[])
        : (ref.read(conversationListProvider).valueOrNull ??
              <ConversationDto>[]);
    final selectable = {
      for (final row in conversations)
        if (row.archivedAt.isEmpty && !_isChannelConversation(row)) row.id: row,
    };
    final allSelected =
        selectable.isNotEmpty && selectable.keys.every(_selected.containsKey);
    final action = await showAmitiaPopupMenu<String>(
      context: context,
      anchorRect: Rect.fromCenter(center: position, width: 1, height: 1),
      items: [
        PopupMenuItem(
          value: 'all',
          enabled: selectable.isNotEmpty,
          child: AmitiaPopupMenuLabel(
            icon: Icons.select_all,
            label: allSelected ? '取消全选' : '全选',
          ),
        ),
        PopupMenuItem(
          value: 'archive',
          enabled: _selected.isNotEmpty,
          child: const AmitiaPopupMenuLabel(
            icon: Icons.archive_outlined,
            label: '归档',
          ),
        ),
        PopupMenuItem(
          value: 'read',
          enabled: _selected.isNotEmpty,
          child: const AmitiaPopupMenuLabel(
            icon: Icons.mark_chat_read_outlined,
            label: '标为已读',
          ),
        ),
        PopupMenuItem(
          value: 'pin',
          enabled: _selected.isNotEmpty,
          child: const AmitiaPopupMenuLabel(
            icon: Icons.push_pin_outlined,
            label: '置顶',
          ),
        ),
        PopupMenuItem(
          value: 'move',
          enabled: _selected.isNotEmpty,
          child: const AmitiaPopupMenuLabel(
            icon: Icons.drive_file_move_outlined,
            label: '移动到项目',
          ),
        ),
        PopupMenuItem(
          value: 'delete',
          enabled: _selected.isNotEmpty,
          child: const AmitiaPopupMenuLabel(
            icon: Icons.delete_outline,
            label: '删除',
          ),
        ),
      ],
    );
    if (!mounted || action == null) return;
    if (action == 'all') {
      setState(() {
        if (allSelected) {
          for (final id in selectable.keys) {
            _selected.remove(id);
          }
        } else {
          _selected.addAll(selectable);
        }
      });
      return;
    }
    String target = '';
    if (action == 'move') {
      final sidebar = await ref.read(conversationSidebarProvider.future);
      if (!mounted) return;
      final selection = await showProjectPickerSheet(
        context,
        projects: sidebar.projects,
        title: '选择目标项目',
      );
      if (selection == null || !mounted) return;
      target = selection.project?.id ?? '';
    }
    if (action == 'delete') {
      final confirmed = await showAmitiaConfirmDialog(
        context,
        title: '批量删除',
        message: '确定删除选中的 ${_selected.length} 个对话及其聊天记录吗？此操作不可撤销。',
        confirmLabel: '删除',
        isDestructive: true,
      );
      if (confirmed != true || !mounted) return;
    }
    setState(() => _batchBusy = true);
    final failures = <String>[];
    final succeeded = <String>[];
    final service = ref.read(chatServiceProvider);
    for (final row in _selected.values.toList()) {
      try {
        switch (action) {
          case 'archive':
            await service.archiveConversation(
              row.id,
              characterId: row.characterId,
            );
          case 'read':
            await service.markConversationRead(
              row.id,
              lastTerminalTurnSequence: row.lastTerminalTurnSequence,
              characterId: row.characterId,
            );
          case 'pin':
            await service.setConversationPinned(row.id, true);
          case 'move':
            await service.moveConversationToProject(row.id, target);
          case 'delete':
            await service.deleteConversation(
              row.id,
              characterId: row.characterId,
            );
        }
        succeeded.add(row.id);
      } catch (error, stackTrace) {
        failures.add('${row.title}: $error\n$stackTrace');
      }
    }
    if (!mounted) return;
    setState(() {
      _batchBusy = false;
      for (final id in succeeded) {
        _selected.remove(id);
      }
    });
    ref.invalidate(conversationListProvider);
    ref.invalidate(conversationSidebarProvider);
    ref.read(conversationCollectionRevisionProvider.notifier).state++;
    if (failures.isNotEmpty) {
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: Text('完成 ${succeeded.length} 项，失败 ${failures.length} 项'),
          content: SingleChildScrollView(
            child: SelectableText(failures.join('\n\n')),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('关闭'),
            ),
          ],
        ),
      );
    } else {
      amitiaSnackBar(context, '已完成 ${succeeded.length} 项');
    }
  }

  Future<void> _loadViewMode() async {
    final preferences = await SharedPreferences.getInstance();
    final projectMode = preferences.getBool(_projectModePreferenceKey) ?? false;
    if (!mounted) return;
    setState(() => _projectMode = projectMode);
  }

  Future<void> _setProjectMode(bool enabled) async {
    if (_projectMode == enabled) return;
    if (enabled) {
      final confirmed = await showAmitiaConfirmDialog(
        context,
        title: '切换为项目模式',
        message: '消息列表将按项目折叠展示，新建对话、新群聊和新项目会使用项目上下文。',
        confirmLabel: '切换',
      );
      if (confirmed != true || !mounted) return;
      ref.invalidate(conversationSidebarProvider);
    } else {
      final confirmed = await showAmitiaConfirmDialog(
        context,
        title: '切换为消息模式',
        message: '项目将收起，对话会恢复为普通消息列表。项目和其中的对话不会被删除。',
        confirmLabel: '切换',
      );
      if (confirmed != true || !mounted) return;
    }
    setState(() => _projectMode = enabled);
    final preferences = await SharedPreferences.getInstance();
    await preferences.setBool(_projectModePreferenceKey, enabled);
  }

  Future<void> _startNewChat() async {
    var projectId = '';
    if (_projectMode) {
      final sidebar = await ref.read(conversationSidebarProvider.future);
      if (!mounted) return;
      final selection = await showProjectPickerSheet(
        context,
        projects: sidebar.projects,
        title: '选择新对话的项目',
      );
      if (selection == null || !mounted) return;
      projectId = selection.project?.id ?? '';
    }
    var workspace = projectId.isEmpty
        ? null
        : _workspaceBindingForProject(projectId);
    final draftId = ref
        .read(conversationRuntimeRegistryProvider)
        .startDraft(workspace: workspace);
    ref.read(activeConversationIdProvider.notifier).state = '';
    await context.push(
      Uri(
        path: AppRoutes.chat,
        queryParameters: {
          'draftId': draftId,
          if (projectId.isNotEmpty) 'projectId': projectId,
        },
      ).toString(),
    );
  }

  Future<void> _startNewGroupChat() async {
    late final List<CharacterDto> characters;
    try {
      characters = await ref.read(characterListProvider.future);
    } catch (error) {
      if (mounted) {
        amitiaSnackBar(context, '角色加载失败：$error');
      }
      return;
    }
    if (!mounted) return;
    var projects = const <ProjectDto>[];
    try {
      final sidebar = await ref.read(conversationSidebarProvider.future);
      projects = sidebar.projects;
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '项目加载失败：$error');
    }
    if (!mounted) return;
    final result = await createGroupChatWithInvites(
      context,
      ref,
      characters: characters,
      projects: projects,
      showProjectSelector: true,
      projectRequired: _projectMode,
    );
    if (result == null || !mounted) return;
    ref.invalidate(conversationListProvider);
    ref.invalidate(conversationSidebarProvider);
    ref.read(conversationCollectionRevisionProvider.notifier).state++;
    await context.push(
      '${AppRoutes.chat}?conversationId=${Uri.encodeQueryComponent(result.group.conversationId)}&characterId=${Uri.encodeQueryComponent(result.baseRoleId)}',
    );
  }

  @override
  Widget build(BuildContext context) {
    final conversationsAsync = ref.watch(conversationListProvider);
    if (_projectMode) {
      ref.listen(conversationSidebarProvider, (previous, next) {
        if (next.isLoading && previous?.isLoading != true)
          _projectPages.clear();
      });
    }
    final sidebarAsync = _projectMode
        ? ref.watch(conversationSidebarProvider)
        : null;
    final charactersById = <String, CharacterDto>{
      for (final character
          in ref.watch(characterListProvider).valueOrNull ??
              const <CharacterDto>[])
        if (character.id.isNotEmpty) character.id: character,
    };

    return PopScope(
      canPop: !_selecting,
      onPopInvokedWithResult: (didPop, result) {
        if (!didPop) _handleSelectionBack();
      },
      child: AmitiaScaffold(
        handlesSystemBack: false,
        appBar: AmitiaAppBar(
          titleWidget: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                _selecting ? '选择对话' : (_projectMode ? '项目' : '消息'),
                style: AppTypography.pageTitle(context),
              ),
              const SizedBox(width: 2),
              if (!_selecting)
                IconButton(
                  key: const ValueKey('conversation-view-switch'),
                  tooltip: _projectMode ? '切换为消息模式' : '切换为项目模式',
                  visualDensity: VisualDensity.compact,
                  onPressed: () => _setProjectMode(!_projectMode),
                  icon: Icon(
                    Icons.swap_horiz_rounded,
                    size: 21,
                    color: _projectMode
                        ? context.accentPrimary
                        : context.textSecondary,
                  ),
                ),
            ],
          ),
          backgroundColor: context.surfacePrimary,
          toolbarHeight: AmitiaAppBar.rootPageToolbarHeight,
          leading: const SizedBox.shrink(),
          leadingWidth: 0,
          actions: [
            IconButton(
              tooltip: _selecting ? '退出多选' : '批量选择',
              onPressed: _batchBusy
                  ? null
                  : () => setState(() {
                      _selecting = !_selecting;
                      _selected.clear();
                    }),
              icon: Icon(_selecting ? Icons.close : Icons.checklist_rounded),
            ),
            AmitiaPopupMenuButton<_MessageCreateAction>(
              key: const ValueKey('message-create-button'),
              tooltip: '新建',
              icon: const AmitiaIcon(AmitiaIconGlyph.add, size: 21),
              menuWidth: 140,
              itemVerticalPadding: 0,
              itemFontSize: 14.5,
              itemIconSize: 18,
              itemHorizontalPadding: 14,
              itemHorizontalMargin: 0,
              itemMinHeight: 46,
              onSelected: (action) {
                switch (action) {
                  case _MessageCreateAction.chat:
                    _startNewChat();
                  case _MessageCreateAction.group:
                    _startNewGroupChat();
                  case _MessageCreateAction.project:
                    _showCreateProject();
                  case _MessageCreateAction.team:
                    _showCreateTeam();
                }
              },
              itemBuilder: (context) => [
                const PopupMenuItem(
                  value: _MessageCreateAction.chat,
                  child: AmitiaPopupMenuLabel(
                    icon: Icons.add_comment_outlined,
                    label: '新对话',
                  ),
                ),
                const PopupMenuItem(
                  value: _MessageCreateAction.group,
                  child: AmitiaPopupMenuLabel(
                    icon: Icons.group_add_outlined,
                    label: '新群聊',
                  ),
                ),
                const PopupMenuItem(
                  value: _MessageCreateAction.project,
                  child: AmitiaPopupMenuLabel(
                    icon: Icons.create_new_folder_outlined,
                    label: '新项目',
                  ),
                ),
                const PopupMenuItem(
                  value: _MessageCreateAction.team,
                  child: AmitiaPopupMenuLabel(
                    icon: Icons.groups_outlined,
                    label: '新团队',
                  ),
                ),
              ],
            ),
            const SizedBox(width: 4),
          ],
        ),
        body: Column(
          children: [
            Padding(
              key: const ValueKey('message-search-region'),
              padding: EdgeInsets.fromLTRB(
                AppSpacing.pagePadding,
                AppSpacing.md,
                AppSpacing.pagePadding,
                AppSpacing.xs,
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Material(
                      key: const ValueKey('message-search-field'),
                      color: Colors.transparent,
                      child: InkWell(
                        onTap: () => context.push(AppRoutes.conversationSearch),
                        borderRadius: BorderRadius.circular(20),
                        overlayColor: const WidgetStatePropertyAll(
                          Colors.transparent,
                        ),
                        splashFactory: NoSplash.splashFactory,
                        child: Ink(
                          height: 40,
                          decoration: BoxDecoration(
                            color: context.surfacePrimary,
                            borderRadius: BorderRadius.circular(20),
                          ),
                          child: Row(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              AmitiaIcon(
                                AmitiaIconGlyph.search,
                                size: 17,
                                color: context.textTertiary,
                              ),
                              const SizedBox(width: 8),
                              Text(
                                '搜索',
                                style: AppTypography.bodySmall(
                                  context,
                                ).copyWith(color: context.textTertiary),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
            Expanded(
              child: _projectMode
                  ? _buildProjectList(context, sidebarAsync!, charactersById)
                  : _buildConversationList(
                      context,
                      conversationsAsync,
                      charactersById,
                    ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _pagedList({
    required Widget child,
    required ScrollController controller,
    required bool loading,
    bool enabled = true,
  }) {
    final cache = ref.watch(conversationPageCacheProvider);
    return Column(
      children: [
        Expanded(
          child: ConversationListScroll(
            controller: controller,
            enabled:
                enabled &&
                cache.hasMore &&
                !loading &&
                cache.error == null &&
                !_batchBusy,
            onEnd: () {
              if (ref.read(conversationListProvider).isLoading) return;
              ref.read(conversationPageRequestProvider.notifier).state++;
            },
            child: child,
          ),
        ),
        if (cache.error != null)
          Flexible(
            child: SingleChildScrollView(
              padding: EdgeInsets.all(AppSpacing.sm),
              child: SelectableText(
                '${cache.error}\n${cache.stackTrace ?? ''}',
              ),
            ),
          )
        else if (loading)
          const LinearProgressIndicator(),
      ],
    );
  }

  Widget _buildConversationList(
    BuildContext context,
    AsyncValue<List<ConversationDto>> conversationsAsync,
    Map<String, CharacterDto> charactersById,
  ) {
    return conversationsAsync.when(
      skipLoadingOnReload: true,
      loading: () {
        _conversationRetryTimer?.cancel();
        return const Center(child: CircularProgressIndicator());
      },
      error: (err, _) {
        _scheduleConversationRetry();
        return _buildError(err, _retryConversations);
      },
      data: (conversations) {
        _cancelConversationRetry();
        final filtered = conversations
            .where(
              (conversation) =>
                  !_isChannelConversation(conversation) &&
                  conversation.archivedAt.isEmpty,
            )
            .toList();
        filtered.sort(_sortConversations);
        if (filtered.isEmpty &&
            !ref.watch(conversationPageCacheProvider).hasMore) {
          return const AmitiaEmptyState(
            icon: Icons.chat_bubble_outline,
            title: '没有找到对话',
            subtitle: '试试其他关键词，或者新建一个对话',
          );
        }
        return _pagedList(
          controller: _conversationScroll,
          loading: conversationsAsync.isLoading,
          child: Scrollbar(
            controller: _conversationScroll,
            child: ListView.builder(
              controller: _conversationScroll,
              padding: EdgeInsets.only(bottom: AppSpacing.lg),
              itemCount: filtered.length,
              itemBuilder: (context, index) {
              final conversation = filtered[index];
              return ConversationSwipeTile(
                key: ValueKey('conversation-${conversation.id}'),
                pinned: conversation.pinnedAt.trim().isNotEmpty,
                readable: true,
                enabled: !_selecting,
                onPin: () => _setConversationPinned(conversation),
                onArchive: () => _archiveConversation(conversation),
                onMarkRead: () => _markConversationRead(conversation),
                child: ConversationListTile(
                  conversation: conversation,
                  selecting: _selecting,
                  selected: _selected.containsKey(conversation.id),
                  character: charactersById[conversation.characterId],
                  timeText: formatConversationTime(conversation.updatedAt),
                  showDivider: index < filtered.length - 1,
                  onTap: () => _selecting
                      ? _toggleSelection(conversation)
                      : _openConversation(conversation),
                  onLongPressAt: (position) => _selecting
                      ? _showBatchMenu(position)
                      : _showActionsSheet(conversation, position),
                ),
              );
            },
          ),
          ),
        );
      },
    );
  }

  bool _canLoadProject(ProjectDto project) =>
      project.id.isNotEmpty &&
      project.ownerId.isNotEmpty &&
      project.roleId.isNotEmpty;

  List<ConversationDto> _loadedProjectConversations(ProjectDto project) =>
      _projectPages[project.id]?.page?.rows ?? project.conversations;

  Future<void> _loadProjectConversations(ProjectDto project) async {
    if (!_canLoadProject(project)) return;
    final state = _projectPages.putIfAbsent(
      project.id,
      _ProjectConversationPaging.new,
    );
    if (state.loading || state.page != null && state.page!.cursor == null)
      return;
    setState(() {
      state.loading = true;
      state.error = '';
    });
    try {
      final page = await ref
          .read(chatServiceProvider)
          .projectConversationPage(project, cursor: state.page?.cursor);
      if (!mounted || !identical(_projectPages[project.id], state)) return;
      final rows = {
        for (final row in state.page?.rows ?? const <ConversationDto>[])
          row.id: row,
        for (final row in page.rows) row.id: row,
      };
      setState(() {
        state.page = (rows: rows.values.toList(), cursor: page.cursor);
        state.loading = false;
      });
    } catch (error, stackTrace) {
      if (!mounted || !identical(_projectPages[project.id], state)) return;
      setState(() {
        state.loading = false;
        state.error = '$error\n$stackTrace';
      });
    }
  }

  Widget? _projectConversationFooter(
    ProjectDto project,
    _ProjectConversationPaging? state,
  ) {
    if (!_canLoadProject(project)) return null;
    if (state?.error.isNotEmpty == true) {
      return Column(
        children: [
          SelectableText(state!.error),
          TextButton(
            onPressed: () => _loadProjectConversations(project),
            child: const Text('重试'),
          ),
        ],
      );
    }
    if (state?.loading != true &&
        (state?.page == null || state?.page?.cursor != null)) {
      return ConversationListEnd(
        onEnd: () => _loadProjectConversations(project),
      );
    }
    if (state?.loading != true && _loadedProjectConversations(project).isEmpty)
      return null;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Text(
        state?.loading == true ? '加载中～' : '到底啦～',
        textAlign: TextAlign.center,
        style: AppTypography.caption(
          context,
        ).copyWith(color: context.textTertiary),
      ),
    );
  }

  Widget _buildProjectList(
    BuildContext context,
    AsyncValue<ConversationSidebarDto> sidebarAsync,
    Map<String, CharacterDto> charactersById,
  ) {
    return sidebarAsync.when(
      skipLoadingOnReload: true,
      loading: () {
        _conversationRetryTimer?.cancel();
        return const Center(child: CircularProgressIndicator());
      },
      error: (err, _) {
        _scheduleConversationRetry();
        return _buildError(err, () => _retryConversations(projects: true));
      },
      data: (sidebar) {
        _cancelConversationRetry();
        final projects = sidebar.projects
            .where((project) => project.hiddenAt.isEmpty)
            .toList(growable: false);
        projects.sort((a, b) {
          final aPinned = a.pinnedAt.trim().isNotEmpty;
          final bPinned = b.pinnedAt.trim().isNotEmpty;
          if (aPinned != bPinned) return aPinned ? -1 : 1;
          return a.name.compareTo(b.name);
        });
        if (projects.isEmpty) {
          return const AmitiaEmptyState(
            icon: Icons.folder_outlined,
            title: '还没有项目',
            subtitle: '新建项目后，可以把对话和群聊集中到同一个工作区。',
          );
        }
        return Scrollbar(
          controller: _projectScroll,
          child: ListView.builder(
            controller: _projectScroll,
            key: const ValueKey('project-conversation-list'),
            padding: EdgeInsets.only(bottom: AppSpacing.lg),
            itemCount: projects.length,
            itemBuilder: (context, index) {
            final project = projects[index];
            final expanded = _expandedProjects.contains(project.id);
            final pageState = _projectPages[project.id];
            return ProjectGroupTile(
              key: ValueKey('project-${project.id}'),
              project: project,
              expanded: expanded,
              loadedConversations: _loadedProjectConversations(project),
              hasMoreConversations:
                  _canLoadProject(project) &&
                  (pageState?.page == null || pageState?.page?.cursor != null),
              conversationFooter: expanded
                  ? _projectConversationFooter(project, pageState)
                  : null,
              busy: _projectBusy,
              selecting: _selecting,
              selectedIds: _selected.keys.toSet(),
              onToggle: () {
                setState(() {
                  if (expanded) {
                    _expandedProjects.remove(project.id);
                  } else {
                    _expandedProjects.add(project.id);
                  }
                });
                if (!expanded && pageState?.page == null) {
                  unawaited(_loadProjectConversations(project));
                }
              },
              onOpenConversation: (conversation) => _selecting
                  ? _toggleSelection(conversation)
                  : _openConversation(conversation),
              onConversationLongPress: (conversation, position) => _selecting
                  ? _showBatchMenu(position)
                  : _showActionsSheet(conversation, position),
              onConversationPin: _setConversationPinned,
              onConversationArchive: _archiveConversation,
              onConversationMarkRead: _markConversationRead,
              onCreateConversation: () => _startProjectConversation(project),
              onAction: _handleProjectAction,
            );
          },
        ),
        );
      },
    );
  }

  Widget _buildError(Object error, VoidCallback retry) {
    if (error.toString().contains('没有可用角色')) {
      return AmitiaEmptyState(
        icon: Icons.person_add_alt_1_outlined,
        title: '还没有可用角色',
        subtitle: '创建角色后即可开始聊天和创建群聊。',
        actionText: '创建角色',
        onAction: () => context.push(AppRoutes.charactersCreate),
      );
    }
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            AmitiaIcon(
              AmitiaIconGlyph.warning,
              size: 48,
              color: context.textSecondary,
            ),
            const SizedBox(height: 16),
            Text(
              '加载失败: ${error.toString().replaceFirst('Exception: ', '')}',
              style: AppTypography.body(context).copyWith(color: context.error),
              textAlign: TextAlign.center,
            ),
            const SizedBox(height: 16),
            AmitiaButton(label: '重试', onPressed: retry),
          ],
        ),
      ),
    );
  }

  int _sortConversations(ConversationDto a, ConversationDto b) {
    final aPinned = a.pinnedAt.trim().isNotEmpty;
    final bPinned = b.pinnedAt.trim().isNotEmpty;
    if (aPinned != bPinned) return aPinned ? -1 : 1;
    final aTime =
        DateTime.tryParse(a.updatedAt) ??
        DateTime.fromMillisecondsSinceEpoch(0);
    final bTime =
        DateTime.tryParse(b.updatedAt) ??
        DateTime.fromMillisecondsSinceEpoch(0);
    return bTime.compareTo(aTime);
  }

  void _openConversation(ConversationDto conversation) {
    context.push(
      Uri(
        path: AppRoutes.chat,
        queryParameters: {
          'conversationId': conversation.id,
          'characterId': conversation.characterId,
        },
      ).toString(),
    );
  }

  ProjectDto? _projectById(String id) {
    final sidebar = ref.read(conversationSidebarProvider).valueOrNull;
    if (sidebar == null) return null;
    for (final project in <ProjectDto>[
      ...sidebar.projects,
      ...sidebar.removedProjects,
    ]) {
      if (project.id == id) return project;
    }
    return null;
  }

  ConversationWorkspaceDto? _workspaceBindingForProject(String projectId) {
    final project = _projectById(projectId);
    if (project == null ||
        project.readOnly ||
        !project.available ||
        project.hiddenAt.isNotEmpty ||
        project.workspaces.isEmpty) {
      return null;
    }
    final primary = project.workspaces
        .where((workspace) => workspace.id == project.primaryWorkspaceId)
        .firstOrNull;
    if (primary == null) return null;
    return ConversationWorkspaceDto(
      projectId: project.id,
      workspaceId: primary.id,
      deviceId: primary.deviceId,
      workspaceName: project.name,
      workspaceKind: primary.kind,
      rootUri: primary.rootUri,
      workspaces: project.workspaces,
      primaryWorkspaceId: primary.id,
    );
  }

  Future<void> _startProjectConversation(ProjectDto project) async {
    if (project.readOnly ||
        !project.available ||
        project.hiddenAt.isNotEmpty ||
        project.workspaces.isEmpty) {
      amitiaSnackBar(context, '该项目当前不可用于新对话');
      return;
    }
    final workspace = _workspaceBindingForProject(project.id);
    if (workspace == null) {
      amitiaSnackBar(context, '项目主工作区不可用');
      return;
    }
    final draftId = ref
        .read(conversationRuntimeRegistryProvider)
        .startDraft(workspace: workspace);
    ref.read(activeConversationIdProvider.notifier).state = '';
    await context.push(
      Uri(
        path: AppRoutes.chat,
        queryParameters: {'draftId': draftId, 'projectId': project.id},
      ).toString(),
    );
  }

  Future<void> _showCreateProject() async {
    if (_projectBusy) return;
    setState(() => _projectBusy = true);
    try {
      final project = await showCreateProjectSheet(context, ref);
      if (project == null || !mounted) return;
      await _refreshProjectCollections();
      if (!mounted) return;
      setState(() {
        _projectMode = true;
        _expandedProjects.add(project.id);
      });
      final preferences = await SharedPreferences.getInstance();
      await preferences.setBool(_projectModePreferenceKey, true);
      if (!mounted) return;
      amitiaSnackBar(context, '项目已创建');
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '创建项目失败：$error');
    } finally {
      if (mounted) setState(() => _projectBusy = false);
    }
  }

  Future<void> _showCreateTeam() async {
    try {
      final team = await showTeamCreateSheet(context, ref);
      if (team == null || !mounted) return;
      amitiaSnackBar(context, '团队「${team['name'] ?? ''}」已创建');
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '创建团队失败：$error');
    }
  }

  Future<void> _handleProjectAction(ProjectDto project, String action) async {
    if (_projectBusy) return;
    try {
      if (action == 'newChat') {
        await _startProjectConversation(project);
        return;
      }
      if (action == 'rename') {
        await _renameProject(project);
        return;
      }
      if (action == 'addWorkspace') {
        await _addProjectWorkspace(project);
        return;
      }
      if (action == 'pin') {
        setState(() => _projectBusy = true);
        await ref
            .read(chatServiceProvider)
            .updateProject(
              project.id,
              pinned: project.pinnedAt.isEmpty,
              project: project,
            );
        await _refreshProjectCollections();
        return;
      }
      if (action == 'browse') {
        final primary = project.workspaces
            .where((item) => item.id == project.primaryWorkspaceId)
            .firstOrNull;
        if (primary == null) {
          amitiaSnackBar(context, '项目没有可用主工作区');
          return;
        }
        await context.push(
          '${AppRoutes.toolboxFileBrowser}?rootUri=${Uri.encodeQueryComponent(primary.rootUri)}',
        );
        return;
      }
      if (action == 'remove') {
        final confirmed = await showAmitiaConfirmDialog(
          context,
          title: '从消息列表移除',
          message: '项目和其中的对话会被保留，只从项目模式列表中隐藏。',
          confirmLabel: '移除',
          isDestructive: true,
        );
        if (confirmed != true || !mounted) return;
        setState(() => _projectBusy = true);
        await ref
            .read(chatServiceProvider)
            .hideProject(project.id, project: project);
        _expandedProjects.remove(project.id);
        await _refreshProjectCollections();
        return;
      }
      if (action.startsWith('primary:')) {
        final workspaceId = action.substring('primary:'.length);
        if (!project.workspaces.any((item) => item.id == workspaceId)) return;
        setState(() => _projectBusy = true);
        await ref
            .read(chatServiceProvider)
            .updateProject(
              project.id,
              primaryWorkspaceId: workspaceId,
              project: project,
            );
        await _refreshProjectCollections();
        return;
      }
      if (action.startsWith('removeWorkspace:')) {
        final workspaceId = action.substring('removeWorkspace:'.length);
        final workspace = project.workspaces
            .where((item) => item.id == workspaceId)
            .firstOrNull;
        if (workspace == null) return;
        final confirmed = await showAmitiaConfirmDialog(
          context,
          title: '移除工作区',
          message: '确定从项目「${project.name}」移除工作区「${workspace.name}」吗？',
          confirmLabel: '移除',
          isDestructive: true,
        );
        if (confirmed != true || !mounted) return;
        final remaining = project.workspaces
            .where((item) => item.id != workspaceId)
            .toList(growable: false);
        setState(() => _projectBusy = true);
        await ref
            .read(chatServiceProvider)
            .updateProject(
              project.id,
              workspaces: remaining,
              primaryWorkspaceId: project.primaryWorkspaceId == workspaceId
                  ? (remaining.firstOrNull?.id ?? '')
                  : project.primaryWorkspaceId,
              project: project,
            );
        await _refreshProjectCollections();
      }
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '项目操作失败：$error');
    } finally {
      if (mounted && _projectBusy) setState(() => _projectBusy = false);
    }
  }

  Future<void> _renameProject(ProjectDto project) async {
    final controller = TextEditingController(text: project.name);
    final name = await showDialog<String>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: dialogContext.surfacePrimary,
        shape: RoundedRectangleBorder(borderRadius: AppRadius.brMedium),
        title: Text('重命名项目', style: AppTypography.cardTitle(dialogContext)),
        content: AmitiaTextField(controller: controller, hintText: '输入新的项目名称'),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('取消'),
          ),
          TextButton(
            onPressed: () {
              final value = controller.text.trim();
              if (value.isNotEmpty) Navigator.of(dialogContext).pop(value);
            },
            child: const Text('保存'),
          ),
        ],
      ),
    );
    controller.dispose();
    if (name == null || name == project.name || !mounted) return;
    setState(() => _projectBusy = true);
    try {
      await ref
          .read(chatServiceProvider)
          .updateProject(project.id, name: name, project: project);
      await _refreshProjectCollections();
      if (mounted) amitiaSnackBar(context, '项目已重命名');
    } finally {
      if (mounted) setState(() => _projectBusy = false);
    }
  }

  Future<void> _addProjectWorkspace(ProjectDto project) async {
    setState(() => _projectBusy = true);
    try {
      final mount = await pickAndRegisterProjectWorkspace(ref);
      if (mount == null || !mounted) return;
      if (project.workspaces.any((item) => item.id == mount.id)) {
        throw StateError('该工作区已属于当前项目');
      }
      final expected = await ref
          .read(chatServiceProvider)
          .owned
          .data('memory', characterId: project.roleId);
      final scope = Map<String, dynamic>.from(
        expected['executionScope'] as Map,
      );
      final deviceId = (scope['targetDeviceId'] ?? '').toString().trim();
      if (deviceId.isEmpty) throw StateError('无法确认工作区所属设备');
      final workspace = ProjectWorkspaceDto(
        id: mount.id,
        deviceId: deviceId,
        name: mount.name.trim().isEmpty ? '工作目录' : mount.name.trim(),
        kind: mount.kind,
        rootUri: mount.rootUri,
        readOnly: mount.readOnly,
      );
      await ref
          .read(chatServiceProvider)
          .updateProject(
            project.id,
            workspaces: <ProjectWorkspaceDto>[...project.workspaces, workspace],
            primaryWorkspaceId: project.primaryWorkspaceId.isEmpty
                ? workspace.id
                : project.primaryWorkspaceId,
            project: project,
          );
      await _refreshProjectCollections();
      if (mounted) amitiaSnackBar(context, '副工作区已添加');
    } finally {
      if (mounted) setState(() => _projectBusy = false);
    }
  }

  Future<void> _refreshProjectCollections() async {
    ref.invalidate(conversationListProvider);
    ref.invalidate(conversationSidebarProvider);
    ref.read(conversationCollectionRevisionProvider.notifier).state++;
    await ref.read(conversationSidebarProvider.future);
  }

  Future<void> _showActionsSheet(ConversationDto conv, Offset position) async {
    final action = await showAmitiaPopupMenu<String>(
      context: context,
      anchorRect: Rect.fromCenter(center: position, width: 1, height: 1),
      items: [
        const PopupMenuItem(
          value: 'rename',
          child: AmitiaPopupMenuLabel(icon: Icons.edit_outlined, label: '重命名'),
        ),
        PopupMenuItem(
          value: 'pin',
          child: AmitiaPopupMenuLabel(
            icon: Icons.push_pin_outlined,
            label: conv.pinnedAt.trim().isEmpty ? '置顶' : '取消置顶',
          ),
        ),
        const PopupMenuItem(
          value: 'archive',
          child: AmitiaPopupMenuLabel(
            icon: Icons.archive_outlined,
            label: '归档',
          ),
        ),
        const PopupMenuItem(
          value: 'read',
          child: AmitiaPopupMenuLabel(
            icon: Icons.mark_chat_read_outlined,
            label: '标为已读',
          ),
        ),
        const PopupMenuItem(
          value: 'select',
          child: AmitiaPopupMenuLabel(
            icon: Icons.checklist_rounded,
            label: '多选',
          ),
        ),
        PopupMenuItem(
          value: 'move',
          child: AmitiaPopupMenuLabel(
            icon: Icons.drive_file_move_outline,
            label: conv.projectId.isEmpty ? '移动到项目' : '调整所属项目',
          ),
        ),
        const PopupMenuItem(
          value: 'delete',
          child: AmitiaPopupMenuLabel(icon: Icons.delete_outline, label: '删除'),
        ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'rename':
        await _renameConversation(conv);
      case 'pin':
        await _setConversationPinned(conv);
      case 'archive':
        await _archiveConversation(conv);
      case 'read':
        await _markConversationRead(conv);
      case 'select':
        setState(() {
          _selecting = true;
          _selected.clear();
          _selected[conv.id] = conv;
        });
      case 'move':
        await _showMoveConversationSheet(conv);
      case 'delete':
        await _deleteConversation(conv);
    }
  }

  Future<void> _showMoveConversationSheet(ConversationDto conversation) async {
    final sidebar = await ref.read(conversationSidebarProvider.future);
    if (!mounted) return;
    final projects = sidebar.projects
        .where(
          (project) =>
              !project.readOnly &&
              project.hiddenAt.isEmpty &&
              project.roleId == conversation.characterId &&
              project.id != conversation.projectId,
        )
        .toList(growable: false);
    final target = await showModalBottomSheet<String>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      backgroundColor: context.surfacePrimary,
      builder: (sheetContext) => ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(sheetContext).height * 0.7,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: EdgeInsets.fromLTRB(
                AppSpacing.lg,
                0,
                AppSpacing.lg,
                AppSpacing.sm,
              ),
              child: Text(
                '选择所属项目',
                style: AppTypography.pageTitle(sheetContext),
              ),
            ),
            if (conversation.projectId.isNotEmpty)
              ListTile(
                leading: const Icon(Icons.chat_bubble_outline),
                title: const Text('移出项目'),
                subtitle: const Text('保留对话并移回普通消息列表'),
                onTap: () => Navigator.of(sheetContext).pop(''),
              ),
            if (projects.isEmpty)
              Padding(
                padding: EdgeInsets.fromLTRB(
                  AppSpacing.lg,
                  AppSpacing.md,
                  AppSpacing.lg,
                  AppSpacing.xl,
                ),
                child: Text('暂无可移动的其他项目'),
              )
            else
              Flexible(
                child: ListView.builder(
                  shrinkWrap: true,
                  itemCount: projects.length,
                  itemBuilder: (context, index) {
                    final project = projects[index];
                    return ListTile(
                      leading: const Icon(Icons.folder_outlined),
                      title: Text(project.name),
                      subtitle: Text(
                        project.workspaces.isEmpty
                            ? '未设置工作区'
                            : '${project.workspaces.length} 个工作区',
                      ),
                      onTap: () => Navigator.of(sheetContext).pop(project.id),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
    );
    if (target == null || !mounted) return;
    if (target == conversation.projectId) return;
    try {
      await ref
          .read(chatServiceProvider)
          .moveConversationToProject(conversation.id, target);
      await _refreshProjectCollections();
      if (mounted) {
        amitiaSnackBar(context, target.isEmpty ? '对话已移出项目' : '对话已移入项目');
      }
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '移动对话失败：$error');
    }
  }

  Future<void> _setConversationPinned(ConversationDto conversation) async {
    await _runConversationAction(
      () => ref
          .read(chatServiceProvider)
          .setConversationPinned(
            conversation.id,
            conversation.pinnedAt.trim().isEmpty,
          ),
      success: conversation.pinnedAt.trim().isEmpty ? '对话已置顶' : '已取消置顶',
    );
  }

  Future<void> _archiveConversation(ConversationDto conversation) async {
    await _runConversationAction(
      () => ref
          .read(chatServiceProvider)
          .archiveConversation(
            conversation.id,
            characterId: conversation.characterId,
          ),
      success: '对话已归档',
    );
  }

  Future<void> _markConversationRead(ConversationDto conversation) async {
    await _runConversationAction(
      () => ref
          .read(chatServiceProvider)
          .markConversationRead(
            conversation.id,
            lastTerminalTurnSequence: conversation.lastTerminalTurnSequence,
            characterId: conversation.characterId,
          ),
      success: '已标为已读',
      clearRuntimeUnread: conversation.id,
    );
  }

  Future<void> _runConversationAction(
    Future<void> Function() action, {
    required String success,
    String clearRuntimeUnread = '',
  }) async {
    try {
      await action();
      if (clearRuntimeUnread.isNotEmpty) {
        ref
            .read(conversationRuntimeRegistryProvider)
            .clearBackgroundCompletions(clearRuntimeUnread);
      }
      ref.invalidate(conversationListProvider);
      ref.invalidate(conversationSidebarProvider);
      ref.read(conversationCollectionRevisionProvider.notifier).state++;
      if (mounted) amitiaSnackBar(context, success);
    } catch (error) {
      if (mounted) amitiaSnackBar(context, '操作失败：$error');
      rethrow;
    }
  }

  Future<void> _renameConversation(ConversationDto conv) async {
    final controller = TextEditingController(text: conv.title);
    final title = await showDialog<String>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: dialogContext.surfacePrimary,
        shape: RoundedRectangleBorder(borderRadius: AppRadius.brMedium),
        title: Text('重命名对话', style: AppTypography.cardTitle(dialogContext)),
        content: AmitiaTextField(controller: controller, hintText: '输入新的对话标题'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext),
            child: const Text('取消'),
          ),
          TextButton(
            onPressed: () {
              final value = controller.text.trim();
              if (value.isNotEmpty) Navigator.pop(dialogContext, value);
            },
            child: const Text('保存'),
          ),
        ],
      ),
    );
    controller.dispose();
    if (title == null || title == conv.title) return;
    try {
      await ref.read(chatServiceProvider).renameConversation(conv.id, title);
      ref.invalidate(conversationListProvider);
      ref.invalidate(conversationSidebarProvider);
      if (mounted) amitiaSnackBar(context, '对话已重命名');
    } catch (e) {
      if (mounted) amitiaSnackBar(context, '重命名失败：$e');
    }
  }

  Future<void> _deleteConversation(ConversationDto conv) async {
    final confirmed = await showAmitiaConfirmDialog(
      context,
      title: '删除对话',
      message: '确定删除「${conv.title}」及其聊天记录吗？此操作不可撤销。',
      confirmLabel: '删除',
      isDestructive: true,
    );
    if (confirmed != true) return;
    try {
      await ref
          .read(chatServiceProvider)
          .deleteConversation(conv.id, characterId: conv.characterId);
      ref.invalidate(conversationListProvider);
      ref.invalidate(conversationSidebarProvider);
      if (mounted) amitiaSnackBar(context, '对话已删除');
    } catch (e) {
      if (mounted) amitiaSnackBar(context, '删除失败：$e');
    }
  }
}

class _ProjectConversationPaging {
  OwnedConversationPage? page;
  bool loading = false;
  String error = '';
}

enum _MessageCreateAction { chat, group, project, team }

bool _isChannelConversation(ConversationDto conversation) {
  final channel = conversation.channel.trim().toLowerCase();
  if (channel.isNotEmpty && channel != 'web') return true;
  final id = conversation.sourceResourceId.trim().isNotEmpty
      ? conversation.sourceResourceId.trim()
      : conversation.id;
  return id.startsWith('conv-qq-personal-') ||
      id.startsWith('conv-group-') ||
      id.startsWith('wechat-ipad860-') ||
      id.contains('@im.wechat') ||
      id.contains('@chatroom');
}
