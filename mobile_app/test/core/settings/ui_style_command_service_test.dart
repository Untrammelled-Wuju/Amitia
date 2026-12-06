import 'dart:async';
import 'dart:io';

import 'package:amitia_app/core/settings/appearance_preferences.dart';
import 'package:amitia_app/core/settings/background_preferences.dart';
import 'package:amitia_app/core/settings/ui_style_command_service.dart';
import 'package:amitia_app/core/settings/ui_style_profile.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late Directory root;

  setUp(() async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    root = await Directory.systemTemp.createTemp('amitia-style-command-test-');
  });

  tearDown(() async {
    if (await root.exists()) await root.delete(recursive: true);
  });

  test(
    'applies appearance, token patch and background, then undo and reset',
    () async {
      final container = ProviderContainer(
        overrides: <Override>[
          backgroundPreferencesProvider.overrideWith(
            (ref) => BackgroundPreferencesNotifier(directory: () async => root),
          ),
        ],
      );
      addTearDown(container.dispose);
      final service = container.read(uiStyleCommandServiceProvider);

      final applied = await service.execute(
        action: 'apply',
        expectedRevision: 0,
        changes: <String, dynamic>{
          'schemaVersion': 1,
          'themeMode': 'dark',
          'accentColor': '#52B788',
          'fontScale': 1.15,
          'cornerStyle': 2,
          'palette': <String, dynamic>{'accentPrimary': '#52B788'},
          'background': <String, dynamic>{
            'mode': 'gradient',
            'gradientStart': '#111214',
            'gradientEnd': '#1A2635',
            'opacity': 0.7,
          },
        },
      );

      expect(applied['ok'], true);
      await expectLater(
        service.execute(
          action: 'apply',
          expectedRevision: 1,
          changes: <String, dynamic>{'schemaVersion': 2},
        ),
        throwsA(
          isA<StateError>().having(
            (error) => error.message,
            'message',
            'schemaVersion must be 1',
          ),
        ),
      );
      expect(container.read(uiStylePatchProvider).revision, 1);
      expect(container.read(appearancePreferencesProvider).fontScale, 1.15);
      expect(
        container.read(backgroundPreferencesProvider).mode,
        BackgroundDisplayMode.gradient,
      );

      final undone = await service.execute(
        action: 'undo',
        expectedRevision: 1,
        changes: const <String, dynamic>{},
      );
      expect(undone['ok'], true);
      expect(container.read(uiStylePatchProvider).patch, isEmpty);
      expect(container.read(backgroundPreferencesProvider).active, false);

      await service.execute(
        action: 'apply',
        expectedRevision: 2,
        changes: <String, dynamic>{'themeMode': 'light'},
      );
      final reset = await service.execute(
        action: 'reset',
        expectedRevision: 3,
        changes: const <String, dynamic>{},
      );
      expect(reset['ok'], true);
      expect(container.read(uiStylePatchProvider).patch, isEmpty);
      expect(
        container.read(appearancePreferencesProvider).themeMode.name,
        'system',
      );
    },
  );

  test('rejects stale revisions', () async {
    final container = ProviderContainer(
      overrides: <Override>[
        backgroundPreferencesProvider.overrideWith(
          (ref) => BackgroundPreferencesNotifier(directory: () async => root),
        ),
      ],
    );
    addTearDown(container.dispose);
    final service = container.read(uiStyleCommandServiceProvider);
    await expectLater(
      service.execute(
        action: 'apply',
        expectedRevision: 4,
        changes: <String, dynamic>{'themeMode': 'dark'},
      ),
      throwsA(isA<StateError>()),
    );
  });

  test('serializes concurrent writes for the same revision', () async {
    final container = ProviderContainer(
      overrides: <Override>[
        backgroundPreferencesProvider.overrideWith(
          (ref) => BackgroundPreferencesNotifier(directory: () async => root),
        ),
      ],
    );
    addTearDown(container.dispose);
    final service = container.read(uiStyleCommandServiceProvider);
    final first = service.execute(
      action: 'apply',
      expectedRevision: 0,
      changes: <String, dynamic>{'themeMode': 'dark'},
    );
    final second = service.execute(
      action: 'apply',
      expectedRevision: 0,
      changes: <String, dynamic>{'themeMode': 'light'},
    );
    final rejected = expectLater(second, throwsStateError);
    expect((await first)['revision'], 1);
    await rejected;
    expect(container.read(uiStylePatchProvider).revision, 1);
    expect(
      container.read(appearancePreferencesProvider).themeMode.name,
      'dark',
    );
  });

  test('history write guards leave the saved undo entry intact', () async {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(uiStylePatchProvider.notifier);
    final snapshot = <String, dynamic>{'revision': 2};
    final expired = StateError('deadline reached before history write');
    void rejectWrite() => throw expired;

    await expectLater(
      notifier.pushHistory(snapshot, beforeWrite: rejectWrite),
      throwsA(same(expired)),
    );
    expect(await notifier.loadHistory(), isEmpty);
    await notifier.pushHistory(snapshot);
    await expectLater(
      notifier.popHistory(beforeWrite: rejectWrite),
      throwsA(same(expired)),
    );
    expect(await notifier.loadHistory(), <Map<String, dynamic>>[snapshot]);
  });

  test(
    'expires commands during initialization and while queued without writes',
    () async {
      final initializing = Completer<void>();
      final directory = Completer<Directory>();
      final container = ProviderContainer(
        overrides: <Override>[
          backgroundPreferencesProvider.overrideWith(
            (ref) => BackgroundPreferencesNotifier(
              directory: () {
                initializing.complete();
                return directory.future;
              },
            ),
          ),
        ],
      );
      addTearDown(container.dispose);
      final service = container.read(uiStyleCommandServiceProvider);
      final deadline = DateTime.now().add(const Duration(milliseconds: 250));
      final expired = throwsA(
        isA<StateError>().having(
          (error) => error.message,
          'message',
          contains('style command expired'),
        ),
      );

      final initializingCommand = expectLater(
        service.execute(
          action: 'apply',
          expectedRevision: 0,
          changes: <String, dynamic>{'themeMode': 'dark'},
          expiresAt: deadline,
        ),
        expired,
      );
      await initializing.future.timeout(const Duration(seconds: 2));
      final queuedCommand = expectLater(
        service.execute(
          action: 'reset',
          expectedRevision: 0,
          changes: const <String, dynamic>{},
          expiresAt: deadline,
        ),
        expired,
      );
      await Future<void>.delayed(
        deadline.difference(DateTime.now()) + const Duration(milliseconds: 20),
      );
      directory.complete(root);
      await initializingCommand;
      await queuedCommand;

      final patch = container.read(uiStylePatchProvider);
      expect(patch.revision, 0);
      expect(patch.patch, isEmpty);
      expect(
        container.read(appearancePreferencesProvider).themeMode.name,
        'system',
      );
      expect(
        await container.read(uiStylePatchProvider.notifier).loadHistory(),
        isEmpty,
      );

      final fresh = await service.execute(
        action: 'apply',
        expectedRevision: 0,
        changes: <String, dynamic>{'themeMode': 'light'},
      );
      expect(fresh['revision'], 1);
    },
  );
}
