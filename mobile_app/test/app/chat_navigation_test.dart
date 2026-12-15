import 'package:amitia_app/app/app_routes.dart';
import 'package:amitia_app/app/theme/app_colors.dart';
import 'package:amitia_app/core/models/character.dart';
import 'package:amitia_app/core/models/conversation.dart';
import 'package:amitia_app/core/models/memory.dart';
import 'package:amitia_app/core/models/project.dart';
import 'package:amitia_app/core/models/reminder.dart';
import 'package:amitia_app/core/services/chat_service.dart';
import 'package:amitia_app/core/services/device_owned_chat_service.dart';
import 'package:amitia_app/core/services/extension_service.dart';
import 'package:amitia_app/core/services/providers.dart';
import 'package:amitia_app/core/ui_runtime/routing/builtin_route_catalog.dart';
import 'package:amitia_app/core/ui_runtime/ui_provider.dart';
import 'package:amitia_app/core/ui_runtime/ui_runtime_controller.dart';
import 'package:amitia_app/core/widgets/amitia_scaffold.dart';
import 'package:amitia_app/core/widgets/amitia_icons.dart';
import 'package:amitia_app/core/widgets/amitia_popup_menu.dart';
import 'package:amitia_app/core/widgets/main_tab_scaffold.dart';
import 'package:amitia_app/features/conversations/presentation/pages/conversation_list_page.dart';
import 'package:amitia_app/features/conversations/presentation/pages/conversation_search_page.dart';
import 'package:amitia_app/features/extensions/presentation/pages/extension_center_page.dart';
import 'package:amitia_app/features/memory/presentation/pages/memory_hub_page.dart';
import 'package:amitia_app/features/profile/presentation/pages/character_world_book_hub_page.dart';
import 'package:amitia_app/features/profile/presentation/pages/profile_hub_page.dart';
import 'package:amitia_app/features/tasks/presentation/pages/task_hub_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_svg/flutter_svg.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';

List<CharacterDto> _characters() => [
  CharacterDto(
    id: 'c1',
    name: '小夏',
    avatar: '',
    identity: '',
    personality: '',
    speakingStyle: '',
    description: '',
    status: '',
    isActive: 1,
    createdAt: '',
  ),
  CharacterDto(
    id: 'c2',
    name: '小林',
    avatar: '',
    identity: '',
    personality: '',
    speakingStyle: '',
    description: '',
    status: '',
    isActive: 1,
    createdAt: '',
  ),
];

UIProviderDefinition _snapshotProvider({
  required String id,
  String extensionId = 'test/navigation',
  required String capability,
  int priority = 100,
  Map<String, dynamic> metadata = const <String, dynamic>{},
}) {
  return UIProviderDefinition(
    providerId: id,
    extensionId: extensionId,
    capability: capability,
    mode: UIProviderMode.replace,
    priority: priority,
    platforms: const <String>[],
    entries: const <String, UIProviderEntry>{
      '*': UIProviderEntry(type: UIProviderEntryType.declarative),
    },
    permissions: const <String>[],
    placement: UIProviderPlacement.any,
    generation: 1,
    enabled: true,
    builtin: false,
    metadata: metadata,
  );
}

UIProviderSnapshot _navigationSnapshot({Set<String> omittedTabs = const {}}) {
  const extensionId = 'test/navigation';
  const routes = <String>[
    AppRoutes.tasks,
    AppRoutes.memoryHub,
    AppRoutes.extensions,
    AppRoutes.extensionsPackages,
    AppRoutes.me,
    AppRoutes.characters,
    AppRoutes.channelMessages,
    AppRoutes.settings,
  ];
  final pageProviders = <UIProviderDefinition>[
    for (final route in routes)
      _snapshotProvider(
        id: 'page:$route',
        capability: UICapability.pageProvider,
        metadata: {
          'routes': [route],
        },
      ),
  ];
  final routeRows = <Map<String, Object>>[
    for (final route in routes)
      {
        'id': route,
        'path': route,
        'providerId': 'page:$route',
        'capability': UICapability.pageProvider,
      },
  ];
  return UIProviderSnapshot(
    providers: [
      _snapshotProvider(
        id: 'routes',
        capability: UICapability.routeRegistry,
        metadata: {
          'routes': routeRows,
          'navigationItems': [
            if (!omittedTabs.contains('tasks'))
              {
                'id': 'tasks',
                'label': '任务',
                'tabLabel': '任务',
                'route': AppRoutes.tasks,
                'icon': 'calendar',
              },
            if (!omittedTabs.contains('memory'))
              {
                'id': 'memory',
                'label': '记忆',
                'tabLabel': '记忆',
                'route': AppRoutes.memoryHub,
                'icon': 'memory',
              },
            if (!omittedTabs.contains('extensions'))
              {
                'id': 'extensions',
                'label': '扩展中心',
                'tabLabel': '扩展',
                'route': AppRoutes.extensions,
                'icon': 'extension',
              },
            if (!omittedTabs.contains('me'))
              {
                'id': 'settings',
                'label': '设置',
                'tabLabel': '我的',
                'route': AppRoutes.settings,
                'icon': 'setting',
                'match': [AppRoutes.me],
              },
            {
              'id': 'characters',
              'label': '角色',
              'route': AppRoutes.characters,
              'icon': 'character',
              'profile': true,
            },
            {
              'id': 'settings-profile',
              'label': '设置',
              'route': AppRoutes.settings,
              'icon': 'setting',
              'profile': true,
            },
          ],
        },
      ),
      ...pageProviders,
    ],
    slots: const <UISlotSnapshotEntry>[],
    profile: const UIProfile(
      profileId: 'default',
      name: 'Default',
      selections: <String, String>{},
    ),
    profileLayers: const <UIProfile>[],
    context: const UIProviderResolveContext(localRuntime: true),
    resolved: const <String, UIProviderDefinition>{},
    version: 1,
  );
}

UIProviderSnapshot _emptyNavigationSnapshot() {
  return const UIProviderSnapshot(
    providers: <UIProviderDefinition>[],
    slots: <UISlotSnapshotEntry>[],
    profile: UIProfile(
      profileId: 'default',
      name: 'Default',
      selections: <String, String>{},
    ),
    profileLayers: <UIProfile>[],
    context: UIProviderResolveContext(localRuntime: true),
    resolved: <String, UIProviderDefinition>{},
    version: 1,
  );
}

GoRouter _router() {
  return GoRouter(
    initialLocation: AppRoutes.conversations,
    routes: [
      ...buildBuiltinBusinessRoutes(),
      GoRoute(
        path: '/test-detail',
        builder: (context, state) =>
            const Scaffold(body: Center(child: Text('详情页'))),
      ),
    ],
  );
}

class _ConversationSearchService extends Fake implements ChatService {
  _ConversationSearchService(this.conversations);

  final List<ConversationDto> conversations;

  @override
  Future<ConversationPage> conversationPage({
    Map<String, ConversationListCursor>? cursors,
    String keyword = '',
    bool selectedRoleOnly = false,
    ConversationListFilter filter = const ConversationListFilter(),
  }) async => (
    rows: conversations.where((row) => row.title.contains(keyword)).toList(),
    cursors: <String, ConversationListCursor>{},
  );
}

Widget _app(
  GoRouter router, {
  List<ConversationDto> conversations = const <ConversationDto>[],
  List<ReminderDto> tasks = const <ReminderDto>[],
  List<MemoryDto> memories = const <MemoryDto>[],
  UIProviderSnapshot? snapshot,
}) {
  return ProviderScope(
    overrides: [
      chatServiceProvider.overrideWithValue(
        _ConversationSearchService(conversations),
      ),
      conversationListProvider.overrideWith((ref) async => conversations),
      conversationSidebarProvider.overrideWith(
        (ref) async => const ConversationSidebarDto(),
      ),
      characterListProvider.overrideWith((ref) async => _characters()),
      currentSpaceProfileProvider.overrideWith((ref) async => null),
      reminderListProvider.overrideWith((ref) async => tasks),
      recentMemoryPageProvider.overrideWith((ref, cursor) async {
        final start = int.tryParse(cursor) ?? 0;
        final page = memories.skip(start).take(10).toList(growable: false);
        final next = start + page.length;
        return MemoryPage(
          items: page,
          nextCursor: next < memories.length ? '$next' : '',
        );
      }),
      installedExtensionViewProvider.overrideWith(
        (ref) async => ExtensionCenterView(
          installed: const [],
          discover: const [],
          localImports: const [],
          dev: const [],
          updates: const [],
          needsAction: const [],
          partial: false,
          errors: const [],
        ),
      ),
      uiRuntimeSnapshotOverrideProvider.overrideWithValue(
        snapshot ?? _navigationSnapshot(),
      ),
    ],
    child: MaterialApp.router(routerConfig: router),
  );
}

void _expectRootHeaderSurface(WidgetTester tester) {
  final context = tester.element(find.byType(MainTabScaffold));
  final appBar = tester.widget<AppBar>(find.byType(AppBar));
  final expectedIconBrightness =
      ThemeData.estimateBrightnessForColor(context.surfacePrimary) ==
          Brightness.dark
      ? Brightness.light
      : Brightness.dark;
  expect(appBar.backgroundColor, context.surfacePrimary);
  expect(appBar.backgroundColor, isNot(context.backgroundPrimary));
  expect(appBar.toolbarHeight, 50);
  expect(
    appBar.systemOverlayStyle?.statusBarIconBrightness,
    expectedIconBrightness,
  );
}

void _expectRootContentTop(WidgetTester tester, Finder page) {
  final listView = tester.widget<ListView>(
    find.descendant(of: page, matching: find.byType(ListView)).first,
  );
  expect(listView.padding, const EdgeInsets.fromLTRB(16, 12, 16, 20));
}

void main() {
  testWidgets('Provider 任务导航缺失时核心任务 Tab 仍保留', (tester) async {
    await tester.pumpWidget(
      _app(
        _router(),
        snapshot: _navigationSnapshot(omittedTabs: const {'tasks'}),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('main-tab-任务')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-记忆')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-扩展')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-我的')), findsOneWidget);
  });

  testWidgets('插件导航与页面 Provider 全部缺失时五个核心入口仍可进入', (tester) async {
    await tester.pumpWidget(
      _app(_router(), snapshot: _emptyNavigationSnapshot()),
    );
    await tester.pumpAndSettle();

    for (final label in ['消息', '任务', '记忆', '扩展', '我的']) {
      expect(find.byKey(ValueKey('main-tab-$label')), findsOneWidget);
    }

    await tester.tap(find.byKey(const ValueKey('main-tab-任务')));
    await tester.pumpAndSettle();
    expect(find.byType(TaskHubPage), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('main-tab-记忆')));
    await tester.pumpAndSettle();
    expect(find.byType(MemoryHubPage), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('main-tab-扩展')));
    await tester.pumpAndSettle();
    expect(find.byType(ExtensionCenterPage), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('main-tab-我的')));
    await tester.pumpAndSettle();
    expect(find.byType(ProfileHubPage), findsOneWidget);
    for (final label in ['角色', '设置']) {
      expect(find.text(label), findsOneWidget);
    }
    expect(find.text('创意工坊'), findsNothing);
  });

  testWidgets('五个底部入口可以切换', (tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(500, 1200);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    await tester.pumpWidget(_app(_router()));
    await tester.pumpAndSettle();

    expect(find.byType(ConversationListPage), findsOneWidget);
    expect(find.byType(MainTabScaffold), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-消息')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-任务')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-记忆')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-扩展')), findsOneWidget);
    expect(find.byKey(const ValueKey('main-tab-我的')), findsOneWidget);
    expect(find.byKey(const ValueKey('message-search-field')), findsOneWidget);
    _expectRootHeaderSurface(tester);
    expect(
      tester
          .widget<Padding>(find.byKey(const ValueKey('message-search-region')))
          .padding,
      const EdgeInsets.fromLTRB(16, 12, 16, 4),
    );

    final taskIcon = find.byKey(const ValueKey('main-tab-icon-任务'));
    final taskCalendar = tester.widget<SvgPicture>(taskIcon);
    expect(
      (taskCalendar.bytesLoader as SvgAssetLoader).assetName,
      'assets/icons/calendar.svg',
    );
    expect(tester.getSize(taskIcon), const Size.square(18));
    await tester.tap(find.byKey(const ValueKey('main-tab-任务')));
    await tester.pumpAndSettle();
    expect(find.byType(TaskHubPage), findsOneWidget);
    _expectRootHeaderSurface(tester);
    _expectRootContentTop(tester, find.byType(TaskHubPage));
    expect(find.text('主动任务'), findsOneWidget);
    expect(find.text('持续事项'), findsOneWidget);
    expect(find.text('提醒、计划与定时任务'), findsNothing);
    expect(find.text('长期跟踪和跨对话进展'), findsNothing);
    expect(find.text('暂无任务'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('main-tab-记忆')));
    await tester.pumpAndSettle();
    expect(find.byType(MemoryHubPage), findsOneWidget);
    _expectRootHeaderSurface(tester);
    _expectRootContentTop(tester, find.byType(MemoryHubPage));
    for (final label in ['知识库', '记忆总览', '情景记忆', '记忆图谱', '时间线']) {
      expect(find.text(label), findsOneWidget);
    }
    expect(find.text('用户画像'), findsOneWidget);
    expect(find.text('世界书'), findsNothing);
    expect(find.text('全部长期记忆'), findsNothing);
    expect(find.text('关系与概念连接'), findsNothing);
    expect(find.text('暂无最近记忆'), findsOneWidget);

    expect(
      tester
          .widget<AmitiaIcon>(find.byKey(const ValueKey('main-tab-icon-扩展')))
          .glyph,
      AmitiaIconGlyph.extensions,
    );
    await tester.tap(find.byKey(const ValueKey('main-tab-扩展')));
    await tester.pumpAndSettle();
    expect(find.text('扩展'), findsWidgets);
    expect(find.text('扩展包'), findsOneWidget);
    _expectRootHeaderSurface(tester);
    _expectRootContentTop(tester, find.byType(ExtensionCenterPage));

    await tester.tap(find.byKey(const ValueKey('main-tab-我的')));
    await tester.pumpAndSettle();
    expect(find.byType(ProfileHubPage), findsOneWidget);
    _expectRootHeaderSurface(tester);
    _expectRootContentTop(tester, find.byType(ProfileHubPage));
    expect(find.text('我的空间'), findsOneWidget);
    for (final label in ['角色', '设置']) {
      expect(find.text(label), findsOneWidget);
    }
    expect(find.text('创意工坊'), findsNothing);
    expect(find.text('渠道消息'), findsNothing);
    expect(find.text('管理和切换对话角色'), findsNothing);
    expect(find.text('角色卡、工作流与桌宠'), findsNothing);

    await tester.tap(find.byKey(const ValueKey('main-tab-消息')));
    await tester.pumpAndSettle();
    expect(find.byType(ConversationListPage), findsOneWidget);
    _expectRootHeaderSurface(tester);
  });

  testWidgets('任务和记忆预览支持向下滚动加载更多', (tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(500, 800);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    final tasks = <ReminderDto>[
      for (var index = 1; index <= 12; index++)
        ReminderDto(
          id: 'task-$index',
          title: '计划任务 $index',
          enabled: 1,
          localRemindAt: DateTime.now()
              .add(Duration(hours: index))
              .toIso8601String(),
        ),
    ];
    final memories = <MemoryDto>[
      for (var index = 1; index <= 12; index++)
        MemoryDto(
          id: 'memory-$index',
          key: '最近记忆 $index',
          value: '记忆内容 $index',
          updatedAt: DateTime.now()
              .subtract(Duration(minutes: index))
              .toIso8601String(),
        ),
    ];

    await tester.pumpWidget(_app(_router(), tasks: tasks, memories: memories));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('main-tab-任务')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('planned-task-task-10')), findsOneWidget);
    expect(find.byKey(const ValueKey('planned-task-task-11')), findsNothing);

    final taskList = find.descendant(
      of: find.byType(TaskHubPage),
      matching: find.byType(ListView),
    );
    await tester.drag(taskList, const Offset(0, -900));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('planned-task-task-11')), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('main-tab-记忆')));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('recent-memory-memory-10')),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('recent-memory-memory-11')), findsNothing);

    final memoryList = find.descendant(
      of: find.byType(MemoryHubPage),
      matching: find.byType(ListView),
    );
    await tester.drag(memoryList, const Offset(0, -1200));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('recent-memory-memory-11')),
      findsOneWidget,
    );
  });

  testWidgets('我的角色入口恢复内置角色与世界书页面', (tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(500, 1200);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    final router = _router();
    await tester.pumpWidget(_app(router));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('main-tab-我的')));
    await tester.pumpAndSettle();

    await tester.tap(find.text('角色'));
    await tester.pumpAndSettle();
    expect(find.byType(CharacterWorldBookHubPage), findsOneWidget);
  });

  testWidgets('角色二级页默认提供角色管理，且扩展注册世界书路由后动态展示入口', (tester) async {
    final router = GoRouter(
      initialLocation: AppRoutes.meCharacters,
      routes: [
        GoRoute(
          path: AppRoutes.meCharacters,
          builder: (context, state) => const CharacterWorldBookHubPage(),
        ),
        GoRoute(
          path: AppRoutes.characters,
          builder: (context, state) => const Scaffold(body: Text('角色管理目标页')),
        ),
        GoRoute(
          path: '/world-book',
          builder: (context, state) => const Scaffold(body: Text('世界书目标页')),
        ),
      ],
    );
    addTearDown(router.dispose);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(
            _emptyNavigationSnapshot(),
          ),
        ],
        child: MaterialApp.router(routerConfig: router),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('角色管理'), findsOneWidget);
    expect(find.text('世界书'), findsNothing);

    final snapshot = UIProviderSnapshot(
      providers: <UIProviderDefinition>[
        _snapshotProvider(
          id: 'world-book-routes',
          extensionId: 'com.amitia/world-book',
          capability: UICapability.routeRegistry,
          metadata: const <String, dynamic>{
            'routes': <Map<String, dynamic>>[
              <String, dynamic>{
                'id': 'world-book',
                'path': '/world-book',
                'providerId': 'world-book-page-provider',
                'capability': 'page.provider',
                'title': '世界书',
              },
            ],
          },
        ),
        _snapshotProvider(
          id: 'world-book-page-provider',
          extensionId: 'com.amitia/world-book',
          capability: UICapability.pageProvider,
          metadata: const <String, dynamic>{
            'routes': <String>['/world-book'],
          },
        ),
      ],
      slots: const <UISlotSnapshotEntry>[],
      profile: const UIProfile(
        profileId: 'default',
        name: 'Default',
        selections: <String, String>{},
      ),
      profileLayers: const <UIProfile>[],
      context: const UIProviderResolveContext(localRuntime: true),
      resolved: const <String, UIProviderDefinition>{},
      version: 1,
    );

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          uiRuntimeSnapshotOverrideProvider.overrideWithValue(snapshot),
        ],
        child: MaterialApp.router(routerConfig: router),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('角色管理'));
    await tester.pumpAndSettle();
    expect(find.text('角色管理目标页'), findsOneWidget);

    router.pop();
    await tester.pumpAndSettle();
    await tester.tap(find.text('世界书'));
    await tester.pumpAndSettle();
    expect(find.text('世界书目标页'), findsOneWidget);
  });

  testWidgets('新对话在会话创建前显示默认标题', (tester) async {
    final router = _router();
    addTearDown(router.dispose);
    await tester.pumpWidget(_app(router));
    await tester.pumpAndSettle();

    router.push(AppRoutes.chat);
    await tester.pumpAndSettle();

    expect(find.text('新对话'), findsOneWidget);
  });

  testWidgets('消息页加号提供新对话、新群聊、新团队和新项目', (tester) async {
    await tester.pumpWidget(_app(_router()));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('message-create-button')));
    await tester.pumpAndSettle();
    expect(find.byType(AmitiaPopupSurface), findsOneWidget);
    expect(find.text('新对话'), findsOneWidget);
    expect(find.text('新群聊'), findsOneWidget);
    expect(find.text('新团队'), findsOneWidget);
    expect(find.text('新项目'), findsOneWidget);

    await tester.tap(find.text('新群聊'));
    await tester.pumpAndSettle();
    expect(find.text('新建群聊'), findsOneWidget);
    expect(find.text('默认发言角色'), findsOneWidget);
    expect(find.text('邀请角色 (0)'), findsOneWidget);
    expect(find.text('小夏'), findsWidgets);
    expect(find.text('小林'), findsWidgets);
  });

  testWidgets('消息列表采用无日期分组的 QQ 式行布局', (tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(500, 1200);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    final conversation = ConversationDto(
      id: 'c1',
      characterId: 'c1',
      title: '小夏',
      messageCount: 1,
      lastMessage: '最近一条消息内容',
      updatedAt: DateTime.now().toIso8601String(),
    );

    await tester.pumpWidget(
      _app(_router(), conversations: <ConversationDto>[conversation]),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('conversation-c1')), findsOneWidget);
    expect(find.text('今天'), findsNothing);
    expect(find.text('昨天'), findsNothing);
    expect(find.text('更早'), findsNothing);
    expect(find.text('最近一条消息内容'), findsOneWidget);
    expect(find.text('1 条消息'), findsNothing);
    expect(
      tester.getSize(
        find.byWidgetPredicate(
          (widget) =>
              widget is AmitiaIcon && widget.glyph == AmitiaIconGlyph.search,
        ),
      ),
      const Size.square(17),
    );

    await tester.tap(find.byKey(const ValueKey('message-search-field')));
    await tester.pumpAndSettle();
    expect(find.byType(ConversationSearchPage), findsOneWidget);
    expect(find.byType(MainTabScaffold), findsNothing);

    await tester.enterText(find.byType(TextField), '小夏');
    await tester.pumpAndSettle(const Duration(milliseconds: 250));
    expect(find.byKey(const ValueKey('search-result-c1')), findsOneWidget);
  });

  testWidgets('二级页面隐藏底栏，返回后恢复根页面', (tester) async {
    final router = _router();
    await tester.pumpWidget(_app(router));
    await tester.pumpAndSettle();

    router.push('/test-detail');
    await tester.pumpAndSettle();
    expect(find.text('详情页'), findsOneWidget);
    expect(find.byType(MainTabScaffold), findsNothing);

    router.pop();
    await tester.pumpAndSettle();
    expect(find.byType(ConversationListPage), findsOneWidget);
    expect(find.byType(MainTabScaffold), findsOneWidget);
  });

  testWidgets('非消息根页面按系统返回键回到消息', (tester) async {
    await tester.pumpWidget(_app(_router()));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('main-tab-任务')));
    await tester.pumpAndSettle();
    expect(find.byType(TaskHubPage), findsOneWidget);

    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();

    expect(find.byType(ConversationListPage), findsOneWidget);
    expect(find.byType(TaskHubPage), findsNothing);
  });

  testWidgets('消息根页面连续两次返回才退出应用', (tester) async {
    var exitCalls = 0;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async {
        if (call.method == 'SystemNavigator.pop') {
          exitCalls++;
        }
        return null;
      },
    );
    addTearDown(() {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      );
    });

    await tester.pumpWidget(_app(_router()));
    await tester.pumpAndSettle();

    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(exitCalls, 0);
    expect(find.text('再按一次退出应用'), findsOneWidget);

    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(exitCalls, 1);
  });

  testWidgets('聊天页带查询参数时第一次系统返回不退出应用', (tester) async {
    var exitCalls = 0;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async {
        if (call.method == 'SystemNavigator.pop') {
          exitCalls++;
        }
        return null;
      },
    );
    addTearDown(() {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      );
    });
    final router = GoRouter(
      initialLocation: '/chat?conversationId=conversation-1',
      routes: [
        GoRoute(
          path: '/chat',
          builder: (context, state) =>
              const AmitiaScaffold(body: Center(child: Text('聊天页'))),
        ),
      ],
    );
    addTearDown(router.dispose);
    await tester.pumpWidget(MaterialApp.router(routerConfig: router));
    await tester.pumpAndSettle();

    await tester.binding.handlePopRoute();
    await tester.pump();

    expect(exitCalls, 0);
    expect(find.text('再按一次退出应用'), findsOneWidget);
  });
}
