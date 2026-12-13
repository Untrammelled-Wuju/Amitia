import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../../app/app_routes.dart';
import '../../../../app/theme/app_typography.dart';
import '../../../../core/services/providers.dart';
import '../../../../core/widgets/amitia_scaffold.dart';

final _temporalConfigProvider = FutureProvider<Map<String, dynamic>?>((
  ref,
) async {
  return ref.read(temporalServiceProvider).config();
});

class TemporalSettingsPage extends ConsumerStatefulWidget {
  const TemporalSettingsPage({super.key});

  @override
  ConsumerState<TemporalSettingsPage> createState() =>
      _TemporalSettingsPageState();
}

class _TemporalSettingsPageState extends ConsumerState<TemporalSettingsPage> {
  bool _enabled = true;
  bool _holidayAwareness = true;
  bool _daypartAwareness = true;
  bool _memoryResonance = true;
  bool _allowSharedDateMention = true;
  bool _quietEnabled = false;
  String _quietStart = '23:00';
  String _quietEnd = '07:00';
  String _locale = 'zh-CN';
  int _weekStart = 1;
  String _hemisphere = 'unknown';
  String _holidayRegion = '';
  bool _loaded = false;
  bool _saving = false;

  void _applyConfig(Map<String, dynamic>? config) {
    if (config == null || _loaded) return;
    _enabled = config['enabled'] != false;
    _holidayAwareness = config['holidayAwareness'] != false;
    _daypartAwareness = config['daypartAwareness'] != false;
    _memoryResonance = config['memoryResonance'] != false;
    _allowSharedDateMention = config['allowSharedDateMention'] != false;
    _locale = (config['locale'] ?? 'zh-CN').toString();
    _weekStart = config['weekStart'] is int ? config['weekStart'] as int : 1;
    _hemisphere = (config['hemisphere'] ?? 'unknown').toString();
    _holidayRegion = (config['holidayRegion'] ?? '').toString();
    try {
      final quiet = jsonDecode(
        (config['quietHoursJson'] ?? '{}').toString(),
      ) as Map<String, dynamic>;
      _quietEnabled = quiet['enabled'] == true;
      _quietStart = (quiet['start'] ?? '23:00').toString();
      _quietEnd = (quiet['end'] ?? '07:00').toString();
    } catch (_) {
      _quietEnabled = false;
      _quietStart = '23:00';
      _quietEnd = '07:00';
    }
    _loaded = true;
  }

  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      await ref.read(temporalServiceProvider).updateConfig(<String, dynamic>{
        'enabled': _enabled,
        'holidayAwareness': _holidayAwareness,
        'daypartAwareness': _daypartAwareness,
        'memoryResonance': _memoryResonance,
        'allowSharedDateMention': _allowSharedDateMention,
        'locale': _locale,
        'weekStart': _weekStart,
        'hemisphere': _hemisphere,
        'holidayRegion': _holidayRegion,
        'quietHoursJson': jsonEncode(<String, dynamic>{
          'enabled': _quietEnabled,
          'start': _quietStart,
          'end': _quietEnd,
        }),
      });
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('时间感知设置已保存')),
        );
      }
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final configAsync = ref.watch(_temporalConfigProvider);
    return AmitiaScaffold(
      appBar: AmitiaAppBar(
        title: '时间感知设置',
        showBackButton: true,
        fallbackRoute: AppRoutes.settings,
      ),
      body: configAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (error, stack) => Center(child: Text('加载失败：$error')),
        data: (config) {
          _applyConfig(config);
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              Text(
                '时间上下文来自 Core 所在操作系统的本地时钟与本地时区，不可手动设置。',
                style: AppTypography.caption(context),
              ),
              const SizedBox(height: 12),
              SwitchListTile(
                title: const Text('时间感知'),
                value: _enabled,
                onChanged: (value) => setState(() => _enabled = value),
              ),
              SwitchListTile(
                title: const Text('节日感知'),
                value: _holidayAwareness,
                onChanged: (value) =>
                    setState(() => _holidayAwareness = value),
              ),
              SwitchListTile(
                title: const Text('时段感知'),
                value: _daypartAwareness,
                onChanged: (value) =>
                    setState(() => _daypartAwareness = value),
              ),
              SwitchListTile(
                title: const Text('记忆时间共振'),
                value: _memoryResonance,
                onChanged: (value) =>
                    setState(() => _memoryResonance = value),
              ),
              SwitchListTile(
                title: const Text('允许共享日期提及'),
                value: _allowSharedDateMention,
                onChanged: (value) =>
                    setState(() => _allowSharedDateMention = value),
              ),
              SwitchListTile(
                title: const Text('启用安静时段'),
                subtitle: Text('$_quietStart 至 $_quietEnd（按系统本地时间）'),
                value: _quietEnabled,
                onChanged: (value) => setState(() => _quietEnabled = value),
              ),
              const SizedBox(height: 16),
              FilledButton(
                onPressed: _saving ? null : _save,
                child: Text(_saving ? '保存中…' : '保存设置'),
              ),
            ],
          );
        },
      ),
    );
  }
}
