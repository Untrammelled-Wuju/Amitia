import 'dart:math' as math;

class PluginFrameCost {
  const PluginFrameCost({
    required this.pluginId,
    required this.buildMicros,
    required this.rasterMicros,
    this.measured = false,
  });

  final String pluginId;
  final int buildMicros;
  final int rasterMicros;
  final bool measured;

  int get totalMicros => buildMicros + rasterMicros;
}

class PluginDropFrameRow {
  const PluginDropFrameRow({
    required this.pluginCount,
    required this.frameMicros,
    required this.budgetMicros,
    required this.dropped,
    required this.realPlugins,
  });

  final int pluginCount;
  final int frameMicros;
  final int budgetMicros;
  final bool dropped;
  final int realPlugins;

  double get frameMs => frameMicros / 1000.0;
  bool get withinBudget => !dropped;
}

class PluginFrameBenchResult {
  const PluginFrameBenchResult({required this.rows, required this.refreshHz, required this.realPluginsAvailable});

  final List<PluginDropFrameRow> rows;
  final int refreshHz;
  final bool realPluginsAvailable;

  bool get blocked => !realPluginsAvailable;
  int get firstDropAt => rows.where((row) => row.dropped).isEmpty ? 0 : rows.firstWhere((row) => row.dropped).pluginCount;
}

class MobilePluginFrameBench {
  const MobilePluginFrameBench._();

  static const List<int> counts = <int>[1, 3, 5, 10];

  static int budgetMicrosFor(int refreshHz) {
    if (!const <int>[60, 90, 120].contains(refreshHz)) {
      throw ArgumentError.value(refreshHz, 'refreshHz', 'unsupported refresh rate');
    }
    return (1000000 / refreshHz).floor();
  }

  static PluginFrameBenchResult run({
    required List<PluginFrameCost> plugins,
    int refreshHz = 60,
    int baseMicros = 4000,
  }) {
    if (plugins.isEmpty) throw ArgumentError('at least one plugin cost is required');
    if (baseMicros < 0) throw ArgumentError.value(baseMicros, 'baseMicros', 'base cannot be negative');
    final budget = budgetMicrosFor(refreshHz);
    final realCount = plugins.where((plugin) => plugin.measured).length;
    final rows = <PluginDropFrameRow>[];
    for (final count in counts) {
      final selected = plugins.take(count).toList(growable: false);
      final cost = baseMicros + selected.fold<int>(0, (sum, plugin) => sum + plugin.totalMicros);
      rows.add(
        PluginDropFrameRow(
          pluginCount: count,
          frameMicros: cost,
          budgetMicros: budget,
          dropped: cost > budget,
          realPlugins: math.min(count, realCount),
        ),
      );
    }
    return PluginFrameBenchResult(rows: rows, refreshHz: refreshHz, realPluginsAvailable: realCount > 0);
  }

  static List<PluginFrameCost> synthetic({int count = 10, int buildMicros = 1500, int rasterMicros = 500}) {
    if (count < 1) throw ArgumentError.value(count, 'count', 'count must be positive');
    return List<PluginFrameCost>.generate(
      count,
      (index) => PluginFrameCost(
        pluginId: 'synthetic.$index',
        buildMicros: buildMicros,
        rasterMicros: rasterMicros,
      ),
      growable: false,
    );
  }

  static PluginFrameBenchResult syntheticBench({int refreshHz = 60, int count = 10}) {
    return run(plugins: synthetic(count: math.max(count, 10)), refreshHz: refreshHz);
  }
}
