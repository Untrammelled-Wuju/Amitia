import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_radius.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../core/ui_runtime/ui_route_registry.dart';
import '../../../../core/ui_runtime/ui_runtime_controller.dart';
import '../../../../core/widgets/amitia_icons.dart';
import '../../../../core/widgets/amitia_scaffold.dart';
import '../../../../core/widgets/hub_entry_card.dart';

class CharacterWorldBookHubPage extends ConsumerWidget {
  const CharacterWorldBookHubPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final snapshot = ref.watch(effectiveUIRuntimeSnapshotProvider);
    final entries = <_CharacterEntry>[
      const _CharacterEntry(
        title: '角色管理',
        icon: AmitiaIconGlyph.characters,
        route: AppRoutes.characters,
      ),
      if (snapshot != null &&
          resolveProviderRoutes(snapshot).any((spec) => spec.path == '/world-book'))
        const _CharacterEntry(
          title: '世界书',
          icon: AmitiaIconGlyph.worldBook,
          route: '/world-book',
        ),
    ];

    return AmitiaScaffold(
      appBar: AmitiaAppBar(
        title: '角色',
        backgroundColor: context.surfacePrimary,
      ),
      body: ListView(
        padding: EdgeInsets.fromLTRB(
          AppSpacing.pagePadding,
          AppSpacing.md,
          AppSpacing.pagePadding,
          AppSpacing.xl,
        ),
        children: [
          Text('角色功能', style: AppTypography.label(context)),
          SizedBox(height: AppSpacing.sm),
          Container(
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: context.surfacePrimary,
              borderRadius: AppRadius.brMedium,
              border: Border.all(color: context.borderPrimary, width: 0.5),
            ),
            child: Column(
              children: [
                for (var index = 0; index < entries.length; index++)
                  HubEntryCard(
                    icon: entries[index].icon,
                    title: entries[index].title,
                    onTap: () => context.push(entries[index].route),
                    showDivider: index < entries.length - 1,
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _CharacterEntry {
  const _CharacterEntry({
    required this.title,
    required this.icon,
    required this.route,
  });

  final String title;
  final AmitiaIconGlyph icon;
  final String route;
}
