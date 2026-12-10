import 'dart:async';

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../../app/app_routes.dart';
import '../../app/theme/app_typography.dart';
import '../services/extension_service.dart';
import '../widgets/amitia_button.dart';
import 'mobile_navigation_target.dart';
import 'mobile_ui_host_event_client.dart';
import 'ui_navigation_registry.dart';

/// 未被手机端识别的 Host 事件记录。
///
/// 后端目前没有「未知 ui 事件」专用回执端点，因此这里只做本地留痕：保留事件类型、
/// 原始错误文本与堆栈，UI 侧不伪造成功。
class MobileUIUnhandledEventRecord {
  const MobileUIUnhandledEventRecord({
    required this.eventType,
    required this.requestId,
    required this.error,
    required this.stackTrace,
    required this.at,
  });

  final String eventType;
  final String requestId;
  final String error;
  final String stackTrace;
  final DateTime at;

  Map<String, dynamic> toJson() => <String, dynamic>{
        'eventType': eventType,
        'requestId': requestId,
        'error': error,
        'stackTrace': stackTrace,
        'at': at.toIso8601String(),
      };
}

class MobileUIUnhandledEventJournal {
  MobileUIUnhandledEventJournal._();

  static const int maxRecords = 100;
  static final List<MobileUIUnhandledEventRecord> _records =
      <MobileUIUnhandledEventRecord>[];

  static List<MobileUIUnhandledEventRecord> records() =>
      List<MobileUIUnhandledEventRecord>.unmodifiable(_records);

  static void clear() => _records.clear();

  static void record({
    required String eventType,
    required String requestId,
    required String error,
    required StackTrace stackTrace,
    DateTime? at,
  }) {
    _records.add(
      MobileUIUnhandledEventRecord(
        eventType: eventType,
        requestId: requestId,
        error: error,
        stackTrace: stackTrace.toString(),
        at: at ?? DateTime.now(),
      ),
    );
    if (_records.length > maxRecords) {
      _records.removeRange(0, _records.length - maxRecords);
    }
  }
}

/// Applies server-authoritative UI Host commands at the application shell.
///
/// Keeping this host above individual routes makes AI/extension navigation,
/// dialogs and notifications available even when no feature page is mounted.
class MobileUIHostCommandHost extends StatefulWidget {
  const MobileUIHostCommandHost({
    super.key,
    required this.router,
    required this.navigatorKey,
    required this.extensionService,
    required this.child,
    this.deviceIdResolver,
    this.navigationItemsResolver,
    this.hostAddressResolver,
    this.styleRevisionResolver,
  });

  final GoRouter router;
  final GlobalKey<NavigatorState> navigatorKey;
  final ExtensionService extensionService;
  final Widget child;

  /// 设备标识解析器；为空时不回传 deviceId（测试可注入确定值）。
  final Future<String> Function()? deviceIdResolver;

  /// 导航注册表来源；为空时退化为内置项（UINavigationRegistry.resolve(null)）。
  final Future<List<UINavigationItem>> Function()? navigationItemsResolver;

  /// 本机宿主会话地址来源；为空时不做目标端校验（仅测试用）。
  ///
  /// 非空时，envelope 中携带的 hostClientId/hostSessionId 必须与本机一致，否则命令
  /// 被视为发给其他设备：不执行、不回执成功。
  final Future<UIHostAddress> Function()? hostAddressResolver;

  /// 当前样式文档 revision 来源；为空时回执 revision 记为 0。
  final Future<int> Function()? styleRevisionResolver;

  @override
  State<MobileUIHostCommandHost> createState() => _MobileUIHostCommandHostState();
}

class _MobileUIHostCommandHostState extends State<MobileUIHostCommandHost> {
  StreamSubscription<MobileUIHostCommand>? _subscription;
  Future<void> _dialogQueue = Future<void>.value();

  @override
  void initState() {
    super.initState();
    _subscription = MobileUIHostCommandBus.commands.listen(_handleCommand);
  }

  @override
  void dispose() {
    final subscription = _subscription;
    if (subscription != null) unawaited(subscription.cancel());
    super.dispose();
  }

  void _handleCommand(MobileUIHostCommand command) {
    if (!mounted) return;
    switch (command.eventType) {
      case 'ui_notify':
        _showNotification(command.payload);
        return;
      case 'ui_navigate':
        unawaited(_navigate(command));
        return;
      case 'ui_dialog':
        _dialogQueue = _dialogQueue.then((_) => _showDialog(command));
        return;
      default:
        MobileUIUnhandledEventJournal.record(
          eventType: command.eventType,
          requestId: (command.envelope['requestId'] ?? '').toString(),
          error: 'mobile ui event is unsupported: ${command.eventType}',
          stackTrace: StackTrace.current,
        );
        return;
    }
  }

  void _showNotification(Map<String, dynamic> payload) {
    final title = (payload['title'] ?? '').toString().trim();
    final body = (payload['body'] ?? payload['message'] ?? '').toString().trim();
    if (title.isEmpty && body.isEmpty) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final hostContext = widget.navigatorKey.currentState?.overlay?.context ?? context;
      final messenger = ScaffoldMessenger.maybeOf(hostContext);
      if (messenger == null) return;
      final message = title.isEmpty
          ? body
          : body.isEmpty
              ? title
              : '$title\n$body';
      messenger
        ..clearSnackBars()
        ..showSnackBar(
          SnackBar(
            content: Text(message),
            behavior: SnackBarBehavior.floating,
            duration: const Duration(seconds: 5),
          ),
        );
    });
  }

  Future<void> _navigate(MobileUIHostCommand command) async {
    final rawTarget = (command.payload['target'] ??
            command.payload['route'] ??
            command.payload['address'] ??
            '')
        .toString()
        .trim();
    final requestId = (command.envelope['requestId'] ?? '').toString();
    final attemptedAt = DateTime.now();
    final fromRoute = _currentRoute();
    var route = '';
    var restoredRoute = '';
    var failure = '';
    var revision = 0;
    var outcome = MobileNavigationOutcome.failed;
    var deviceId = '';

    try {
      if (!await _targetsLocalHost(command)) {
        outcome = MobileNavigationOutcome.ignored;
        MobileNavigationJournal.record(
          MobileNavigationJournalEntry(
            requestId: requestId,
            target: rawTarget,
            fromRoute: fromRoute,
            outcome: outcome,
            attemptedAt: attemptedAt,
            reason: 'other_host',
          ),
        );
        return;
      }
      final target = await _resolveNavigationTarget(rawTarget);
      if (target == null) {
        throw StateError('mobile navigation target is invalid: $rawTarget');
      }
      if (!mounted) throw StateError('mobile navigation host is unavailable');

      revision = await _resolveStyleRevision();

      widget.router.go(target);
      await WidgetsBinding.instance.endOfFrame;
      final current = widget.router.routerDelegate.currentConfiguration;
      if (current.isError) {
        Error.throwWithStackTrace(current.error!, StackTrace.current);
      }
      route = current.uri.toString();
      if (route != target) {
        throw StateError('mobile navigation target $target resolved to $route');
      }
      outcome = MobileNavigationOutcome.navigated;
    } catch (error, stackTrace) {
      failure = '$error\n$stackTrace';
      outcome = MobileNavigationOutcome.failed;
      restoredRoute = await _restoreRoute(fromRoute);
    }

    try {
      final resolver = widget.deviceIdResolver;
      if (resolver != null) deviceId = (await resolver()).trim();
    } catch (error, stackTrace) {
      // 设备标识不可用不应吞掉导航结果；原始错误随回执一并上报。
      failure = '$failure\n$error\n$stackTrace'.trim();
    }

    MobileNavigationJournal.record(
      MobileNavigationJournalEntry(
        requestId: requestId,
        target: rawTarget,
        fromRoute: fromRoute,
        outcome: outcome,
        attemptedAt: attemptedAt,
        route: route,
        revision: revision,
        restoredRoute: restoredRoute,
        error: failure,
      ),
    );

    try {
      await widget.extensionService.sendUINavigationResponse(
        requestId: requestId,
        hostClientId: (command.envelope['hostClientId'] ?? '').toString(),
        hostSessionId: (command.envelope['hostSessionId'] ?? '').toString(),
        route: route,
        error: failure,
        deviceId: deviceId,
        revision: revision,
        restoredRoute: restoredRoute,
      );
    } catch (error, stackTrace) {
      if (mounted) {
        final detail = '$failure\n$error\n$stackTrace';
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          SnackBar(content: SelectableText(detail)),
        );
      }
    }
  }

  String _currentRoute() {
    try {
      return widget.router.routerDelegate.currentConfiguration.uri.toString();
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      return '';
    }
  }

  /// 只有注入 hostAddressResolver 时才强制目标端校验；否则保持历史行为（测试与
  /// 非宿主直连场景）。校验失败表示命令发给其他设备/离线宿主，忽略且不执行。
  Future<bool> _targetsLocalHost(MobileUIHostCommand command) async {
    final resolver = widget.hostAddressResolver;
    if (resolver == null) return true;
    UIHostAddress local;
    try {
      local = await resolver();
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      return false;
    }
    return isUIHostCommandForLocal(
      address: normalizeUIHostAddress(command.envelope),
      local: local,
    );
  }

  Future<int> _resolveStyleRevision() async {
    final resolver = widget.styleRevisionResolver;
    if (resolver == null) return 0;
    final value = await resolver();
    return value.clamp(0, 1 << 31).toInt();
  }

  /// 执行失败后回到命令前的页面；命令前没有可用路由时回到默认聊天页。
  ///
  /// 返回实际恢复后的 route，随回执回传，供服务端核对「失败已恢复默认」。
  Future<String> _restoreRoute(String fallback) async {
    if (!mounted) return fallback;
    var target = fallback.trim();
    if (target.isEmpty || target == 'null') target = AppRoutes.chat;
    try {
      widget.router.go(target);
      await WidgetsBinding.instance.endOfFrame;
      final config = widget.router.routerDelegate.currentConfiguration;
      if (config.isError) {
        target = AppRoutes.chat;
        widget.router.go(target);
        await WidgetsBinding.instance.endOfFrame;
      }
      return widget.router.routerDelegate.currentConfiguration.uri.toString();
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      return target;
    }
  }

  Future<void> _showDialog(MobileUIHostCommand command) async {
    if (!mounted) return;
    final payload = command.payload;
    final dialogId = (payload['dialogId'] ?? '').toString().trim();
    if (dialogId.isEmpty) return;
    final title = (payload['title'] ?? '对话框').toString().trim();
    final message = (payload['message'] ?? payload['body'] ?? '').toString();
    final buttons = _dialogButtons(payload['buttons']);
    final dialogContext = widget.navigatorKey.currentState?.overlay?.context;
    if (dialogContext == null) {
      await _respondDialog(command, dialogId, 'closed');
      return;
    }
    final result = await showDialog<String>(
      context: dialogContext,
      barrierDismissible: true,
      builder: (alertContext) => AlertDialog(
        title: Text(title.isEmpty ? '对话框' : title, style: AppTypography.cardTitle(alertContext)),
        content: Text(message, style: AppTypography.body(alertContext)),
        actions: [
          for (var index = 0; index < buttons.length; index++)
            AmitiaButton(
              label: buttons[index],
              isSecondary: index != 0,
              height: 40,
              onPressed: () => Navigator.of(alertContext).pop(buttons[index]),
            ),
        ],
      ),
    );
    if (!mounted) return;
    await _respondDialog(command, dialogId, result ?? 'closed');
  }

  Future<void> _respondDialog(
    MobileUIHostCommand command,
    String dialogId,
    String result,
  ) async {
    final payload = command.payload;
    final responseHostClientId =
        (command.envelope['hostClientId'] ?? payload['hostClientId'] ?? '').toString().trim();
    final responseHostSessionId =
        (command.envelope['hostSessionId'] ?? payload['hostSessionId'] ?? '').toString().trim();
    try {
      await widget.extensionService.sendUIDialogResponse(
        dialogId: dialogId,
        result: result,
        hostClientId: responseHostClientId,
        hostSessionId: responseHostSessionId,
      );
    } catch (error, stackTrace) {
  print("[original-error] $error\n$stackTrace");
// The server owns timeout/cancellation. A lost response must not crash UI.
    }
  }

  static List<String> _dialogButtons(dynamic raw) {
    final values = raw is List
        ? raw.map((item) => item.toString().trim()).where((item) => item.isNotEmpty).take(4).toList()
        : <String>[];
    return values.isEmpty ? const <String>['确定'] : values;
  }

  /// 把自然语言/地址/id 目标解析成 GoRouter 可用的实际 route。
  ///
  /// 解析顺序：导航注册表地址（id/route/address/tabLabel）→ 注册表 id → 合法字面
  /// route。解析不到时返回 null，由调用方如实回执「不可达」，不伪造成功。
  Future<String?> _resolveNavigationTarget(String target) async {
    final trimmed = target.trim();
    if (trimmed.isEmpty) return null;
    List<UINavigationItem> items;
    try {
      final resolver = widget.navigationItemsResolver;
      items = resolver == null
          ? UINavigationRegistry.resolve(null)
          : await resolver();
    } catch (error, stackTrace) {
      print("[original-error] $error\n$stackTrace");
      return null;
    }
    final byAddress = UINavigationRegistry.resolveByAddress(items, trimmed);
    if (byAddress != null) return byAddress;
    final byId = UINavigationRegistry.resolveById(items, trimmed);
    if (byId != null) return byId;
    if (!_isSafeInternalTarget(trimmed)) return null;
    return trimmed;
  }

  static bool _isSafeInternalTarget(String target) {
    if (target.isEmpty || target.length > 2048) return false;
    if (!target.startsWith('/') || target.startsWith('//') || target.contains('\\')) {
      return false;
    }
    if (target.codeUnits.any((unit) => unit < 0x20 || unit == 0x7f)) return false;
    final uri = Uri.tryParse(target);
    if (uri == null || uri.hasScheme || uri.hasAuthority) return false;
    return uri.path.startsWith('/');
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
