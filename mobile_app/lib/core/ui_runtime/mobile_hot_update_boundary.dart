enum FlutterSurfaceOrigin {
  compiledWidget,
  schemaDocument,
  webRuntime,
  declarativeBridge,
}

enum FlutterChangeIntent { layout, style, content }

enum FlutterChangeChannel { compileRequired, hostCommand }

class HotUpdateVerdict {
  const HotUpdateVerdict({
    required this.allowed,
    required this.channel,
    required this.code,
    required this.message,
    required this.alternatives,
    required this.requiresRestart,
  });

  final bool allowed;
  final FlutterChangeChannel channel;
  final String code;
  final String message;
  final List<String> alternatives;
  final bool requiresRestart;

  bool get compileRequired => channel == FlutterChangeChannel.compileRequired;

  Map<String, Object?> toJson() => <String, Object?>{
    'allowed': allowed,
    'channel': channel.name,
    'code': code,
    'message': message,
    'alternatives': alternatives,
    'requiresRestart': requiresRestart,
  };
}

class MobileHotUpdateBoundary {
  const MobileHotUpdateBoundary._();

  static const String compiledCode = 'native_widget_requires_compile';
  static const String schemaCode = 'schema_surface_hot_update';
  static const String webCode = 'web_surface_hot_update';
  static const String bridgeCode = 'declarative_surface_hot_update';
  static const String contentCode = 'content_only_update';

  static HotUpdateVerdict classify({
    required FlutterSurfaceOrigin origin,
    required FlutterChangeIntent intent,
  }) {
    if (origin == FlutterSurfaceOrigin.compiledWidget) {
      if (intent == FlutterChangeIntent.content) {
        return const HotUpdateVerdict(
          allowed: true,
          channel: FlutterChangeChannel.hostCommand,
          code: contentCode,
          message: '文案与数据可以热更新，页面结构与样式不变',
          alternatives: <String>[],
          requiresRestart: false,
        );
      }
      return const HotUpdateVerdict(
        allowed: false,
        channel: FlutterChangeChannel.compileRequired,
        code: compiledCode,
        message: '原生 Widget 的布局与样式只能通过编译新版本改变，不能用 Schema 或热更新替换；'
            '如需不重新发版调整，请改用 Schema 页面、Web 运行时或声明式插槽',
        alternatives: <String>['schemaDocument', 'webRuntime', 'declarativeBridge'],
        requiresRestart: true,
      );
    }
    if (origin == FlutterSurfaceOrigin.schemaDocument) {
      return const HotUpdateVerdict(
        allowed: true,
        channel: FlutterChangeChannel.hostCommand,
        code: schemaCode,
        message: 'Schema 页面可以由 Host 命令热更新，需经过预览与 revision 校验',
        alternatives: <String>[],
        requiresRestart: false,
      );
    }
    if (origin == FlutterSurfaceOrigin.webRuntime) {
      return const HotUpdateVerdict(
        allowed: true,
        channel: FlutterChangeChannel.hostCommand,
        code: webCode,
        message: 'Web 运行时页面可以热更新，受沙箱与来源白名单约束',
        alternatives: <String>[],
        requiresRestart: false,
      );
    }
    return const HotUpdateVerdict(
      allowed: true,
      channel: FlutterChangeChannel.hostCommand,
      code: bridgeCode,
      message: '声明式插槽可以通过 Host 命令热更新，原生宿主组件本身仍需编译',
      alternatives: <String>[],
      requiresRestart: false,
    );
  }

  static HotUpdateVerdict classifyRequest({
    required FlutterSurfaceOrigin origin,
    required String request,
  }) {
    final text = request.trim().toLowerCase();
    if (text.isEmpty) {
      throw ArgumentError.value(request, 'request', 'change request is required');
    }
    const layoutWords = <String>['布局', '结构', '排列', '位置', 'widget', 'layout', 'grid', 'stack', 'column', 'row'];
    const styleWords = <String>['样式', '颜色', '字号', '圆角', '阴影', 'style', 'color', 'font', 'radius', 'shadow'];
    const contentWords = <String>['文案', '文字', '内容', '标题', 'text', 'copy', 'title'];
    if (layoutWords.any(text.contains)) {
      return classify(origin: origin, intent: FlutterChangeIntent.layout);
    }
    if (styleWords.any(text.contains)) {
      return classify(origin: origin, intent: FlutterChangeIntent.style);
    }
    if (contentWords.any(text.contains)) {
      return classify(origin: origin, intent: FlutterChangeIntent.content);
    }
    throw ArgumentError.value(request, 'request', 'change request does not match a known intent');
  }
}
