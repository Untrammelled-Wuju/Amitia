import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:amitia_app/core/settings/settings_navigation.dart';
import 'package:amitia_app/app/app_routes.dart';

void main() {
  tearDown(() => debugDefaultTargetPlatformOverride = null);

  test('settings routes remain unique across categories', () {
    final categories = buildSettingsCategories(
      modelSummary: '默认模型',
      appearanceSummary: '自动',
    );
    final routes = categories
        .expand((category) => category.group.items)
        .map((item) => item.route)
        .toList();
    expect(routes.toSet().length, routes.length);
    expect(categories.map((category) => category.id).toSet().length, 6);
    expect(
      categories
          .firstWhere((category) => category.id == 'appearance')
          .group
          .items
          .map((item) => item.title),
      ['通用', '外观设置', '通知', '时间与地区'],
    );
  });

  test('reorganized categories separate my-space and wire all settings pages', () {
    final categories = buildSettingsCategories(
      modelSummary: '',
      appearanceSummary: '',
    );
    final ai = categories.firstWhere((item) => item.id == 'ai');
    final privacy = categories.firstWhere((item) => item.id == 'privacy');
    final devices = categories.firstWhere((item) => item.id == 'devices');
    final advanced = categories.firstWhere((item) => item.id == 'maintenance');
    final about = categories.firstWhere((item) => item.id == 'about');

    expect(ai.group.title, 'AI 与安全');
    expect(
      ai.group.items.map((item) => item.route),
      [
        AppRoutes.settingsModels,
        AppRoutes.settingsSafety,
        AppRoutes.settingsRsiEvolution,
      ],
    );

    expect(privacy.group.title, '数据与隐私');
    expect(
      privacy.group.items.map((item) => item.route),
      [
        AppRoutes.settingsBackup,
        AppRoutes.settingsStorage,
        AppRoutes.chatImport,
        AppRoutes.chatLogs,
        AppRoutes.settingsPrivacyScan,
        AppRoutes.settingsPrivacyPolicy,
        AppRoutes.settingsUserAgreement,
      ],
    );

    expect(devices.group.title, '运行与权限');
    expect(
      devices.group.items.map((item) => item.route),
      contains(AppRoutes.settingsLongRunning),
    );
    expect(
      devices.group.items.map((item) => item.route),
      isNot(contains(AppRoutes.settingsDevices)),
    );
    expect(
      devices.group.items.map((item) => item.route),
      isNot(contains(AppRoutes.settingsDeployment)),
    );

    expect(advanced.group.title, '诊断与高级');
    expect(
      advanced.group.items.map((item) => item.title),
      containsAll(['界面提供者', '开发者模式', 'BDI 决策可视化']),
    );
    expect(
      advanced.group.items.map((item) => item.title),
      isNot(contains('工具箱')),
    );
    expect(
      advanced.group.items.map((item) => item.route),
      containsAll([
        AppRoutes.toolboxFileBrowser,
        AppRoutes.toolboxWorkspace,
        AppRoutes.toolboxTaskLog,
        AppRoutes.toolboxLog,
        AppRoutes.toolboxPromptTrace,
        AppRoutes.toolboxRuntimeStatus,
        AppRoutes.toolboxDatabaseStatus,
        AppRoutes.toolboxDeviceStatus,
        AppRoutes.settingsDecisionViz,
      ]),
    );
    expect(
      advanced.group.items.map((item) => item.route),
      isNot(contains(AppRoutes.settingsToolbox)),
    );
    expect(
      advanced.group.items.map((item) => item.route),
      isNot(contains(AppRoutes.settingsUserFeedback)),
    );

    expect(about.group.title, '支持与关于');
    expect(
      about.group.items.map((item) => item.route),
      [
        AppRoutes.settingsUserFeedback,
        AppRoutes.settingsAppUpdate,
        AppRoutes.settingsAbout,
      ],
    );
  });

  test('Android automation is offered only on Android', () {
    for (final platform in [TargetPlatform.android, TargetPlatform.iOS]) {
      debugDefaultTargetPlatformOverride = platform;
      final items = buildSettingsCategories(
        modelSummary: '',
        appearanceSummary: '',
      ).expand((category) => category.group.items);
      expect(
        items.any((item) => item.title == 'Android 自动化'),
        platform == TargetPlatform.android,
      );
    }
  });

  test('iOS exposes the virtual display capability boundary', () {
    for (final platform in [TargetPlatform.android, TargetPlatform.iOS]) {
      debugDefaultTargetPlatformOverride = platform;
      final items = buildSettingsCategories(
        modelSummary: '',
        appearanceSummary: '',
      ).expand((category) => category.group.items);
      expect(
        items.any((item) => item.route == AppRoutes.settingsVirtualDisplay),
        platform == TargetPlatform.iOS,
      );
    }
  });

  test('developer options retain their visibility switch', () {
    for (final enabled in [false, true]) {
      final items = buildSettingsCategories(
        modelSummary: '',
        appearanceSummary: '',
        isDeveloperMode: enabled,
      ).expand((category) => category.group.items);
      expect(items.any((item) => item.route == AppRoutes.developer), enabled);
    }
  });
}
