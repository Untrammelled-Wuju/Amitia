import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_spacing.dart';
import '../../../../core/models/observability.dart';
import '../../../../core/services/providers.dart';
import '../../../../core/widgets/amitia_button.dart';
import '../../../../core/widgets/amitia_scaffold.dart';

class MyObservabilityPage extends ConsumerStatefulWidget {
  const MyObservabilityPage({super.key});

  @override
  ConsumerState<MyObservabilityPage> createState() => _MyObservabilityPageState();
}

class _MyObservabilityPageState extends ConsumerState<MyObservabilityPage> {
  static const int _pageSize = 20;

  bool _loading = true;
  String? _error;
  MyObservabilityOverview? _overview;
  MyObservabilityPageData<MyObservabilityInteraction>? _interactions;
  MyObservabilityPageData<MyObservabilityAuditEvent>? _audit;
  int _interactionPage = 1;
  int _auditPage = 1;

  @override
  void initState() {
    super.initState();
    Future.microtask(_loadAll);
  }

  Future<void> _loadAll() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final service = ref.read(observabilityServiceProvider);
      final results = await Future.wait<dynamic>([
        service.overview(),
        service.interactions(page: _interactionPage, limit: _pageSize),
        service.audit(page: _auditPage, limit: _pageSize),
      ]);
      if (!mounted) return;
      setState(() {
        _overview = results[0] as MyObservabilityOverview;
        _interactions =
            results[1] as MyObservabilityPageData<MyObservabilityInteraction>;
        _audit = results[2] as MyObservabilityPageData<MyObservabilityAuditEvent>;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  Future<void> _changeInteractionPage(int page) async {
    setState(() => _interactionPage = page);
    try {
      final data = await ref
          .read(observabilityServiceProvider)
          .interactions(page: page, limit: _pageSize);
      if (!mounted) return;
      setState(() => _interactions = data);
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = e.toString());
    }
  }

  Future<void> _changeAuditPage(int page) async {
    setState(() => _auditPage = page);
    try {
      final data = await ref
          .read(observabilityServiceProvider)
          .audit(page: page, limit: _pageSize);
      if (!mounted) return;
      setState(() => _audit = data);
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return AmitiaScaffold(
      appBar: AmitiaAppBar(
        title: '我的运行状态',
        showBackButton: true,
        fallbackRoute: AppRoutes.settings,
        actions: [
          AmitiaIconButton(
            icon: Icons.refresh,
            tooltip: '刷新',
            onPressed: _loadAll,
          ),
        ],
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
              ? Center(child: Text('加载失败：$_error'))
              : _buildBody(context),
    );
  }

  Widget _buildBody(BuildContext context) {
    final overview = _overview;
    if (overview == null) {
      return const Center(child: Text('暂无运行状态数据'));
    }
    return ListView(
      padding: EdgeInsets.all(AppSpacing.pagePadding),
      children: [
        _summaryCard(context, overview),
        const SizedBox(height: 12),
        _queuesCard(context, overview.queues),
        const SizedBox(height: 12),
        _interactionsCard(context),
        const SizedBox(height: 12),
        _auditCard(context),
      ],
    );
  }

  Widget _summaryCard(BuildContext context, MyObservabilityOverview overview) {
    return Card(
      child: Padding(
        padding: EdgeInsets.all(AppSpacing.md),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    '空间 ${overview.spaceId.isEmpty ? "—" : overview.spaceId}',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                Text(
                  overview.degraded ? '降级' : '正常',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ],
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 12,
              runSpacing: 8,
              children: [
                _metric(context, '活跃交互', '${overview.summary.activeInteractions}'),
                _metric(context, '排队任务', '${overview.summary.queuedTasks}'),
                _metric(context, '本空间交互', '${overview.summary.interactions}'),
                _metric(context, '本空间投递', '${overview.summary.deliveries}'),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _metric(BuildContext context, String label, String value) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(value, style: Theme.of(context).textTheme.titleLarge),
          Text(label, style: Theme.of(context).textTheme.bodySmall),
        ],
      );

  Widget _queuesCard(BuildContext context, List<MyObservabilityQueue> queues) {
    return Card(
      child: Padding(
        padding: EdgeInsets.all(AppSpacing.md),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('队列深度', style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 8),
            if (queues.isEmpty)
              const Text('当前没有排队任务')
            else
              for (final queue in queues)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Row(
                    children: [
                      Expanded(child: Text(queue.name)),
                      Text('${queue.depth}'),
                      const SizedBox(width: 12),
                      Text(queue.status),
                    ],
                  ),
                ),
          ],
        ),
      ),
    );
  }

  Widget _interactionsCard(BuildContext context) {
    final page = _interactions;
    return Card(
      child: Padding(
        padding: EdgeInsets.all(AppSpacing.md),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('交互记录', style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 8),
            if (page == null || page.items.isEmpty)
              const Text('当前空间没有交互记录')
            else
              for (final item in page.items)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(item.id, style: Theme.of(context).textTheme.bodySmall),
                      Text('${item.status} · ${item.path} · 优先级 ${item.priority}'),
                    ],
                  ),
                ),
            const SizedBox(height: 8),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                AmitiaButton(
                  label: '上一页',
                  isPrimary: false,
                  outlined: true,
                  onPressed: page == null || page.page <= 1
                      ? null
                      : () => _changeInteractionPage(page.page - 1),
                ),
                Text('第 ${page?.page ?? 1} 页 / 共 ${page?.total ?? 0} 条'),
                AmitiaButton(
                  label: '下一页',
                  isPrimary: false,
                  outlined: true,
                  onPressed: page == null || !page.hasMore
                      ? null
                      : () => _changeInteractionPage(page.page + 1),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _auditCard(BuildContext context) {
    final page = _audit;
    return Card(
      child: Padding(
        padding: EdgeInsets.all(AppSpacing.md),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('安全审计', style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 8),
            if (page == null || page.items.isEmpty)
              const Text('当前空间没有审计事件')
            else
              for (final item in page.items)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(item.eventType, style: Theme.of(context).textTheme.bodySmall),
                      Text('${item.severity} · ${item.outcome} · ${item.occurredAt}'),
                    ],
                  ),
                ),
            const SizedBox(height: 8),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                AmitiaButton(
                  label: '上一页',
                  isPrimary: false,
                  outlined: true,
                  onPressed: page == null || page.page <= 1
                      ? null
                      : () => _changeAuditPage(page.page - 1),
                ),
                Text('第 ${page?.page ?? 1} 页 / 共 ${page?.total ?? 0} 条'),
                AmitiaButton(
                  label: '下一页',
                  isPrimary: false,
                  outlined: true,
                  onPressed: page == null || !page.hasMore
                      ? null
                      : () => _changeAuditPage(page.page + 1),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
