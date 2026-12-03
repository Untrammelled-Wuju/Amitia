import type { Router } from "vue-router";
import { isNavigationAllowed } from "../navigation/nav-whitelist";

export async function navigateAndConfirm(router: Router, target: string): Promise<string> {
  if (!isNavigationAllowed(target, router)) throw new Error(`navigation target is invalid or unavailable: ${target}`);
  if (router.currentRoute.value.fullPath !== target) {
    const failure = await router.push(target);
    if (failure) throw failure;
  }
  const route = router.currentRoute.value.fullPath;
  if (route !== target) throw new Error(`navigation target ${target} resolved to ${route}`);
  return route;
}
