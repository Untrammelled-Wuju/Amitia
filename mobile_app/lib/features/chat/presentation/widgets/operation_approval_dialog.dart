import 'package:flutter/material.dart';

class OperationApprovalDialog extends StatelessWidget {
  const OperationApprovalDialog({
    super.key,
    required this.title,
    required this.content,
    required this.actions,
  });

  final Widget title;
  final Widget content;
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    return AlertDialog(title: title, content: content, actions: actions);
  }
}
