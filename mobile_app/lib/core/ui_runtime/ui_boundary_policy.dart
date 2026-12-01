import 'dart:convert';

const Set<String> kDynamicPageFields = <String>{
  'slotId',
  'kind',
  'layout',
  'fallbackPolicy',
  'supportedKinds',
  'scope',
  'contractVersion',
  'parentSlotId',
  'ownerExtension',
};

const Set<String> kSupportedLayouts = <String>{
  'inline',
  'stack',
  'row',
  'grid',
  'tabs',
  'panel',
  'drawer',
  'modal',
  'hidden',
};

const Set<String> kSupportedDispatchKinds = <String>{
  'single',
  'list',
  'keyed',
  'chain',
  'hoc',
};

String normalizeLayoutName(String raw) {
  final layout = raw.trim().toLowerCase();
  if (layout.isEmpty) return 'stack';
  if (!kSupportedLayouts.contains(layout)) {
    throw UiBoundaryException(
      'unsupported_layout',
      'layout "$layout" cannot be applied at runtime; a Dart source patch is required',
      fields: <String>[layout],
    );
  }
  return layout;
}

class UiBoundaryException implements Exception {
  const UiBoundaryException(this.code, this.message, {this.fields = const <String>[]});

  final String code;
  final String message;
  final List<String> fields;

  bool get runtimeMutable => false;

  bool get patchRequired => code == 'unsupported_layout';

  @override
  String toString() => 'UiBoundaryException($code): $message'
      '${fields.isEmpty ? '' : ' [${fields.join(', ')}]'}';
}

class DynamicPageDeclaration {
  const DynamicPageDeclaration({
    required this.slotId,
    required this.kind,
    required this.layout,
    required this.fallbackPolicy,
    required this.supportedKinds,
    required this.scope,
    required this.contractVersion,
  });

  final String slotId;
  final String kind;
  final String layout;
  final String fallbackPolicy;
  final List<String> supportedKinds;
  final String scope;
  final int contractVersion;

  Map<String, dynamic> toJson() => <String, dynamic>{
        'slotId': slotId,
        'kind': kind,
        'layout': layout,
        'fallbackPolicy': fallbackPolicy,
        'supportedKinds': supportedKinds,
        'scope': scope,
        'contractVersion': contractVersion,
      };
}

DynamicPageDeclaration parseDynamicPageDeclaration(Map<String, dynamic> raw) {
  final unknown = raw.keys.where((key) => !kDynamicPageFields.contains(key)).toList()..sort();
  if (unknown.isNotEmpty) {
    throw UiBoundaryException(
      'unknown_field',
      'dynamic page fields are not supported: ${unknown.join(', ')}',
      fields: unknown,
    );
  }
  final slotId = (raw['slotId'] ?? '').toString().trim();
  if (slotId.isEmpty) {
    throw const UiBoundaryException('invalid_slot', 'slotId is required');
  }
  final kind = (raw['kind'] ?? '').toString().trim();
  if (kind.isEmpty) {
    throw const UiBoundaryException('invalid_kind', 'kind is required');
  }
  if (!kSupportedDispatchKinds.contains(kind)) {
    throw UiBoundaryException(
      'unsupported_kind',
      'dispatch kind "$kind" is not implemented on Flutter; a Dart source patch is required',
      fields: <String>[kind],
    );
  }
  final layout = normalizeLayoutName((raw['layout'] ?? 'stack').toString());
  final supportedRaw = raw['supportedKinds'];
  final supported = supportedRaw is List
      ? supportedRaw.map((item) => item.toString().trim()).where((item) => item.isNotEmpty).toList(growable: false)
      : const <String>[];
  final contract = raw['contractVersion'];
  final contractVersion = contract is num ? contract.toInt() : int.tryParse(contract?.toString() ?? '') ?? 1;
  if (contractVersion < 1) {
    throw UiBoundaryException('invalid_contract', 'contractVersion must be >= 1', fields: <String>['$contractVersion']);
  }
  return DynamicPageDeclaration(
    slotId: slotId,
    kind: kind,
    layout: layout,
    fallbackPolicy: (raw['fallbackPolicy'] ?? 'empty').toString().trim(),
    supportedKinds: supported,
    scope: (raw['scope'] ?? 'session').toString().trim(),
    contractVersion: contractVersion,
  );
}

bool nativeSurfaceReplaceable(String surfaceId) => false;

bool layoutRequiresSourcePatch(String layout) => !kSupportedLayouts.contains(layout.trim().toLowerCase());

List<String> declaredKindsWithoutSupport(DynamicPageDeclaration declaration, Iterable<String> renderedKinds) {
  if (declaration.supportedKinds.isEmpty) return const <String>[];
  final rendered = renderedKinds.toSet();
  return declaration.supportedKinds.where((kind) => !rendered.contains(kind)).toList()..sort();
}

String describeBoundary(DynamicPageDeclaration declaration) => jsonEncode(<String, dynamic>{
      'slotId': declaration.slotId,
      'layout': declaration.layout,
      'runtimeMutable': true,
      'sourcePatchRequired': false,
    });
