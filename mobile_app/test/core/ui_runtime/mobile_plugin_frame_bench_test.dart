import 'package:amitia_app/core/ui_runtime/mobile_plugin_frame_bench.dart';
import 'package:flutter_test/flutter_test.dart';

PluginFrameCost _plugin(int index, {int build = 1500, int raster = 500, String prefix = 'com.real', bool measured = false}) =>
    PluginFrameCost(pluginId: '$prefix.$index', buildMicros: build, rasterMicros: raster, measured: measured);

void main() {
  test('1/3/5/10 rows are always produced', () {
    final result = MobilePluginFrameBench.run(plugins: List.generate(10, _plugin));
    expect(result.rows.map((row) => row.pluginCount), <int>[1, 3, 5, 10]);
  });

  test('60hz budget is 16666 micros', () {
    expect(MobilePluginFrameBench.budgetMicrosFor(60), 16666);
    expect(MobilePluginFrameBench.budgetMicrosFor(90), 11111);
    expect(MobilePluginFrameBench.budgetMicrosFor(120), 8333);
  });

  test('unsupported refresh rates are rejected', () {
    expect(() => MobilePluginFrameBench.budgetMicrosFor(75), throwsA(isA<ArgumentError>()));
  });

  test('cheap plugins stay within budget at ten plugins', () {
    final result = MobilePluginFrameBench.run(plugins: List.generate(10, (index) => _plugin(index, build: 500, raster: 200)));
    expect(result.rows.every((row) => !row.dropped), isTrue);
    expect(result.firstDropAt, 0);
  });

  test('expensive plugins drop frames and report the first count', () {
    final result = MobilePluginFrameBench.run(plugins: List.generate(10, (index) => _plugin(index, build: 8000, raster: 4000)));
    expect(result.rows.first.dropped, isFalse);
    expect(result.firstDropAt, 3);
  });

  test('base frame cost participates in the total', () {
    final result = MobilePluginFrameBench.run(
      plugins: List.generate(10, (index) => _plugin(index, build: 100, raster: 0)),
      baseMicros: 16600,
    );
    expect(result.rows.first.frameMicros, 16700);
    expect(result.rows.first.dropped, isTrue);
  });

  test('measured plugins clear the blocked flag but id prefix alone does not', () {
    final measured = MobilePluginFrameBench.run(plugins: List.generate(10, (index) => _plugin(index, measured: true)));
    expect(measured.realPluginsAvailable, isTrue);
    expect(measured.blocked, isFalse);

    final prefixOnly = MobilePluginFrameBench.run(plugins: List.generate(10, (index) => _plugin(index)));
    expect(prefixOnly.realPluginsAvailable, isFalse);
    expect(prefixOnly.blocked, isTrue);
  });

  test('synthetic ids keep the benchmark blocked', () {
    final result = MobilePluginFrameBench.syntheticBench();
    expect(result.blocked, isTrue);
    expect(result.realPluginsAvailable, isFalse);
    expect(result.rows.length, 4);
    expect(result.rows.every((row) => row.realPlugins == 0), isTrue);
  });

  test('empty plugin list and negative base are rejected', () {
    expect(() => MobilePluginFrameBench.run(plugins: const <PluginFrameCost>[]), throwsA(isA<ArgumentError>()));
    expect(
      () => MobilePluginFrameBench.run(plugins: List.generate(10, _plugin), baseMicros: -1),
      throwsA(isA<ArgumentError>()),
    );
  });

  test('synthetic generator validates counts', () {
    expect(() => MobilePluginFrameBench.synthetic(count: 0), throwsA(isA<ArgumentError>()));
    expect(MobilePluginFrameBench.synthetic(count: 3).length, 3);
  });

  test('rows keep frame milliseconds and measured plugin count', () {
    final result = MobilePluginFrameBench.run(plugins: List.generate(10, (index) => _plugin(index, measured: true)));
    final row = result.rows.last;
    expect(row.frameMs, row.frameMicros / 1000.0);
    expect(row.realPlugins, 10);
    expect(row.withinBudget, !row.dropped);
  });

  test('fewer than ten plugins still runs the four rows with measured availability', () {
    final result = MobilePluginFrameBench.run(plugins: List.generate(3, (index) => _plugin(index, measured: true)));
    expect(result.rows.length, 4);
    expect(result.realPluginsAvailable, isTrue);
  });
}
