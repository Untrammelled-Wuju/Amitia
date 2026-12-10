import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_radius.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../core/settings/rsi_status_controller.dart';
import '../../../../core/settings/rsi_status_models.dart';

/// 聊天中的进化任务托盘。
///
/// 数据来自服务端 `/api/rsi/status` 与 `/api/rsi/campaigns`，任务在后台运行，
/// 页面离开后重进会重新拉取，因此不依赖 Flutter 前台存活。动作统一走
/// `/api/rsi/campaigns/control` 与 `/api/rsi/approvals/:id/decision`。
class RsiTaskTray extends ConsumerStatefulWidget {
  const RsiTaskTray({super.key});

  @override
  ConsumerState<RsiTaskTray> createState() => _RsiTaskTrayState();
}

class _RsiTaskTrayState extends ConsumerState<RsiTaskTray> {
  bool _expanded = false;
  String _pendingKey = '';
  bool _inspecting = false;

  Future<void> _refresh() async {
    setState(() => _pendingKey = 'refresh');
    await ref.read(rsiTasksProvider.notifier).refresh();
    if (!mounted) return;
    setState(() => _pendingKey = '');
  }

  Future<void> _control(String key, Future<String?> Function() action) async {
    setState(() => _pendingKey = key);
    final error = await action();
    if (!mounted) return;
    setState(() => _pendingKey = '');
    if (error != null && error.trim().isNotEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(error),
          backgroundColor: Theme.of(context).colorScheme.error,
        ),
      );
    }
  }

  Future<void> _decide(String id, bool approved) => _control(
    'approval:$id',
    () => ref
        .read(rsiTasksProvider.notifier)
        .decideApproval(id, approved),
  );

  Future<void> _inspect(RsiTaskCardModel task) async {
    setState(() => _inspecting = true);
    final confirmed = await showModalBottomSheet<bool>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) => SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text('任务详情', style: AppTypography.sectionTitle(sheetContext)),
              SizedBox(height: AppSpacing.md),
              _detailRow(sheetContext, '目标', task.goalId),
              _detailRow(sheetContext, '任务', task.campaignId),
              _detailRow(
                sheetContext,
                '目标类型',
                task.targetKind.isEmpty ? task.targetId : '${task.targetKind} · ${task.targetId}',
              ),
              _detailRow(sheetContext, '真实状态', task.rawStatus),
              _detailRow(sheetContext, '阶段', task.phase.label),
              _detailRow(
                sheetContext,
                '核验',
                task.verified ? '已核验（completed/verified）' : '未核验',
              ),
              _detailRow(
                sheetContext,
                '尝试',
                '${task.attempt} / ${task.maxAttempts == 0 ? '—' : task.maxAttempts}',
              ),
              _detailRow(sheetContext, '更新时间', task.updatedAt),
              if (task.unknown != null) ...<Widget>[
                _detailRow(
                  sheetContext,
                  '待核实结论',
                  describeRsiUnknownVerdict(task.unknown!.verdict),
                ),
                _detailRow(sheetContext, '原因', task.unknown!.reason),
                _detailRow(
                  sheetContext,
                  '允许动作',
                  task.unknown!.allowedActions.isEmpty
                      ? '无'
                      : task.unknown!.allowedActions.join('、'),
                ),
              ],
              if (task.lastError.isNotEmpty) ...<Widget>[
                SizedBox(height: AppSpacing.sm),
                Text('原始错误', style: AppTypography.label(sheetContext)),
                SizedBox(height: AppSpacing.xs),
                Container(
                  width: double.infinity,
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: const Color(0x14B3261E),
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: SelectableText(
                    task.lastError,
                    style: const TextStyle(color: Color(0xFFB3261E)),
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
    if (!mounted) return;
    setState(() => _inspecting = false);
    if (confirmed ?? false) {
      setState(() => _expanded = false);
    }
  }

  Widget _detailRow(BuildContext context, String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Text(
        '$label：${value.isEmpty ? '—' : value}',
        style: AppTypography.bodySmall(context),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final async = ref.watch(rsiTasksProvider);
    return async.when(
      loading: () => const SizedBox.shrink(),
      error: (error, stackTrace) => _panel(
        children: <Widget>[
          const Text('进化任务读取失败：'),
          SelectableText(
            '$error\n$stackTrace',
            style: TextStyle(color: context.error),
          ),
        ],
      ),
      data: (snapshot) {
        final hasContent =
            snapshot.tasks.isNotEmpty ||
            snapshot.status.pendingApprovals.isNotEmpty;
        if (!hasContent) return const SizedBox.shrink();
        return _panel(
          children: <Widget>[
            _header(snapshot),
            if (_expanded) ...<Widget>[
              if (snapshot.status.pendingApprovals.isNotEmpty)
                ..._approvals(snapshot),
              for (final task in snapshot.tasks) _taskCard(task),
            ],
          ],
        );
      },
    );
  }

  Widget _panel({required List<Widget> children}) {
    return Container(
      key: const ValueKey<String>('rsi-task-tray'),
      margin: const EdgeInsets.only(bottom: 8),
      constraints: BoxConstraints(
        maxHeight: _expanded ? 420 : double.infinity,
      ),
      decoration: BoxDecoration(
        color: context.surfacePrimary,
        borderRadius: AppRadius.brMedium,
        border: Border.all(color: context.borderPrimary, width: 0.5),
      ),
      child: _expanded
          ? SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(12, 8, 12, 12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: children,
              ),
            )
          : Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: children,
              ),
            ),
    );
  }

  Widget _header(RsiTasksSnapshot snapshot) {
    final approvalCount = snapshot.status.pendingApprovals.length;
    return Row(
      children: <Widget>[
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              const Text(
                '进化任务',
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              const SizedBox(height: 2),
              Text(
                '普通聊天发起的真实任务；状态来自服务端，刷新页面后仍可恢复。',
                style: AppTypography.caption(context),
              ),
              if (!_expanded && (snapshot.tasks.isNotEmpty || approvalCount > 0))
                Padding(
                  padding: const EdgeInsets.only(top: 4),
                  child: Text(
                    '进行中 ${snapshot.tasks.length}'
                    '${approvalCount > 0 ? ' · 待审批 $approvalCount' : ''}',
                    style: AppTypography.caption(context).copyWith(
                      color: context.warning,
                    ),
                  ),
                ),
            ],
          ),
        ),
        IconButton(
          tooltip: _expanded ? '收起' : '展开',
          onPressed: () => setState(() => _expanded = !_expanded),
          icon: Icon(_expanded ? Icons.expand_less : Icons.expand_more),
        ),
        IconButton(
          tooltip: '刷新',
          onPressed: _pendingKey.isEmpty ? _refresh : null,
          icon: _pendingKey == 'refresh'
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.refresh),
        ),
      ],
    );
  }

  List<Widget> _approvals(RsiTasksSnapshot snapshot) {
    return snapshot.status.pendingApprovals.map((approval) {
      return Container(
        key: ValueKey<String>('rsi-approval-${approval.id}'),
        margin: const EdgeInsets.only(top: 8),
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          border: Border.all(color: context.borderPrimary),
          borderRadius: BorderRadius.circular(8),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text(
              '待审批：${approval.action}',
              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
            ),
            const SizedBox(height: 2),
            Text(
              approval.summary.isEmpty ? approval.target : approval.summary,
              style: AppTypography.caption(context),
            ),
            Text('审批 ${approval.id}', style: AppTypography.caption(context)),
            if (approval.promotionError.trim().isNotEmpty) ...<Widget>[
              const SizedBox(height: 4),
              SelectableText(
                approval.promotionError,
                style: TextStyle(color: context.error, fontSize: 11),
              ),
            ],
            const SizedBox(height: 6),
            Row(
              children: <Widget>[
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _decide(approval.id, true)
                      : null,
                  child: Text(
                    _pendingKey == 'approval:${approval.id}' ? '处理中…' : '批准',
                  ),
                ),
                const SizedBox(width: 10),
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _decide(approval.id, false)
                      : null,
                  child: const Text('拒绝'),
                ),
              ],
            ),
          ],
        ),
      );
    }).toList(growable: false);
  }

  Widget _taskCard(RsiTaskCardModel task) {
    final rawStatus = task.rawStatus.toLowerCase();
    final canPause = rawStatus == 'queued' || rawStatus == 'running';
    final canResume = rawStatus == 'paused';
    return Container(
      key: ValueKey<String>('rsi-task-card-${task.campaignId}'),
      margin: const EdgeInsets.only(top: 8),
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        border: Border.all(color: context.borderPrimary),
        borderRadius: BorderRadius.circular(8),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Expanded(
                child: Text(
                  task.objective.isEmpty ? task.goalId : task.objective,
                  style: const TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 6,
                  vertical: 2,
                ),
                decoration: BoxDecoration(
                  color: _phaseColor(task.phase.tag).withValues(alpha: 0.12),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: Text(
                  task.phase.label,
                  style: TextStyle(
                    fontSize: 10.5,
                    color: _phaseColor(task.phase.tag),
                  ),
                ),
              ),
              if (task.verified) ...<Widget>[
                const SizedBox(width: 4),
                Text(
                  '已核验',
                  style: TextStyle(fontSize: 10.5, color: context.success),
                ),
              ],
            ],
          ),
          const SizedBox(height: 4),
          Text(
            '目标 ${task.goalId}'
            '${task.campaignId.isEmpty ? '' : '　任务 ${task.campaignId}'}'
            '　尝试 ${task.attempt}/${task.maxAttempts == 0 ? '—' : task.maxAttempts}',
            style: AppTypography.caption(context),
          ),
          if (task.pendingApproval)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                '任务正在等待审批；批准或拒绝后才会继续。',
                style: AppTypography.caption(context).copyWith(
                  color: context.warning,
                ),
              ),
            ),
          if (task.unknown != null) ...<Widget>[
            const SizedBox(height: 6),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(8),
              decoration: BoxDecoration(
                border: Border.all(color: context.borderPrimary),
                borderRadius: BorderRadius.circular(8),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    '待核实：${describeRsiUnknownVerdict(task.unknown!.verdict)}',
                    style: const TextStyle(fontSize: 11),
                  ),
                  if (task.unknown!.reason.isNotEmpty)
                    Text(
                      task.unknown!.reason,
                      style: AppTypography.caption(context),
                    ),
                  if (task.unknown!.allowedActions.isNotEmpty)
                    Text(
                      '允许动作：${task.unknown!.allowedActions.join('、')}',
                      style: AppTypography.caption(context),
                    ),
                ],
              ),
            ),
          ],
          if (task.lastError.isNotEmpty) ...<Widget>[
            const SizedBox(height: 6),
            SelectableText(
              task.lastError,
              style: TextStyle(color: context.error, fontSize: 11, height: 1.4),
            ),
          ],
          if (task.retryDisabledReason.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                task.retryDisabledReason,
                style: AppTypography.caption(context).copyWith(
                  color: context.warning,
                ),
              ),
            ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 4,
            children: <Widget>[
              if (task.retryMode != RsiRetryMode.none)
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _control(
                          'retry:${task.campaignId}',
                          () => ref
                              .read(rsiTasksProvider.notifier)
                              .controlCampaign(task.campaignId, 'retry'),
                        )
                      : null,
                  child: Text(
                    task.retryMode == RsiRetryMode.reconcile
                        ? '核实并重试'
                        : '重试',
                  ),
                ),
              if (task.pendingApproval)
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => setState(() => _expanded = true)
                      : null,
                  child: const Text('前往审批'),
                ),
              if (canPause)
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _control(
                          'pause:${task.campaignId}',
                          () => ref
                              .read(rsiTasksProvider.notifier)
                              .controlCampaign(task.campaignId, 'pause'),
                        )
                      : null,
                  child: const Text('暂停'),
                ),
              if (canResume)
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _control(
                          'resume:${task.campaignId}',
                          () => ref
                              .read(rsiTasksProvider.notifier)
                              .controlCampaign(task.campaignId, 'resume'),
                        )
                      : null,
                  child: const Text('恢复'),
                ),
              if (task.canCancel)
                OutlinedButton(
                  onPressed: _pendingKey.isEmpty
                      ? () => _control(
                          'cancel:${task.campaignId}',
                          () => ref
                              .read(rsiTasksProvider.notifier)
                              .controlCampaign(task.campaignId, 'cancel'),
                        )
                      : null,
                  child: Text(
                    '取消任务',
                    style: TextStyle(color: context.error),
                  ),
                ),
              OutlinedButton(
                onPressed: _inspecting ? null : () => _inspect(task),
                child: const Text('查看详情'),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Color _phaseColor(RsiPhaseTag tag) {
    return switch (tag) {
      RsiPhaseTag.success => context.success,
      RsiPhaseTag.warning => context.warning,
      RsiPhaseTag.danger => context.error,
      RsiPhaseTag.primary => context.accentPrimary,
      RsiPhaseTag.info => context.textTertiary,
    };
  }
}
