import 'package:amitia_app/core/ui_runtime/mobile_frame_budget.dart';
import 'package:flutter_test/flutter_test.dart';

FrameSample _sample(double ms, {double raster = 0}) =>
    FrameSample(buildMicros: (ms * 1000).round(), rasterMicros: (raster * 1000).round());

void main() {
  test('empty recorder summarizes to zero without dividing by zero', () {
    final summary = FrameBudgetRecorder().summarize();
    expect(summary.count, 0);
    expect(summary.p95Ms, 0);
    expect(summary.overBudgetRatio, 0);
    expect(summary.withinBudget, isFalse);
  });

  test('percentiles follow nearest rank on known samples', () {
    final recorder = FrameBudgetRecorder()
      ..addAll([for (var index = 1; index <= 100; index += 1) _sample(index.toDouble())]);
    final summary = recorder.summarize();
    expect(summary.p50Ms, 50);
    expect(summary.p95Ms, 95);
    expect(summary.maxMs, 100);
  });

  test('60Hz budget is 16.67ms and over-budget frames are counted', () {
    final recorder = FrameBudgetRecorder(refreshHz: 60)
      ..add(_sample(10))
      ..add(_sample(20))
      ..add(_sample(30));
    final summary = recorder.summarize();
    expect(summary.budgetMs, closeTo(16.6667, 0.01));
    expect(summary.overBudget, 2);
    expect(summary.overBudgetRatio, closeTo(2 / 3, 0.0001));
    expect(summary.withinBudget, isFalse);
  });

  test('90Hz and 120Hz budgets narrow with refresh rate', () {
    expect(FrameBudgetRecorder(refreshHz: 90).budgetMs, closeTo(11.111, 0.01));
    expect(FrameBudgetRecorder(refreshHz: 120).budgetMs, 8.333333333333334);
  });

  test('unsupported refresh rates are rejected', () {
    expect(() => FrameBudgetRecorder(refreshHz: 75), throwsA(isA<ArgumentError>()));
  });

  test('a p95 inside the budget reports within budget', () {
    final recorder = FrameBudgetRecorder()
      ..addAll([for (var index = 0; index < 20; index += 1) _sample(12)]);
    expect(recorder.summarize().withinBudget, isTrue);
  });

  test('recorder keeps a bounded ring of samples', () {
    final recorder = FrameBudgetRecorder(limit: 3)
      ..addAll([_sample(1), _sample(2), _sample(3), _sample(4)]);
    expect(recorder.count, 3);
    expect(recorder.percentileMs(1), 4);
  });

  test('negative frame durations are rejected', () {
    expect(
      () => FrameBudgetRecorder().add(const FrameSample(buildMicros: -1, rasterMicros: 0)),
      throwsA(isA<ArgumentError>()),
    );
  });

  test('raster time participates in the total', () {
    final recorder = FrameBudgetRecorder()..add(_sample(8, raster: 10));
    expect(recorder.summarize().p95Ms, 18);
  });

  test('plugin list plan materializes only the window plus overscan', () {
    final plan = MobilePluginListBudget.plan(total: 1000);
    expect(plan.materialized, 24);
    expect(plan.firstIndex, 0);
    expect(plan.lastIndex, 23);
    expect(plan.coveredAll, isFalse);
  });

  test('plugin list plan clamps the tail and validates inputs', () {
    final plan = MobilePluginListBudget.plan(total: 1000, firstIndex: 990);
    expect(plan.materialized, 10);
    expect(plan.lastIndex, 999);
    expect(() => MobilePluginListBudget.plan(total: -1), throwsA(isA<ArgumentError>()));
    expect(() => MobilePluginListBudget.plan(total: 10, window: 0), throwsA(isA<ArgumentError>()));
    expect(() => MobilePluginListBudget.plan(total: 10, overscan: -1), throwsA(isA<ArgumentError>()));
    expect(() => MobilePluginListBudget.plan(total: 10, firstIndex: -2), throwsA(isA<ArgumentError>()));
  });

  test('thousand plugin measurement stays under a generous ceiling', () {
    final plan = MobilePluginListBudget.measure(total: 1000, rounds: 200);
    expect(plan.total, 1000);
    expect(plan.materialized, 24);
    expect(plan.elapsedMicros, greaterThanOrEqualTo(0));
    expect(plan.elapsedMicros, lessThan(50000));
  });

  test('summary serializes the measured budget fields', () {
    final recorder = FrameBudgetRecorder(refreshHz: 120)..add(_sample(4));
    final json = recorder.summarize().toJson();
    expect(json['refreshHz'], 120);
    expect(json['withinBudget'], isTrue);
    expect(json['count'], 1);
  });

  test('zero and extreme percentiles are clamped', () {
    final recorder = FrameBudgetRecorder()..addAll([_sample(5), _sample(9)]);
    expect(recorder.percentileMs(0), 5);
    expect(recorder.percentileMs(1), 9);
    expect(recorder.percentileMs(-1), 5);
    expect(recorder.percentileMs(2), 9);
  });
}
