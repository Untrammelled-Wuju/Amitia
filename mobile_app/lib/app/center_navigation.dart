import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'app_routes.dart';

abstract final class CenterNavigation {
  static void openExtensionCenter(BuildContext context) {
    final router = GoRouter.of(context);
    final current = router.routerDelegate.currentConfiguration.fullPath;
    if (current == AppRoutes.extensions) return;
    router.push(AppRoutes.extensions);
  }
}
