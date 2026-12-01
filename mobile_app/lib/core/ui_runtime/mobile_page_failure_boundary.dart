import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:flutter/material.dart';

import '../errors/original_error.dart';

enum MobilePageFailurePhase { schema, build, runtime }

class MobilePageUnavailableError extends Error {
  MobilePageUnavailableError(this.route);

  final String route;

  @override
  String toString() => 'no native page registered for route $route';
}

String mobilePageFailureCode(Object error) {
  if (error is MobilePageUnavailableError) return 'runtime_unavailable';
  if (error is TimeoutException) return 'render_timeout';
  if (error is FormatException || error is ArgumentError) {
    return 'ui_contract_invalid';
  }
  if (error is StateError) return 'ui_contract_invalid';
  return 'ui_crashed';
}

class MobilePageFailureReceipt {
  const MobilePageFailureReceipt({
    required this.pageKey,
    required this.route,
    required this.capability,
    required this.providerId,
    required this.contributionId,
    required this.phase,
    required this.code,
    required this.message,
    required this.stack,
    required this.digest,
    this.verified = false,
  });

  final String pageKey;
  final String route;
  final String capability;
  final String providerId;
  final String contributionId;
  final MobilePageFailurePhase phase;
  final String code;
  final String message;
  final String stack;
  final String digest;
  final bool verified;

  factory MobilePageFailureReceipt.capture({
    required String pageKey,
    required MobilePageFailurePhase phase,
    required Object error,
    StackTrace? stack,
    String route = '',
    String capability = '',
    String providerId = '',
    String contributionId = '',
  }) {
    final message = originalErrorText(error);
    final stackText = (stack ?? StackTrace.current).toString();
    final code = mobilePageFailureCode(error);
    final digest = computeDigest(
      pageKey: pageKey,
      route: route,
      capability: capability,
      providerId: providerId,
      contributionId: contributionId,
      phase: phase,
      code: code,
      message: message,
      stack: stackText,
    );
    return MobilePageFailureReceipt(
      pageKey: pageKey,
      route: route,
      capability: capability,
      providerId: providerId,
      contributionId: contributionId,
      phase: phase,
      code: code,
      message: message,
      stack: stackText,
      digest: digest,
    );
  }

  static String computeDigest({
    required String pageKey,
    required String route,
    required String capability,
    required String providerId,
    required String contributionId,
    required MobilePageFailurePhase phase,
    required String code,
    required String message,
    required String stack,
  }) {
    final payload = [
      pageKey,
      route,
      capability,
      providerId,
      contributionId,
      phase.name,
      code,
      message,
      stack,
    ].join('\u0000');
    return sha256.convert(utf8.encode(payload)).toString();
  }

  bool get digestValid =>
      digest ==
      computeDigest(
        pageKey: pageKey,
        route: route,
        capability: capability,
        providerId: providerId,
        contributionId: contributionId,
        phase: phase,
        code: code,
        message: message,
        stack: stack,
      );

  Map<String, Object?> toJson() => <String, Object?>{
    'pageKey': pageKey,
    'route': route,
    'capability': capability,
    'providerId': providerId,
    'contributionId': contributionId,
    'phase': phase.name,
    'code': code,
    'message': message,
    'stack': stack,
    'digest': digest,
    'verified': false,
  };
}

class MobilePageFailureJournal {
  static final List<MobilePageFailureReceipt> _entries = <MobilePageFailureReceipt>[];
  static int _limit = 50;

  static void configure({required int limit}) {
    if (limit < 1) throw ArgumentError.value(limit, 'limit', 'limit must be positive');
    _limit = limit;
    while (_entries.length > _limit) {
      _entries.removeAt(0);
    }
  }

  static void record(MobilePageFailureReceipt receipt) {
    _entries.add(receipt);
    while (_entries.length > _limit) {
      _entries.removeAt(0);
    }
  }

  static List<MobilePageFailureReceipt> recent({int? pageLimit}) {
    final limit = pageLimit ?? _limit;
    if (limit < 0) throw ArgumentError.value(limit, 'pageLimit', 'limit cannot be negative');
    if (limit == 0) return const <MobilePageFailureReceipt>[];
    return List<MobilePageFailureReceipt>.unmodifiable(
      _entries.length <= limit ? _entries : _entries.sublist(_entries.length - limit),
    );
  }

  static int get count => _entries.length;

  static void clear() => _entries.clear();
}

class MobilePageFailureBanner extends StatelessWidget {
  const MobilePageFailureBanner({
    super.key,
    required this.receipt,
    this.onRetry,
    this.compact = false,
  });

  final MobilePageFailureReceipt receipt;
  final VoidCallback? onRetry;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Material(
      color: theme.colorScheme.surfaceContainerHighest,
      child: Padding(
        padding: EdgeInsets.all(compact ? 8 : 16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '插件页面已回到原生页面',
              style: theme.textTheme.titleSmall,
            ),
            const SizedBox(height: 4),
            Text(
              '${receipt.code} · ${receipt.phase.name} · ${receipt.pageKey}',
              style: theme.textTheme.bodySmall,
            ),
            if (!compact) ...[
              const SizedBox(height: 8),
              SelectableText(
                receipt.message,
                style: theme.textTheme.bodySmall,
                maxLines: 6,
              ),
            ],
            if (onRetry != null) ...[
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerRight,
                child: TextButton(
                  onPressed: onRetry,
                  child: const Text('重试'),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class MobilePageFailureBoundary extends StatefulWidget {
  const MobilePageFailureBoundary({
    super.key,
    required this.pageKey,
    required this.builder,
    required this.nativeBuilder,
    this.route = '',
    this.capability = '',
    this.providerId = '',
    this.contributionId = '',
    this.onReceipt,
  });

  final String pageKey;
  final WidgetBuilder builder;
  final WidgetBuilder nativeBuilder;
  final String route;
  final String capability;
  final String providerId;
  final String contributionId;
  final ValueChanged<MobilePageFailureReceipt>? onReceipt;

  @override
  State<MobilePageFailureBoundary> createState() => _MobilePageFailureBoundaryState();
}

class _MobilePageFailureBoundaryState extends State<MobilePageFailureBoundary> {
  MobilePageFailureReceipt? _receipt;
  int _attempt = 0;

  @override
  void didUpdateWidget(covariant MobilePageFailureBoundary oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.pageKey != widget.pageKey) {
      _receipt = null;
      _attempt = 0;
    }
  }

  void _capture(Object error, StackTrace stack) {
    final receipt = MobilePageFailureReceipt.capture(
      pageKey: widget.pageKey,
      route: widget.route,
      capability: widget.capability,
      providerId: widget.providerId,
      contributionId: widget.contributionId,
      phase: MobilePageFailurePhase.build,
      error: error,
      stack: stack,
    );
    MobilePageFailureJournal.record(receipt);
    widget.onReceipt?.call(receipt);
    _receipt = receipt;
  }

  void _retry() {
    setState(() {
      _receipt = null;
      _attempt += 1;
    });
  }

  Widget _fallback(BuildContext context) {
    return Stack(
        fit: StackFit.expand,
        children: [
          KeyedSubtree(
            key: ValueKey<String>('native-fallback-${widget.pageKey}-$_attempt'),
            child: widget.nativeBuilder(context),
          ),
          Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            child: MobilePageFailureBanner(
              receipt: _receipt!,
              onRetry: _retry,
            ),
          ),
        ],
      );
  }

  @override
  Widget build(BuildContext context) {
    if (_receipt != null) return _fallback(context);
    try {
      return widget.builder(context);
    } catch (error, stack) {
      _capture(error, stack);
      return _fallback(context);
    }
  }
}

class MobileNativePageUnavailable extends StatelessWidget {
  const MobileNativePageUnavailable({super.key, required this.route});

  final String route;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      appBar: AppBar(title: const Text('页面不可用')),
      body: Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(Icons.extension_off_outlined, size: 48, color: theme.colorScheme.outline),
              const SizedBox(height: 12),
              Text('没有可用的原生页面', style: theme.textTheme.titleMedium),
              const SizedBox(height: 8),
              SelectableText(route, style: theme.textTheme.bodySmall),
              const SizedBox(height: 16),
              TextButton(
                onPressed: () => Navigator.maybePop(context),
                child: const Text('返回'),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
