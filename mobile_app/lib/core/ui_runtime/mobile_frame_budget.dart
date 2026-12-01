import 'dart:math' as math;

class FrameSample {
  const FrameSample({
    required this.buildMicros,
    required this.rasterMicros,
    this.label = '',
  });

  final int buildMicros;
  final int rasterMicros;
  final String label;

  int get totalMicros => buildMicros + rasterMicros;
  double get totalMs => totalMicros / 1000.0;
}

class FrameBudgetSummary {
  const FrameBudgetSummary({
    required this.count,
    required this.p50Ms,
    required this.p95Ms,
    required this.maxMs,
    required this.budgetMs,
    required this.overBudget,
    required this.refreshHz,
  });

  final int count;
  final double p50Ms;
  final double p95Ms;
  final double maxMs;
  final double budgetMs;
  final int overBudget;
  final int refreshHz;

  double get overBudgetRatio => count == 0 ? 0 : overBudget / count;
  bool get withinBudget => count > 0 && p95Ms <= budgetMs;

  Map<String, Object?> toJson() => <String, Object?>{
    'count': count,
    'p50Ms': p50Ms,
    'p95Ms': p95Ms,
    'maxMs': maxMs,
    'budgetMs': budgetMs,
    'overBudget': overBudget,
    'overBudgetRatio': overBudgetRatio,
    'refreshHz': refreshHz,
    'withinBudget': withinBudget,
  };
}

class FrameBudgetRecorder {
  FrameBudgetRecorder({this.limit = 600, this.refreshHz = 60}) {
    if (limit < 1) throw ArgumentError.value(limit, 'limit', 'limit must be positive');
    _validateRefresh(refreshHz);
  }

  final int limit;
  final int refreshHz;
  final List<FrameSample> _samples = <FrameSample>[];

  static const Set<int> supportedRefreshRates = <int>{60, 90, 120, 144};

  static void _validateRefresh(int hz) {
    if (!supportedRefreshRates.contains(hz)) {
      throw ArgumentError.value(hz, 'refreshHz', 'unsupported refresh rate');
    }
  }

  double get budgetMs => 1000.0 / refreshHz;

  int get count => _samples.length;

  void add(FrameSample sample) {
    if (sample.buildMicros < 0 || sample.rasterMicros < 0) {
      throw ArgumentError('frame durations cannot be negative');
    }
    _samples.add(sample);
    while (_samples.length > limit) {
      _samples.removeAt(0);
    }
  }

  void addAll(Iterable<FrameSample> samples) {
    for (final sample in samples) {
      add(sample);
    }
  }

  void clear() => _samples.clear();

  double percentileMs(double percentile) {
    if (_samples.isEmpty) return 0;
    if (percentile <= 0) return _samples.map((sample) => sample.totalMs).reduce(math.min);
    if (percentile >= 1) return _samples.map((sample) => sample.totalMs).reduce(math.max);
    final ordered = _samples.map((sample) => sample.totalMs).toList()..sort();
    final rank = (percentile * ordered.length).ceil() - 1;
    return ordered[rank.clamp(0, ordered.length - 1)];
  }

  FrameBudgetSummary summarize() {
    if (_samples.isEmpty) {
      return FrameBudgetSummary(
        count: 0,
        p50Ms: 0,
        p95Ms: 0,
        maxMs: 0,
        budgetMs: budgetMs,
        overBudget: 0,
        refreshHz: refreshHz,
      );
    }
    final budget = budgetMs;
    return FrameBudgetSummary(
      count: _samples.length,
      p50Ms: percentileMs(0.5),
      p95Ms: percentileMs(0.95),
      maxMs: percentileMs(1),
      budgetMs: budget,
      overBudget: _samples.where((sample) => sample.totalMs > budget).length,
      refreshHz: refreshHz,
    );
  }
}

class PluginListPlan {
  const PluginListPlan({
    required this.total,
    required this.window,
    required this.overscan,
    required this.firstIndex,
    required this.materialized,
    required this.elapsedMicros,
  });

  final int total;
  final int window;
  final int overscan;
  final int firstIndex;
  final int materialized;
  final int elapsedMicros;

  int get lastIndex => firstIndex + materialized - 1;
  bool get coveredAll => materialized >= total;
}

class MobilePluginListBudget {
  const MobilePluginListBudget._();

  static const int defaultWindow = 20;
  static const int defaultOverscan = 2;
  static const int thousand = 1000;

  static PluginListPlan plan({
    required int total,
    int window = defaultWindow,
    int overscan = defaultOverscan,
    int firstIndex = 0,
  }) {
    if (total < 0) throw ArgumentError.value(total, 'total', 'total cannot be negative');
    if (window < 1) throw ArgumentError.value(window, 'window', 'window must be positive');
    if (overscan < 0) throw ArgumentError.value(overscan, 'overscan', 'overscan cannot be negative');
    if (firstIndex < 0) throw ArgumentError.value(firstIndex, 'firstIndex', 'firstIndex cannot be negative');
    final start = firstIndex > total ? total : firstIndex;
    final capacity = window + overscan * 2;
    final materialized = math.min(capacity, math.max(0, total - start));
    return PluginListPlan(
      total: total,
      window: window,
      overscan: overscan,
      firstIndex: start,
      materialized: materialized,
      elapsedMicros: 0,
    );
  }

  static PluginListPlan measure({
    int total = thousand,
    int window = defaultWindow,
    int overscan = defaultOverscan,
    int firstIndex = 0,
    int rounds = 100,
  }) {
    if (rounds < 1) throw ArgumentError.value(rounds, 'rounds', 'rounds must be positive');
    final stopwatch = Stopwatch()..start();
    PluginListPlan plan = MobilePluginListBudget.plan(
      total: total,
      window: window,
      overscan: overscan,
      firstIndex: firstIndex,
    );
    for (var index = 1; index < rounds; index += 1) {
      plan = MobilePluginListBudget.plan(
        total: total,
        window: window,
        overscan: overscan,
        firstIndex: firstIndex,
      );
    }
    stopwatch.stop();
    return PluginListPlan(
      total: plan.total,
      window: plan.window,
      overscan: plan.overscan,
      firstIndex: plan.firstIndex,
      materialized: plan.materialized,
      elapsedMicros: stopwatch.elapsedMicroseconds,
    );
  }
}
