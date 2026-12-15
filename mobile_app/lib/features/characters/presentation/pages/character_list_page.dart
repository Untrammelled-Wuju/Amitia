import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../app/theme/app_radius.dart';
import '../../../../core/artifact/artifact_providers.dart';
import '../../../../core/backend_connection/backend_connection_availability.dart';
import '../../../../core/backend_connection/providers/backend_connection_providers.dart';
import '../../../../core/widgets/amitia_scaffold.dart';
import '../../../../core/widgets/amitia_misc.dart';
import '../../../../core/widgets/amitia_character_card.dart';
import '../../../../core/settings/current_character_provider.dart';
import '../../../../core/services/providers.dart';
import '../../../../core/services/shared_core_data_access.dart';
import '../../../../core/backend_transport/providers/backend_transport_providers.dart';
import '../../../../core/backend_transport/role_management_target.dart';
import '../../../../core/runtime/backend/mobile_backend_providers.dart';
import '../../../../core/runtime/backend/mobile_deployment_mode.dart';
import '../../../../core/models/character.dart';
import '../../../../core/widgets/shared_core_read_only_banner.dart';

class CharacterListPage extends ConsumerStatefulWidget {
  final String title;

  const CharacterListPage({super.key, this.title = '角色'});

  @override
  ConsumerState<CharacterListPage> createState() => _CharacterListPageState();
}

enum _SortOrder { none, name, createdAt }

class _CharacterListPageState extends ConsumerState<CharacterListPage> {
  List<CharacterDto> _characters = [];
  bool _searchVisible = false;
  String _query = '';
  _SortOrder _sortOrder = _SortOrder.none;
  final _searchController = TextEditingController();

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  List<CharacterDto> get _activeCharacters {
    var list = _characters.where((c) {
      if (_query.trim().isEmpty) return true;
      final q = _query.trim().toLowerCase();
      return c.name.toLowerCase().contains(q) ||
          c.identity.toLowerCase().contains(q) ||
          c.description.toLowerCase().contains(q);
    }).toList();
    switch (_sortOrder) {
      case _SortOrder.name:
        list.sort((a, b) => a.name.compareTo(b.name));
        break;
      case _SortOrder.createdAt:
        list.sort((a, b) => b.createdAt.compareTo(a.createdAt));
        break;
      case _SortOrder.none:
        break;
    }
    return list;
  }

  @override
  Widget build(BuildContext context) {
    final charactersAsync = ref.watch(characterListProvider);
    final backendAvailability = ref
        .watch(backendConnectionProvider)
        .valueOrNull;
    final coreAccessAsync = ref.watch(sharedCoreDataAccessProvider);
    final coreAccess =
        coreAccessAsync.valueOrNull ??
        SharedCoreDataAccess(
          read: true,
          write: false,
          reason: coreAccessAsync.hasError
              ? '无法确认统筹中心数据权限：${coreAccessAsync.error}'
              : '正在确认统筹中心数据权限',
          coreId: '',
        );
    final isCloud =
        ref.watch(mobileDeploymentConfigProvider).mode ==
        MobileDeploymentMode.cloud;
    final effectiveTarget = resolveRoleManagementTarget(
      ref.watch(roleManagementTargetProvider),
      cloud: isCloud,
    );
    final canCreate =
        effectiveTarget == RoleManagementTarget.local || coreAccess.write;
    final centerAccess = effectiveTarget == RoleManagementTarget.center;
    return AmitiaScaffold(
      appBar: AmitiaAppBar(
        title: _searchVisible ? '搜索角色' : widget.title,
        navigation: AmitiaAppBarNavigation.back,
        actions: [
          AmitiaIconButton(
            icon: Icons.groups_outlined,
            tooltip: '团队',
            onPressed: () => context.push(AppRoutes.charactersTeams),
          ),
          AmitiaIconButton(
            icon: _searchVisible ? Icons.close : Icons.search,
            tooltip: _searchVisible ? '退出搜索' : '搜索',
            onPressed: () {
              FocusScope.of(context).unfocus();
              _searchController.clear();
              setState(() {
                _searchVisible = !_searchVisible;
                _query = '';
              });
            },
          ),
        ],
      ),
      body: SafeArea(
        top: false,
        child: charactersAsync.when(
          loading: () => const Center(child: CircularProgressIndicator()),
          error: (err, _) => Center(
            child: Padding(
              padding: const EdgeInsets.all(32),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(
                    Icons.error_outline,
                    size: 48,
                    color: context.textSecondary,
                  ),
                  const SizedBox(height: 16),
                  Text(
                    '加载失败: ${err.toString().replaceFirst('Exception: ', '')}',
                    style: AppTypography.body(
                      context,
                    ).copyWith(color: context.error),
                    textAlign: TextAlign.center,
                  ),
                  const SizedBox(height: 16),
                  AmitiaButton(
                    label: '重试',
                    onPressed: () => ref.invalidate(characterListProvider),
                  ),
                ],
              ),
            ),
          ),
          data: (characters) {
            _characters = characters;
            if (_searchVisible) {
              return _buildSearchView(context, backendAvailability, coreAccess);
            }
            final activeChars = _activeCharacters;
            return Column(
              children: [
                if (isCloud)
                  _buildScopeSwitcher(context, effectiveTarget),
                if (centerAccess)
                  SharedCoreReadOnlyBanner(access: coreAccess),
                Expanded(
                  child: activeChars.isEmpty
                      ? Center(
                          child: Text(
                            '暂无角色，请先创建',
                            style: AppTypography.body(
                              context,
                            ).copyWith(color: context.textSecondary),
                          ),
                        )
                      : _buildCharacterList(
                          context,
                          activeChars,
                          backendAvailability,
                        ),
                ),
                Padding(
                  padding: EdgeInsets.fromLTRB(
                    AppSpacing.pagePadding,
                    AppSpacing.xs,
                    AppSpacing.pagePadding,
                    AppSpacing.lg,
                  ),
                  child: Row(
                    children: [
                      Expanded(
                        child: AmitiaButton(
                          label: '创建新角色',
                          icon: Icons.person_add_alt_1,
                          isFullWidth: true,
                          onPressed: canCreate
                              ? () => context.push(AppRoutes.charactersCreate)
                              : null,
                        ),
                      ),
                      SizedBox(width: AppSpacing.md),
                      Expanded(
                        child: AmitiaButton(
                          label: '管理角色',
                          isSecondary: true,
                          isFullWidth: true,
                          onPressed: coreAccess.write
                              ? () => _showManageSheet(context)
                              : null,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            );
          },
        ),
      ),
    );
  }

  Widget _buildScopeSwitcher(
    BuildContext context,
    RoleManagementTarget effective,
  ) {
    return Padding(
      padding: EdgeInsets.fromLTRB(
        AppSpacing.pagePadding,
        AppSpacing.sm,
        AppSpacing.pagePadding,
        0,
      ),
      child: Row(
        children: [
          Text(
            '角色来源',
            style: AppTypography.caption(
              context,
            ).copyWith(color: context.textSecondary),
          ),
          const Spacer(),
          for (final target in RoleManagementTarget.values)
            Padding(
              padding: const EdgeInsets.only(left: 6),
              child: InkWell(
                borderRadius: BorderRadius.circular(999),
                onTap: () {
                  ref.read(roleManagementTargetProvider.notifier).state =
                      target;
                  ref.invalidate(characterListProvider);
                },
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  decoration: BoxDecoration(
                    color: target == effective
                        ? context.accentPrimary.withValues(alpha: 0.12)
                        : Colors.transparent,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: target == effective
                          ? context.accentPrimary
                          : context.borderSecondary,
                    ),
                  ),
                  child: Text(
                    target.label,
                    style: AppTypography.caption(context).copyWith(
                      color: target == effective
                          ? context.accentPrimary
                          : context.textSecondary,
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildSearchView(
    BuildContext context,
    BackendConnectionAvailability? backendAvailability,
    SharedCoreDataAccess coreAccess,
  ) {
    final query = _query.trim();
    final results = query.isEmpty ? const <CharacterDto>[] : _activeCharacters;
    return Column(
      children: [
        Padding(
          padding: EdgeInsets.fromLTRB(
            AppSpacing.pagePadding,
            AppSpacing.md,
            AppSpacing.pagePadding,
            AppSpacing.sm,
          ),
          child: AmitiaSearchField(
            hintText: '搜索角色名称、身份或描述',
            controller: _searchController,
            autofocus: true,
            onChanged: (value) => setState(() => _query = value),
          ),
        ),
        Expanded(
          child: query.isEmpty
              ? const AmitiaEmptyState(
                  icon: Icons.search,
                  title: '输入关键词',
                  subtitle: '在当前页面搜索角色',
                )
              : results.isEmpty
              ? const AmitiaEmptyState(
                  icon: Icons.search_off,
                  title: '未找到相关角色',
                  subtitle: '尝试更换关键词',
                )
              : _buildCharacterList(context, results, backendAvailability),
        ),
      ],
    );
  }

  Widget _buildCharacterList(
    BuildContext context,
    List<CharacterDto> characters,
    BackendConnectionAvailability? backendAvailability,
  ) {
    final currentCharacterId =
        characters.where((item) => item.isActive == 1).firstOrNull?.id ??
        characters.where((item) => item.isDefault).firstOrNull?.id ??
        '';
    return ListView.separated(
      keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
      padding: EdgeInsets.fromLTRB(
        AppSpacing.pagePadding,
        AppSpacing.xs,
        AppSpacing.pagePadding,
        AppSpacing.md,
      ),
      itemCount: characters.length,
      separatorBuilder: (_, _) => SizedBox(height: AppSpacing.sm),
      itemBuilder: (context, index) {
        final character = characters[index];
        final isDefault = character.isDefault;
        final isCurrent = character.id == currentCharacterId;
        return AmitiaCharacterCard(
          characterId: character.id,
          name: isDefault ? '${character.name} (默认)' : character.name,
          status: character.status,
          identity: character.identity,
          avatarInitial: character.name.isNotEmpty ? character.name[0] : '?',
          avatarColor:
              '#${context.accentPrimary.toARGB32().toRadixString(16).substring(2)}',
          avatarUrl: character.avatar,
          mood: '',
          lastActive: _getLastActive(isCurrent),
          isCurrent: isCurrent,
          onTap: () => context.push(AppRoutes.character(character.id)),
        );
      },
    );
  }

  String _getLastActive(bool isOnline) {
    if (isOnline) {
      return '当前使用';
    }
    return '未使用';
  }

  void _showManageSheet(BuildContext context) {
    final access = ref.read(sharedCoreDataAccessProvider);
    final canWrite =
        !access.isLoading &&
        !access.hasError &&
        access.valueOrNull?.write == true;
    void showUnavailable() => showSharedCoreAccessReason(
      context,
      ref.read(sharedCoreDataAccessProvider),
    );
    showModalBottomSheet(
      context: context,
      backgroundColor: context.surfacePrimary,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetContext) {
        return SafeArea(
          child: SingleChildScrollView(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 34),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('管理角色', style: AppTypography.pageTitle(context)),
                  const SizedBox(height: 16),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.groups_outlined,
                      context.accentPrimary,
                    ),
                    title: '团队管理',
                    onTap: () {
                      Navigator.pop(sheetContext);
                      context.push(AppRoutes.charactersTeams);
                    },
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.sort,
                      context.accentPrimary,
                    ),
                    title: '排序',
                    onTap: () {
                      Navigator.pop(sheetContext);
                      _showSortSheet(context);
                    },
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.star_outline,
                      context.accentPrimary,
                    ),
                    title: '设为默认',
                    onTap: canWrite
                        ? () {
                            Navigator.pop(sheetContext);
                            _showCharacterSelection(context, '设为默认角色', (
                              character,
                            ) async {
                              try {
                                await ref
                                    .read(characterServiceProvider)
                                    .setDefault(
                                      character.id,
                                      roleAuthority: character.roleAuthority,
                                    );
                                await ref
                                    .read(characterServiceProvider)
                                    .setActive(
                                      character.id,
                                      roleAuthority: character.roleAuthority,
                                    );
                                ref
                                    .read(currentCharacterIdProvider.notifier)
                                    .state = character
                                    .id;
                                ref.invalidate(characterListProvider);
                                if (mounted)
                                  amitiaSnackBar(
                                    context,
                                    '已将 ${character.name} 设为默认角色',
                                  );
                              } catch (e) {
                                if (mounted)
                                  amitiaSnackBar(context, '设置默认角色失败：$e');
                              }
                            });
                          }
                        : showUnavailable,
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.copy_outlined,
                      context.accentPrimary,
                    ),
                    title: '复制角色',
                    onTap: canWrite
                        ? () {
                            Navigator.pop(sheetContext);
                            _showCharacterSelection(context, '复制角色', (
                              character,
                            ) async {
                              try {
                                final created = await ref
                                    .read(characterServiceProvider)
                                    .duplicate(
                                      character.id,
                                      roleAuthority: character.roleAuthority,
                                    );
                                if (created == null)
                                  throw StateError('后端未返回新角色');
                                ref.invalidate(characterListProvider);
                                if (mounted)
                                  amitiaSnackBar(
                                    context,
                                    '已复制为 ${created.name}',
                                  );
                              } catch (e) {
                                if (mounted)
                                  amitiaSnackBar(context, '复制角色失败：$e');
                              }
                            });
                          }
                        : showUnavailable,
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.archive_outlined,
                      context.accentPrimary,
                    ),
                    title: '归档角色',
                    onTap: canWrite
                        ? () {
                            Navigator.pop(sheetContext);
                            _showCharacterSelection(context, '归档角色', (
                              character,
                            ) async {
                              if (character.isDefault) {
                                amitiaSnackBar(
                                  context,
                                  '默认角色不能直接归档，请先设置其他默认角色',
                                );
                                return;
                              }
                              try {
                                await ref
                                    .read(characterServiceProvider)
                                    .archive(
                                      character.id,
                                      roleAuthority: character.roleAuthority,
                                    );
                                ref.invalidate(characterListProvider);
                                if (mounted)
                                  amitiaSnackBar(
                                    context,
                                    '角色 ${character.name} 已归档',
                                  );
                              } catch (e) {
                                if (mounted) amitiaSnackBar(context, '归档失败：$e');
                              }
                            });
                          }
                        : showUnavailable,
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.unarchive_outlined,
                      context.accentPrimary,
                    ),
                    title: '已归档角色',
                    onTap: () {
                      Navigator.pop(sheetContext);
                      _showArchivedCharacters(context);
                    },
                  ),
                  AmitiaListTile(
                    leading: _buildSheetIcon(
                      context,
                      Icons.delete_outline,
                      context.error,
                    ),
                    title: '删除角色',
                    onTap: canWrite
                        ? () {
                            Navigator.pop(sheetContext);
                            _showCharacterSelection(context, '删除角色', (
                              character,
                            ) async {
                              await _handleDelete(context, character);
                            });
                          }
                        : showUnavailable,
                  ),
                  const SizedBox(height: 8),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Future<void> _showArchivedCharacters(BuildContext context) async {
    try {
      final allCharacters = await ref
          .read(characterServiceProvider)
          .list(includeDisabled: true);
      final archived = allCharacters
          .where((character) => character.status.toLowerCase() == 'disabled')
          .toList();
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (dialogContext) => StatefulBuilder(
          builder: (dialogContext, setDialogState) => AlertDialog(
            backgroundColor: dialogContext.surfacePrimary,
            shape: RoundedRectangleBorder(borderRadius: AppRadius.brMedium),
            title: Text('已归档角色', style: AppTypography.cardTitle(dialogContext)),
            content: SizedBox(
              width: 560,
              height: 420,
              child: archived.isEmpty
                  ? const Center(child: Text('暂无已归档角色'))
                  : ListView.separated(
                      itemCount: archived.length,
                      separatorBuilder: (_, _) => const Divider(height: 1),
                      itemBuilder: (_, index) {
                        final character = archived[index];
                        return ListTile(
                          leading: const Icon(Icons.archive_outlined),
                          title: Text(character.name),
                          subtitle: Text(character.identity),
                          trailing: TextButton(
                            onPressed: () async {
                              try {
                                await ref
                                    .read(characterServiceProvider)
                                    .restore(
                                      character.id,
                                      roleAuthority: character.roleAuthority,
                                    );
                                archived.removeAt(index);
                                ref.invalidate(characterListProvider);
                                if (dialogContext.mounted)
                                  setDialogState(() {});
                                if (mounted)
                                  amitiaSnackBar(
                                    context,
                                    '已恢复 ${character.name}',
                                  );
                              } catch (e) {
                                if (mounted) amitiaSnackBar(context, '恢复失败：$e');
                              }
                            },
                            child: const Text('恢复'),
                          ),
                        );
                      },
                    ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(dialogContext),
                child: const Text('关闭'),
              ),
            ],
          ),
        ),
      );
    } catch (e) {
      if (mounted) amitiaSnackBar(context, '归档角色加载失败：$e');
    }
  }

  void _showSortSheet(BuildContext context) {
    showModalBottomSheet(
      context: context,
      backgroundColor: context.surfacePrimary,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetContext) {
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 34),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('排序方式', style: AppTypography.pageTitle(context)),
                const SizedBox(height: 16),
                AmitiaListTile(
                  leading: _buildSheetIcon(
                    context,
                    Icons.text_fields,
                    context.accentPrimary,
                  ),
                  title: '按名称',
                  onTap: () {
                    Navigator.pop(sheetContext);
                    setState(() {
                      _sortOrder = _SortOrder.name;
                    });
                    amitiaSnackBar(context, '已按名称排序');
                  },
                ),
                AmitiaListTile(
                  leading: _buildSheetIcon(
                    context,
                    Icons.calendar_today_outlined,
                    context.accentPrimary,
                  ),
                  title: '按创建时间',
                  onTap: () {
                    Navigator.pop(sheetContext);
                    setState(() {
                      _sortOrder = _SortOrder.createdAt;
                    });
                    amitiaSnackBar(context, '已按创建时间排序');
                  },
                ),
                AmitiaListTile(
                  leading: _buildSheetIcon(
                    context,
                    Icons.sort_by_alpha,
                    context.accentPrimary,
                  ),
                  title: '默认排序',
                  onTap: () {
                    Navigator.pop(sheetContext);
                    setState(() {
                      _sortOrder = _SortOrder.none;
                    });
                    amitiaSnackBar(context, '已恢复默认排序');
                  },
                ),
                const SizedBox(height: 8),
              ],
            ),
          ),
        );
      },
    );
  }

  void _showCharacterSelection(
    BuildContext context,
    String title,
    Future<void> Function(CharacterDto) onSelected,
  ) {
    final characters = _activeCharacters;
    showModalBottomSheet(
      context: context,
      backgroundColor: context.surfacePrimary,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetContext) {
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 34),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: AppTypography.pageTitle(context)),
                const SizedBox(height: 16),
                SizedBox(
                  height: 400,
                  child: ListView.separated(
                    shrinkWrap: true,
                    itemCount: characters.length,
                    separatorBuilder: (_, _) =>
                        Divider(height: 1, color: context.borderSecondary),
                    itemBuilder: (_, index) {
                      final character = characters[index];
                      final isDefault = character.isDefault;
                      return GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onTap: () async {
                          Navigator.pop(sheetContext);
                          await onSelected(character);
                        },
                        child: Padding(
                          padding: const EdgeInsets.symmetric(vertical: 12),
                          child: Row(
                            children: [
                              Container(
                                width: 40,
                                height: 40,
                                decoration: BoxDecoration(
                                  color: context.accentPrimary,
                                  shape: BoxShape.circle,
                                ),
                                child: Center(
                                  child: Text(
                                    character.name.isNotEmpty
                                        ? character.name[0]
                                        : '?',
                                    style: const TextStyle(
                                      color: Colors.white,
                                      fontSize: 16,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ),
                              ),
                              const SizedBox(width: 12),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      isDefault
                                          ? '${character.name} (默认)'
                                          : character.name,
                                      style: AppTypography.body(context),
                                    ),
                                    const SizedBox(height: 2),
                                    Text(
                                      character.identity,
                                      style: AppTypography.label(context),
                                    ),
                                  ],
                                ),
                              ),
                              Icon(
                                Icons.chevron_right,
                                size: 18,
                                color: context.textTertiary,
                              ),
                            ],
                          ),
                        ),
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  Future<void> _handleDelete(
    BuildContext context,
    CharacterDto character,
  ) async {
    if (character.isDefault) {
      amitiaSnackBar(context, '删除默认角色需要先选择替代角色');
      return;
    }
    final confirmed = await showAmitiaConfirmDialog(
      context,
      title: '删除角色',
      message: '确定要删除 ${character.name} 吗？此操作不可撤销。',
      confirmLabel: '删除',
      isDestructive: true,
    );
    if (confirmed != true) return;
    try {
      await ref
          .read(characterServiceProvider)
          .delete(character.id, roleAuthority: character.roleAuthority);
      ref.invalidate(characterListProvider);
      if (mounted) amitiaSnackBar(context, '${character.name} 已删除');
    } catch (e) {
      if (mounted) amitiaSnackBar(context, '删除角色失败：$e');
    }
  }

  Widget _buildSheetIcon(BuildContext context, IconData icon, Color color) {
    return Container(
      width: 36,
      height: 36,
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: AppRadius.brSmall,
      ),
      child: Icon(icon, size: 20, color: color),
    );
  }
}
