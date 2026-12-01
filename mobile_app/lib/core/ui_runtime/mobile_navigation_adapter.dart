class NavigationAdapterException implements Exception {
  const NavigationAdapterException(this.code, this.message, {this.routeId = ''});

  final String code;
  final String message;
  final String routeId;

  @override
  String toString() => 'NavigationAdapterException($code): $message'
      '${routeId.isEmpty ? '' : ' [$routeId]'}';
}

class PlatformDescriptor {
  const PlatformDescriptor({
    required this.platform,
    required this.surfaces,
    required this.entryTypes,
    this.capabilities = const <String>[],
    this.scope = 'global',
  });

  final String platform;
  final Set<String> surfaces;
  final Set<String> entryTypes;
  final List<String> capabilities;
  final String scope;

  bool supportsSurface(String surface) => surfaces.contains(surface.trim().toLowerCase());

  bool supportsEntry(String entryType) => entryTypes.contains(entryType.trim().toLowerCase());

  bool hasCapability(String capability) => capabilities.isEmpty || capabilities.contains(capability);

}

class NavigationDecision {
  const NavigationDecision.allowed({
    required this.routeId,
    required this.surface,
    required this.platform,
  })  : allowed = true,
        code = 'allowed',
        message = '';

  const NavigationDecision.denied(this.code, this.message)
      : allowed = false,
        routeId = '',
        surface = '',
        platform = '';

  final bool allowed;
  final String code;
  final String message;
  final String routeId;
  final String surface;
  final String platform;
}

const Set<String> kWebOnlyEntryTypes = <String>{
  'web_module',
  'mobile_web_runtime',
  'external_web_ui',
};

class MobileNavigationAdapter {
  MobileNavigationAdapter();

  final Map<String, PlatformDescriptor> _routes = <String, PlatformDescriptor>{};

  int get size => _routes.length;

  List<String> get routeIds => _routes.keys.toList(growable: false)..sort();

  void register({
    required String routeId,
    required PlatformDescriptor descriptor,
    required String platform,
    required String targetSurface,
  }) {
    final id = routeId.trim();
    if (!_validRouteId(id)) {
      throw NavigationAdapterException('invalid_route', 'routeId must start with / and contain no query', routeId: id);
    }
    if (descriptor.platform != platform.trim()) {
      throw NavigationAdapterException('platform_mismatch', 'descriptor platform does not match registration platform', routeId: id);
    }
    final surface = targetSurface.trim().toLowerCase();
    if (!descriptor.supportsSurface(surface)) {
      throw NavigationAdapterException('surface_unsupported', 'descriptor does not declare surface "$surface"', routeId: id);
    }
    if (_routes.containsKey(id)) {
      throw NavigationAdapterException('duplicate_route', 'route is already registered in this adapter', routeId: id);
    }
    _routes[id] = descriptor;
  }

  NavigationDecision resolve({
    required String routeId,
    required String platform,
    required String entryType,
    required String surface,
    required String scope,
  }) {
    final id = routeId.trim();
    final descriptor = _routes[id];
    if (descriptor == null) {
      return const NavigationDecision.denied('unknown_route', 'route is not registered in the isolated adapter');
    }
    if (descriptor.platform != platform.trim()) {
      return NavigationDecision.denied('platform_unsupported', 'route is registered for ${descriptor.platform}, not $platform');
    }
    final normalizedEntry = entryType.trim().toLowerCase();
    if (kWebOnlyEntryTypes.contains(normalizedEntry)) {
      return NavigationDecision.denied('web_only_provider', 'web-only entry "$normalizedEntry" must not start a Flutter page');
    }
    if (!descriptor.supportsEntry(normalizedEntry)) {
      return NavigationDecision.denied('entry_unsupported', 'descriptor does not accept entry type "$normalizedEntry"');
    }
    final target = surface.trim().toLowerCase();
    if (!descriptor.supportsSurface(target)) {
      return NavigationDecision.denied('surface_unsupported', 'descriptor does not declare surface "$target"');
    }
    if (descriptor.scope != scope.trim()) {
      return NavigationDecision.denied('cross_scope', 'descriptor scope ${descriptor.scope} does not match $scope');
    }
    return NavigationDecision.allowed(routeId: id, surface: target, platform: descriptor.platform);
  }
}

bool _validRouteId(String routeId) {
  if (!routeId.startsWith('/')) return false;
  if (routeId.contains('?') || routeId.contains('#') || routeId.contains('\\\\')) return false;
  if (routeId.length > 1 && routeId.endsWith('/')) return false;
  return !routeId.split('/').any((segment) => segment == '.' || segment == '..');
}

bool isWebOnlyNavigationEntry(String entryType) => kWebOnlyEntryTypes.contains(entryType.trim().toLowerCase());
