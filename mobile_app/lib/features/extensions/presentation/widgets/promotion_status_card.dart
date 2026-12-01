import 'package:flutter/material.dart';

import '../../../../app/theme/app_colors.dart';
import '../../../../app/theme/app_radius.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../app/theme/app_typography.dart';

class PromotionEventSnapshot {
  const PromotionEventSnapshot({
    required this.sequence,
    required this.stage,
    required this.state,
    this.percentage = 0,
  });

  final int sequence;
  final String stage;
  final String state;
  final int percentage;
}

class PromotionStatusSnapshot {
  const PromotionStatusSnapshot({
    this.goal = '',
    this.entry = '',
    this.evidence = '',
    this.candidate = '',
    this.champion = '',
    this.submitter = '',
    this.publisher = '',
    this.approver = '',
    this.rolledBack = false,
    this.rollbackDigest = '',
    this.events = const <PromotionEventSnapshot>[],
  });

  final String goal;
  final String entry;
  final String evidence;
  final String candidate;
  final String champion;
  final String submitter;
  final String publisher;
  final String approver;
  final bool rolledBack;
  final String rollbackDigest;
  final List<PromotionEventSnapshot> events;
}

class PromotionStatusSummary {
  const PromotionStatusSummary({
    required this.phase,
    required this.phaseLabel,
    required this.authorized,
    required this.rolledBack,
    required this.rollbackVerified,
    required this.percentage,
    required this.warnings,
    required this.events,
  });

  final String phase;
  final String phaseLabel;
  final bool authorized;
  final bool rolledBack;
  final bool rollbackVerified;
  final int percentage;
  final List<String> warnings;
  final List<PromotionEventSnapshot> events;
}

const Map<String, String> _phaseLabels = <String, String>{
  'idle': '未开始',
  'proposed': '已决策',
  'shadow': '影子',
  'canary': '灰度',
  'limited': '受限',
  'expanded': '扩容',
  'full': '全量',
  'rolled_back': '已回滚',
  'rejected': '已拒绝',
  'unknown': '未知阶段',
};

const Map<String, String> _statePhases = <String, String>{
  'proposed': 'proposed',
  'decision': 'proposed',
  'shadow': 'shadow',
  'canary': 'canary',
  'limited': 'limited',
  'expanded': 'expanded',
  'full': 'full',
  'aborting': 'limited',
  'demote': 'limited',
  'rollback': 'rolled_back',
  'rolled_back': 'rolled_back',
  'rejected': 'rejected',
};

const Map<String, String> _stagePhases = <String, String>{
  'decision': 'proposed',
  'shadow': 'shadow',
  'canary-10': 'canary',
  'canary-50': 'canary',
  'canary': 'canary',
  'full': 'full',
  'observe': 'full',
  'regress': 'full',
  'demote': 'limited',
  'rollback': 'rolled_back',
  'verify': 'rolled_back',
};

String promotionPhaseOf(String state, String stage) {
  final normalizedState = state.trim().toLowerCase();
  if (normalizedState.isNotEmpty) {
    return _statePhases[normalizedState] ?? 'unknown';
  }
  final normalizedStage = stage.trim().toLowerCase();
  if (normalizedStage.isNotEmpty) {
    return _stagePhases[normalizedStage] ?? 'unknown';
  }
  return 'idle';
}

String promotionPhaseLabel(String phase) => _phaseLabels[phase] ?? _phaseLabels['unknown']!;

PromotionStatusSummary projectPromotionStatusSummary(
  PromotionStatusSnapshot snapshot,
) {
  final ordered = List<PromotionEventSnapshot>.of(snapshot.events)
    ..sort((left, right) {
      final bySequence = left.sequence.compareTo(right.sequence);
      if (bySequence != 0) return bySequence;
      final byStage = left.stage.compareTo(right.stage);
      if (byStage != 0) return byStage;
      return left.state.compareTo(right.state);
    });
  final warnings = <String>[];
  var phase = 'idle';
  for (final event in ordered) {
    if (event.state.trim().isEmpty && event.stage.trim().isEmpty) {
      continue;
    }
    phase = promotionPhaseOf(event.state, event.stage);
  }
  if (phase == 'idle' && snapshot.rolledBack) {
    phase = 'rolled_back';
  }
  if (phase == 'unknown') {
    warnings.add('未识别的晋升状态');
  }

  final submitter = snapshot.submitter.trim();
  final publisher = snapshot.publisher.trim();
  final approver = snapshot.approver.trim();
  final evidence = snapshot.evidence.trim();
  if (submitter.isNotEmpty && submitter == publisher) {
    warnings.add('提交主体与发布主体兼任');
  }
  if (approver.isEmpty) {
    warnings.add('缺少审批主体');
  }
  if (evidence.isEmpty) {
    warnings.add('缺少密封证据摘要');
  }
  final authorized =
      submitter.isNotEmpty &&
      publisher.isNotEmpty &&
      submitter != publisher &&
      approver.isNotEmpty &&
      evidence.isNotEmpty &&
      phase != 'rolled_back' &&
      phase != 'rejected';
  if (!authorized && phase != 'idle') {
    warnings.add('发布授权未就绪');
  }

  final rollbackDigest = snapshot.rollbackDigest.trim();
  if (snapshot.rolledBack && rollbackDigest.isEmpty) {
    warnings.add('回滚缺少校验摘要');
  }
  if (phase == 'rolled_back' && !snapshot.rolledBack) {
    warnings.add('状态显示已回滚但回滚标记缺失');
  }
  if (snapshot.goal.trim().isEmpty) {
    warnings.add('未提供进化目标');
  }

  var percentage = 0;
  for (final event in ordered) {
    percentage = event.percentage < 0
        ? 0
        : event.percentage > 100
        ? 100
        : event.percentage;
  }

  return PromotionStatusSummary(
    phase: phase,
    phaseLabel: promotionPhaseLabel(phase),
    authorized: authorized,
    rolledBack: snapshot.rolledBack,
    rollbackVerified: snapshot.rolledBack && rollbackDigest.isNotEmpty,
    percentage: percentage,
    warnings: warnings,
    events: ordered,
  );
}

class PromotionStatusCard extends StatelessWidget {
  const PromotionStatusCard({super.key, required this.snapshot});

  final PromotionStatusSnapshot snapshot;

  @override
  Widget build(BuildContext context) {
    final summary = projectPromotionStatusSummary(snapshot);
    return Container(
      margin: EdgeInsets.only(top: AppSpacing.lg),
      padding: EdgeInsets.all(AppSpacing.md),
      decoration: BoxDecoration(
        color: context.surfacePrimary,
        borderRadius: AppRadius.brMedium,
        border: Border.all(color: context.borderPrimary, width: 0.5),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text('进化晋升状态（只读）', style: AppTypography.label(context)),
              ),
              _PromotionTag(
                label: summary.phaseLabel,
                color: summary.phase == 'full'
                    ? context.success
                    : context.textTertiary,
              ),
              SizedBox(width: AppSpacing.xs),
              _PromotionTag(
                label: '灰度 ${summary.percentage}%',
                color: context.textTertiary,
              ),
            ],
          ),
          SizedBox(height: AppSpacing.sm),
          _PromotionRow(label: '进化目标', value: snapshot.goal),
          _PromotionRow(label: '目标入口', value: snapshot.entry),
          _PromotionRow(label: '候选', value: snapshot.candidate),
          _PromotionRow(label: '冠军', value: snapshot.champion),
          _PromotionRow(label: '证据摘要', value: snapshot.evidence),
          _PromotionRow(label: '提交主体', value: snapshot.submitter),
          _PromotionRow(label: '发布主体', value: snapshot.publisher),
          _PromotionRow(label: '审批主体', value: snapshot.approver),
          _PromotionRow(
            label: '发布授权',
            value: summary.authorized ? '就绪' : '未就绪',
          ),
          _PromotionRow(
            label: '回滚校验',
            value: summary.rollbackVerified
                ? '通过'
                : summary.rolledBack
                ? '缺少摘要'
                : '未回滚',
          ),
          if (summary.warnings.isNotEmpty) ...[
            SizedBox(height: AppSpacing.sm),
            for (final warning in summary.warnings)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Text(
                  warning,
                  style: AppTypography.caption(
                    context,
                  ).copyWith(color: context.warning),
                ),
              ),
          ],
          if (summary.events.isEmpty) ...[
            SizedBox(height: AppSpacing.sm),
            Text(
              '暂无晋升状态',
              style: AppTypography.caption(
                context,
              ).copyWith(color: context.textTertiary),
            ),
          ] else ...[
            SizedBox(height: AppSpacing.sm),
            for (final event in summary.events)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Text(
                  '#${event.sequence} ${event.state.isEmpty ? event.stage : event.state} · '
                  '${promotionPhaseLabel(promotionPhaseOf(event.state, event.stage))}',
                  style: AppTypography.caption(
                    context,
                  ).copyWith(color: context.textSecondary),
                ),
              ),
          ],
        ],
      ),
    );
  }
}

class _PromotionTag extends StatelessWidget {
  const _PromotionTag({required this.label, required this.color});

  final String label;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: AppRadius.brSmall,
      ),
      child: Text(
        label,
        style: AppTypography.caption(context).copyWith(color: color),
      ),
    );
  }
}

class _PromotionRow extends StatelessWidget {
  const _PromotionRow({required this.label, required this.value});

  final String label;
  final String value;

  @override
  Widget build(BuildContext context) {
    final text = value.trim().isEmpty ? '未提供' : value.trim();
    return Padding(
      padding: const EdgeInsets.only(top: 2),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 72,
            child: Text(
              label,
              style: AppTypography.caption(
                context,
              ).copyWith(color: context.textTertiary),
            ),
          ),
          Expanded(
            child: Text(
              text,
              style: AppTypography.caption(
                context,
              ).copyWith(color: context.textSecondary),
            ),
          ),
        ],
      ),
    );
  }
}
