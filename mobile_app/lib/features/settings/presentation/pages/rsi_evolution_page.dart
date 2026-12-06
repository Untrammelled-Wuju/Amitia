import 'package:amitia_app/app/app_routes.dart';
import 'package:amitia_app/core/settings/rsi_status_controller.dart';
import 'package:amitia_app/core/settings/rsi_status_models.dart';
import 'package:amitia_app/core/widgets/amitia_scaffold.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

/// RSI 进化事项查看与控制页。
///
/// 复用普通设置入口，不做复杂管理后台：展示阶段、待审批、原始错误，并提供
/// 来自 `/api/rsi/self-control/execute` 的布尔开关与审批决策。
class RsiEvolutionPage extends ConsumerStatefulWidget {
  const RsiEvolutionPage({super.key});

  @override
  ConsumerState<RsiEvolutionPage> createState() => _RsiEvolutionPageState();
}

class _RsiEvolutionPageState extends ConsumerState<RsiEvolutionPage> {
  String? _pendingKey;
  bool _reflecting = false;

  Future<void> _setSetting(RsiSelfSetting setting, bool value) async {
    setState(() => _pendingKey = setting.key);
    final error =
        await ref.read(rsiStatusProvider.notifier).setSetting(setting, value);
    if (!mounted) return;
    setState(() => _pendingKey = null);
    if (error != null && error.trim().isNotEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(error), backgroundColor: Colors.redAccent),
      );
    }
  }

  Future<void> _decideApproval(String id, bool approved) async {
    setState(() => _pendingKey = 'approval:$id');
    final error = await ref
        .read(rsiStatusProvider.notifier)
        .decideApproval(id, approved);
    if (!mounted) return;
    setState(() => _pendingKey = null);
    if (error != null && error.trim().isNotEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(error), backgroundColor: Colors.redAccent),
      );
    }
  }

  Future<void> _reflect() async {
    setState(() => _reflecting = true);
    final error = await ref.read(rsiStatusProvider.notifier).reflect();
    if (!mounted) return;
    setState(() => _reflecting = false);
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(error == null || error.trim().isEmpty
            ? '已提交手动反思'
            : error),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(rsiStatusProvider);
    return AmitiaScaffold(
      appBar: AmitiaAppBar(
        title: '进化中心',
        showBackButton: true,
        fallbackRoute: AppRoutes.settings,
      ),
      body: state.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (error, stackTrace) => SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              const Text('RSI 状态读取失败：'),
              const SizedBox(height: 8),
              SelectableText(
                '$error\n$stackTrace',
                style: const TextStyle(color: Color(0xFFB3261E)),
              ),
            ],
          ),
        ),
        data: (snapshot) => _buildContent(snapshot),
      ),
    );
  }

  Widget _buildContent(RsiStatusSnapshot snapshot) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
      children: <Widget>[
        _section('任务阶段', <Widget>[
          _row('当前阶段', snapshot.phaseText),
          _row('就绪', snapshot.ready ? '是' : '否'),
          _row('冠军版本', '${snapshot.championRevision}'),
          _row('状态修订', '${snapshot.stateRevision}'),
          _row('未解决断点', '${snapshot.openBreakerCount}'),
          _row('累计进化', '${snapshot.evolutionCount}'),
        ]),
        const SizedBox(height: 16),
        _section('原始错误', _rawErrors(snapshot)),
        const SizedBox(height: 16),
        _section('待审批', _approvals(snapshot)),
        const SizedBox(height: 16),
        _section('可写开关', _switches(snapshot)),
        const SizedBox(height: 24),
        ElevatedButton.icon(
          onPressed: _reflecting ? null : _reflect,
          icon: _reflecting
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.refresh),
          label: const Text('手动反思'),
        ),
      ],
    );
  }

  List<Widget> _rawErrors(RsiStatusSnapshot snapshot) {
    final errors = snapshot.rawErrors();
    if (errors.isEmpty) {
      return <Widget>[const _MutedText('暂无持久化或周期错误')];
    }
    return errors
        .map(
          (error) => Container(
            margin: const EdgeInsets.only(bottom: 8),
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: const Color(0x14B3261E),
              borderRadius: BorderRadius.circular(8),
            ),
            child: SelectableText(
              error,
              style: const TextStyle(color: Color(0xFFB3261E)),
            ),
          ),
        )
        .toList(growable: false);
  }

  List<Widget> _approvals(RsiStatusSnapshot snapshot) {
    if (snapshot.pendingApprovals.isEmpty) {
      return <Widget>[const _MutedText('暂无待审批事项')];
    }
    return snapshot.pendingApprovals.map((approval) {
      return Container(
        margin: const EdgeInsets.only(bottom: 12),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          border: Border.all(color: const Color(0x11000000)),
          borderRadius: BorderRadius.circular(8),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text(approval.summary.isEmpty ? approval.id : approval.summary),
            const SizedBox(height: 4),
            Text('动作：${approval.action}　目标：${approval.target}'),
            Text('状态：${approval.status}（晋级 ${approval.promotionState}）'),
            if (approval.promotionError.trim().isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              SelectableText(
                approval.promotionError,
                style: const TextStyle(color: Color(0xFFB3261E)),
              ),
            ],
            const SizedBox(height: 8),
            Row(
              children: <Widget>[
                OutlinedButton(
                  onPressed: _pendingKey == null
                      ? () => _decideApproval(approval.id, true)
                      : null,
                  child: Text(
                    _pendingKey == 'approval:${approval.id}' ? '处理中…' : '批准',
                  ),
                ),
                const SizedBox(width: 12),
                OutlinedButton(
                  onPressed: _pendingKey == null
                      ? () => _decideApproval(approval.id, false)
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

  List<Widget> _switches(RsiStatusSnapshot snapshot) {
    final toggles =
        snapshot.selfSettings.where((setting) => setting.isBoolToggle).toList();
    if (toggles.isEmpty) {
      return <Widget>[const _MutedText('没有可写的布尔开关')];
    }
    return toggles.map((setting) {
      return SwitchListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(setting.description.isEmpty ? setting.key : setting.description),
        subtitle: Text('${setting.key}（当前 ${setting.value}）'),
        value: setting.boolValue,
        onChanged: _pendingKey == null
            ? (value) => _setSetting(setting, value)
            : null,
      );
    }).toList(growable: false);
  }

  Widget _section(String title, List<Widget> children) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Padding(
          padding: const EdgeInsets.only(bottom: 8),
          child: Text(title, style: Theme.of(context).textTheme.titleMedium),
        ),
        ...children,
      ],
    );
  }

  Widget _row(String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Text('$label：$value'),
    );
  }
}

class _MutedText extends StatelessWidget {
  const _MutedText(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    return Text(text, style: const TextStyle(color: Color(0xFF8A8A8A)));
  }
}
