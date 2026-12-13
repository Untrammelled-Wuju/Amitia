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
  static const Map<String, String> _historyKindLabels = <String, String>{
    'cycle': '进化周期',
    'reflection': '经验反思',
    'selfControl': '自我控制',
    'capability': '能力获取',
    'toolRanking': '工具排序',
  };
  static const int _historyLimit = 40;

  String? _pendingKey;
  bool _reflecting = false;
  Map<String, dynamic>? _budget;
  final TextEditingController _budgetController = TextEditingController();
  String _historyKind = 'cycle';
  RsiHistoryPage? _historyPage;
  bool _historyLoading = false;
  String? _historyError;

  @override
  void initState() {
    super.initState();
    _loadBudget();
    _loadHistory();
  }

  @override
  void dispose() {
    _budgetController.dispose();
    super.dispose();
  }

  Future<void> _loadBudget() async {
    try {
      final budget = await ref.read(rsiStatusProvider.notifier).loadBudget();
      if (!mounted) return;
      setState(() {
        _budget = budget;
        final global = budget['global'];
        if (global is Map && global['limit'] != null) {
          _budgetController.text = '${global['limit']}';
        }
      });
    } catch (_) {
      if (!mounted) return;
      setState(() => _budget = null);
    }
  }

  Future<void> _saveBudget() async {
    final raw = _budgetController.text.trim();
    final limit = int.tryParse(raw);
    if (limit == null || limit < 0) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('请输入有效的非负整数预算上限')),
      );
      return;
    }
    setState(() => _pendingKey = 'budget');
    final error =
        await ref.read(rsiStatusProvider.notifier).updateGlobalBudgetLimit(limit);
    if (!mounted) return;
    setState(() => _pendingKey = null);
    await _loadBudget();
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(error == null || error.trim().isEmpty ? '已更新预算上限' : error),
      ),
    );
  }

  Future<void> _loadHistory() => _loadHistoryAt(_historyLimit, 0);

  Future<void> _loadHistoryAt(int limit, int offset) async {
    setState(() {
      _historyLoading = true;
      _historyError = null;
    });
    try {
      final page = await ref
          .read(rsiStatusProvider.notifier)
          .loadHistory(kind: _historyKind, limit: limit, offset: offset);
      if (!mounted) return;
      setState(() {
        _historyPage = page;
        _historyLoading = false;
      });
    } catch (cause, stackTrace) {
      if (!mounted) return;
      setState(() {
        _historyPage = null;
        _historyLoading = false;
        _historyError = '$cause\n$stackTrace';
      });
    }
  }

  Future<void> _changeHistoryKind(String? kind) async {
    if (kind == null || kind == _historyKind) return;
    setState(() => _historyKind = kind);
    await _loadHistory();
  }

  Future<void> _rollback(String targetId) async {
    setState(() => _pendingKey = 'rollback:$targetId');
    final snapshot = ref.read(rsiStatusProvider).valueOrNull;
    final error = await ref
        .read(rsiStatusProvider.notifier)
        .rollbackTarget(
          targetId,
          reason: '移动端进化中心撤销',
          expectedRevision: snapshot?.championRevision,
        );
    if (!mounted) return;
    setState(() => _pendingKey = null);
    await _loadHistory();
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(
          error == null || error.trim().isEmpty ? '已提交撤销' : error,
        ),
      ),
    );
  }

  RsiRollbackState? _rollbackStateFor(
    RsiStatusSnapshot snapshot,
    String targetId,
  ) {
    if (targetId.isEmpty) return null;
    for (final state in snapshot.rollbackStates) {
      if (state.targetId == targetId) return state;
    }
    return null;
  }

  String _rollbackStateText(RsiRollbackState? state) {
    if (state == null) return '无状态';
    if (state.available) return '可撤销 · ${state.priorSnapshots} 快照';
    if (state.bindingModified) return '绑定已修改';
    return '无可撤销快照';
  }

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
        _budgetSection(),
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
        const SizedBox(height: 16),
        _historySection(snapshot),
        const SizedBox(height: 16),
        _rollbackSection(snapshot),
      ],
    );
  }

  Widget _budgetSection() {
    final budget = _budget;
    if (budget == null) {
      return _section('实验预算', <Widget>[
        Row(
          children: <Widget>[
            const Expanded(child: _MutedText('预算读取失败，重启后重试')),
            IconButton(
              onPressed: _loadBudget,
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
      ]);
    }
    final global = budget['global'];
    final limit = global is Map ? '${global['limit'] ?? '-'}' : '-';
    final remaining = global is Map ? '${global['remaining'] ?? '-'}' : '-';
    final used = global is Map ? '${global['used'] ?? 0}' : '0';
    return _section('实验预算', <Widget>[
      _row('全局硬上限', limit),
      _row('剩余额度', remaining),
      _row('已用额度', used),
      const SizedBox(height: 8),
      TextField(
        controller: _budgetController,
        keyboardType: TextInputType.number,
        decoration: const InputDecoration(
          labelText: '新的全局预算上限',
          border: OutlineInputBorder(),
        ),
      ),
      const SizedBox(height: 8),
      OutlinedButton(
        onPressed: _pendingKey == null ? _saveBudget : null,
        child: Text(_pendingKey == 'budget' ? '提交中…' : '更新预算上限'),
      ),
    ]);
  }

  Widget _historySection(RsiStatusSnapshot snapshot) {
    final page = _historyPage;
    final total = page?.total ?? 0;
    final offset = page?.offset ?? 0;
    return _section('进化历史', <Widget>[
      Row(
        children: <Widget>[
          Expanded(
            child: DropdownButtonFormField<String>(
              initialValue: _historyKind,
              decoration: const InputDecoration(
                labelText: '记录类型',
                border: OutlineInputBorder(),
                isDense: true,
              ),
              items: <DropdownMenuItem<String>>[
                for (final entry in _historyKindLabels.entries)
                  DropdownMenuItem<String>(
                    value: entry.key,
                    child: Text(entry.value),
                  ),
              ],
              onChanged:
                  _historyLoading ? null : _changeHistoryKind,
            ),
          ),
          const SizedBox(width: 12),
          Text('共 $total 条'),
        ],
      ),
      const SizedBox(height: 8),
      if (_historyLoading)
        const Padding(
          padding: EdgeInsets.symmetric(vertical: 12),
          child: Center(child: CircularProgressIndicator()),
        )
      else if (_historyError != null)
        SelectableText(
          _historyError!,
          style: const TextStyle(color: Color(0xFFB3261E)),
        )
      else if (page == null || page.history.isEmpty)
        const _MutedText('暂无历史记录')
      else
        ...page.history.map(
          (record) => _historyCard(snapshot, record),
        ),
      if (page != null && !_historyLoading && total > 0)
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: <Widget>[
            Text(
              '${offset + 1}-${(offset + page.history.length).clamp(0, total)} / $total',
            ),
            Row(
              children: <Widget>[
                OutlinedButton(
                  onPressed:
                      offset <= 0 || _historyLoading
                          ? null
                          : () => _loadHistoryAt(page.limit, offset - page.limit),
                  child: const Text('上一页'),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed:
                      offset + page.history.length >= total || _historyLoading
                          ? null
                          : () => _loadHistoryAt(page.limit, offset + page.limit),
                  child: const Text('下一页'),
                ),
              ],
            ),
          ],
        ),
    ]);
  }

  Widget _historyCard(RsiStatusSnapshot snapshot, RsiHistoryRecord record) {
    final rollback = _rollbackStateFor(snapshot, record.targetId);
    final target =
        record.targetId.isNotEmpty
            ? record.targetId
            : (record.goalId.isNotEmpty ? record.goalId : '-');
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        border: Border.all(color: const Color(0x11000000)),
        borderRadius: BorderRadius.circular(8),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(record.refId.isEmpty ? '${record.kind} #${record.seq}' : record.refId),
          const SizedBox(height: 4),
          Text(
            '类型：${_historyKindLabels[record.kind] ?? record.kind}　目标：$target',
          ),
          Text(
            'Champion：${record.championVersion.isEmpty ? '-' : record.championVersion}　状态：${record.statusLabel}',
          ),
          Text('撤销状态：${_rollbackStateText(rollback)}'),
          Text('记录时间：${record.createdAt}'),
          if (rollback?.available == true) ...<Widget>[
            const SizedBox(height: 8),
            OutlinedButton(
              onPressed:
                  _pendingKey == null
                      ? () => _rollback(record.targetId)
                      : null,
              child: Text(
                _pendingKey == 'rollback:${record.targetId}'
                    ? '撤销中…'
                    : '撤销',
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _rollbackSection(RsiStatusSnapshot snapshot) {
    final available =
        snapshot.rollbackStates
            .where((state) => state.available)
            .toList(growable: false);
    if (available.isEmpty) {
      return _section('可撤销目标', <Widget>[
        const _MutedText('暂无可撤销目标'),
      ]);
    }
    return _section(
      '可撤销目标',
      available.map((state) {
        return Container(
          margin: const EdgeInsets.only(bottom: 8),
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(
            border: Border.all(color: const Color(0x11000000)),
            borderRadius: BorderRadius.circular(8),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(state.targetId),
              const SizedBox(height: 4),
              Text(
                'Champion：${state.championVersion.isEmpty ? '-' : state.championVersion}　可回退快照：${state.priorSnapshots}',
              ),
              const SizedBox(height: 8),
              OutlinedButton(
                onPressed:
                    _pendingKey == null ? () => _rollback(state.targetId) : null,
                child: Text(
                  _pendingKey == 'rollback:${state.targetId}'
                      ? '撤销中…'
                      : '撤销该目标',
                ),
              ),
            ],
          ),
        );
      }).toList(growable: false),
    );
  }

  List<Widget> _rawErrors(RsiStatusSnapshot snapshot) {    final errors = snapshot.rawErrors();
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
