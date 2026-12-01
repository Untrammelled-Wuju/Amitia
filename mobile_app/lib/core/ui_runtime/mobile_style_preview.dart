import 'dart:convert';

const Set<String> kMutableStyleBuckets = <String>{
  'palette',
  'typography',
  'layout',
  'icons',
  'components',
  'componentVariants',
};

class StylePreviewException implements Exception {
  const StylePreviewException(this.code, this.message, {this.fields = const <String>[], this.expected, this.actual});

  final String code;
  final String message;
  final List<String> fields;
  final int? expected;
  final int? actual;

  bool get isRevisionConflict => code == 'revision_conflict';

  @override
  String toString() => 'StylePreviewException($code): $message'
      '${fields.isEmpty ? '' : ' [${fields.join(', ')}]'}';
}

class MobileStyleSnapshot {
  MobileStyleSnapshot({
    required this.revision,
    required Map<String, dynamic> patch,
    required List<Map<String, dynamic>> rules,
  })  : patch = _deepCopyMap(patch),
        rules = rules.map(_deepCopyMap).toList(growable: false);

  final int revision;
  final Map<String, dynamic> patch;
  final List<Map<String, dynamic>> rules;

  String get digest {
    final body = jsonEncode(<String, dynamic>{'revision': revision, 'patch': patch, 'rules': rules});
    var hash = 2166136261;
    for (final unit in utf8.encode(body)) {
      hash ^= unit;
      hash = (hash * 16777619) & 0xFFFFFFFF;
    }
    return hash.toRadixString(16).padLeft(8, '0');
  }
}

MobileStyleSnapshot captureMobileStyleSnapshot({
  required int revision,
  Map<String, dynamic> patch = const <String, dynamic>{},
  List<Map<String, dynamic>> rules = const <Map<String, dynamic>>[],
}) {
  if (revision < 0) {
    throw const StylePreviewException('invalid_revision', 'revision must be non-negative');
  }
  return MobileStyleSnapshot(revision: revision, patch: patch, rules: rules);
}

class StyleFieldDiff {
  const StyleFieldDiff({required this.added, required this.changed, required this.removed});

  final List<String> added;
  final List<String> changed;
  final List<String> removed;

  bool get isEmpty => added.isEmpty && changed.isEmpty && removed.isEmpty;
}

class StyleChangePreview {
  const StyleChangePreview({
    required this.expectedRevision,
    required this.revision,
    required this.patch,
    required this.rules,
    required this.diff,
  });

  final int expectedRevision;
  final int revision;
  final Map<String, dynamic> patch;
  final List<Map<String, dynamic>> rules;
  final StyleFieldDiff diff;

  bool get applied => false;

  MobileStyleSnapshot toSnapshot() =>
      MobileStyleSnapshot(revision: revision, patch: patch, rules: rules);
}

StyleChangePreview previewStyleChange({
  required MobileStyleSnapshot current,
  required int expectedRevision,
  required Map<String, dynamic> changes,
}) {
  if (expectedRevision < 1) {
    throw const StylePreviewException('revision_required', 'style preview requires a positive expectedRevision');
  }
  if (expectedRevision != current.revision) {
    throw StylePreviewException(
      'revision_conflict',
      'style revision conflict: expected $expectedRevision, current ${current.revision}',
      expected: expectedRevision,
      actual: current.revision,
    );
  }
  final unknown = changes.keys.where((key) => !kMutableStyleBuckets.contains(key) && key != 'rules').toList()..sort();
  if (unknown.isNotEmpty) {
    throw StylePreviewException('invalid_field', 'style fields are not mutable: ${unknown.join(', ')}', fields: unknown);
  }
  final patch = _deepCopyMap(current.patch);
  for (final bucket in kMutableStyleBuckets) {
    if (!changes.containsKey(bucket)) continue;
    final value = changes[bucket];
    if (value is! Map) {
      throw StylePreviewException('invalid_field', 'style bucket "$bucket" must be an object', fields: <String>[bucket]);
    }
    final existing = patch[bucket];
    patch[bucket] = <String, dynamic>{
      ...(existing is Map ? existing.cast<String, dynamic>() : const <String, dynamic>{}),
      ...value.cast<String, dynamic>(),
    };
  }
  final rules = current.rules.map(_deepCopyMap).toList();
  final rawRules = changes['rules'];
  if (rawRules != null) {
    if (rawRules is! List) {
      throw const StylePreviewException('invalid_field', 'rules must be a list', fields: <String>['rules']);
    }
    for (final raw in rawRules) {
      if (raw is! Map) {
        throw const StylePreviewException('invalid_rule', 'style rule must be an object');
      }
      final rule = raw.cast<String, dynamic>();
      final target = (rule['target'] ?? '').toString().trim();
      final properties = rule['properties'];
      if (target.isEmpty) {
        throw const StylePreviewException('invalid_rule', 'style rule target is required');
      }
      if (properties is! Map || properties.isEmpty) {
        throw const StylePreviewException('invalid_rule', 'style rule properties are required');
      }
      rules.add(_deepCopyMap(rule));
    }
  }
  final diff = _diffPatch(current.patch, patch);
  if (diff.isEmpty && rules.length == current.rules.length) {
    throw const StylePreviewException('empty_preview', 'style preview has no changes');
  }
  return StyleChangePreview(
    expectedRevision: expectedRevision,
    revision: current.revision + 1,
    patch: patch,
    rules: rules,
    diff: diff,
  );
}

StyleFieldDiff _diffPatch(Map<String, dynamic> before, Map<String, dynamic> after) {
  final added = <String>[];
  final changed = <String>[];
  final removed = <String>[];
  for (final key in after.keys) {
    if (!before.containsKey(key)) {
      added.add(key);
    } else if (jsonEncode(before[key]) != jsonEncode(after[key])) {
      changed.add(key);
    }
  }
  for (final key in before.keys) {
    if (!after.containsKey(key)) removed.add(key);
  }
  added.sort();
  changed.sort();
  removed.sort();
  return StyleFieldDiff(added: added, changed: changed, removed: removed);
}

class MobileStyleActivation {
  MobileStyleActivation(MobileStyleSnapshot current, {this.historyLimit = 5}) : _current = current {
    if (historyLimit < 1) {
      throw const StylePreviewException('invalid_history', 'historyLimit must be positive');
    }
  }

  MobileStyleSnapshot _current;
  final int historyLimit;
  final List<MobileStyleSnapshot> _history = <MobileStyleSnapshot>[];

  MobileStyleSnapshot get current => _current;

  int get undoDepth => _history.length;

  void activate(
    StyleChangePreview preview,
    int expectedRevision, {
    required void Function(StyleChangePreview preview) onApply,
    required bool Function(StyleChangePreview preview) onVerify,
    required void Function(MobileStyleSnapshot snapshot) onRestore,
  }) {
    if (preview.expectedRevision != expectedRevision) {
      throw StylePreviewException(
        'revision_conflict',
        'preview was built for ${preview.expectedRevision}, commit asked for $expectedRevision',
        expected: preview.expectedRevision,
        actual: expectedRevision,
      );
    }
    if (expectedRevision != _current.revision) {
      throw StylePreviewException(
        'revision_conflict',
        'style revision conflict: expected $expectedRevision, current ${_current.revision}',
        expected: expectedRevision,
        actual: _current.revision,
      );
    }
    final previous = _current;
    onApply(preview);
    if (!onVerify(preview)) {
      onRestore(previous);
      throw const StylePreviewException('verify_failed', 'style readback does not match the preview');
    }
    _history.add(previous);
    while (_history.length > historyLimit) {
      _history.removeAt(0);
    }
    _current = preview.toSnapshot();
  }

  void undo({required void Function(MobileStyleSnapshot snapshot) onRestore}) {
    if (_history.isEmpty) {
      throw const StylePreviewException('nothing_to_undo', 'no style snapshot to restore');
    }
    final previous = _history.removeLast();
    onRestore(previous);
    _current = previous;
  }
}

Map<String, dynamic> _deepCopyMap(Map<dynamic, dynamic> source) {
  final encoded = jsonEncode(source);
  return (jsonDecode(encoded) as Map).cast<String, dynamic>();
}
