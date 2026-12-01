enum PageResourceKind { widget, subscription, timer, cache }

class PageDisposalException implements Exception {
  const PageDisposalException(this.pageId, this.failures);

  final String pageId;
  final List<Object> failures;

  @override
  String toString() => 'PageDisposalException($pageId): ${failures.length} resource(s) failed to dispose';
}

class PageResourceToken {
  PageResourceToken._(this.pageId, this.kind, this.label, this._dispose);

  final String pageId;
  final PageResourceKind kind;
  final String label;
  void Function()? _dispose;

  bool get disposed => _dispose == null;

  void dispose() {
    final action = _dispose;
    if (action == null) return;
    _dispose = null;
    action();
  }
}

class PageDisposalRegistry {
  final Map<String, List<PageResourceToken>> _resources = <String, List<PageResourceToken>>{};

  int get pageCount => _resources.length;

  int countOf(String pageId) => _resources[pageId]?.where((token) => !token.disposed).length ?? 0;

  int get totalLive => _resources.values.expand((tokens) => tokens).where((token) => !token.disposed).length;

  PageResourceToken register({
    required String pageId,
    required PageResourceKind kind,
    required String label,
    required void Function() dispose,
  }) {
    final id = pageId.trim();
    if (id.isEmpty) {
      throw ArgumentError.value(pageId, 'pageId', 'page id is required');
    }
    final token = PageResourceToken._(id, kind, label.trim(), dispose);
    _resources.putIfAbsent(id, () => <PageResourceToken>[]).add(token);
    return token;
  }

  List<PageResourceToken> liveOf(String pageId) =>
      (_resources[pageId] ?? const <PageResourceToken>[]).where((token) => !token.disposed).toList(growable: false);

  List<PageResourceToken> disposePage(String pageId) {
    final tokens = liveOf(pageId);
    final failures = <Object>[];
    for (final token in tokens) {
      try {
        token.dispose();
      } catch (error) {
        failures.add(error);
      }
    }
    _resources.remove(pageId);
    if (failures.isNotEmpty) throw PageDisposalException(pageId, failures);
    return tokens;
  }

  void disposeAll() {
    for (final pageId in _resources.keys.toList(growable: false)) {
      try {
        disposePage(pageId);
      } on PageDisposalException {
        continue;
      }
    }
  }

  Map<String, int> leakReport() {
    final report = <String, int>{};
    for (final entry in _resources.entries) {
      final live = entry.value.where((token) => !token.disposed).length;
      if (live > 0) report[entry.key] = live;
    }
    return report;
  }
}
