import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:amitia_app/features/chat/presentation/widgets/operation_approval_dialog.dart';

void main() {
  testWidgets('shows shared approval content and returns the decision', (
    tester,
  ) async {
    bool? result;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) {
            return TextButton(
              onPressed: () async {
                result = await showDialog<bool>(
                  context: context,
                  builder: (context) {
                    return OperationApprovalDialog(
                      title: const Text('样式变更需要批准'),
                      content: const Text('chat.composer.input'),
                      actions: [
                        TextButton(
                          onPressed: () => Navigator.pop(context, false),
                          child: const Text('拒绝'),
                        ),
                        FilledButton(
                          onPressed: () => Navigator.pop(context, true),
                          child: const Text('本次允许'),
                        ),
                      ],
                    );
                  },
                );
              },
              child: const Text('打开'),
            );
          },
        ),
      ),
    );
    await tester.tap(find.text('打开'));
    await tester.pumpAndSettle();
    expect(find.text('样式变更需要批准'), findsOneWidget);
    expect(find.text('chat.composer.input'), findsOneWidget);
    await tester.tap(find.text('本次允许'));
    await tester.pumpAndSettle();
    expect(result, isTrue);
  });
}
