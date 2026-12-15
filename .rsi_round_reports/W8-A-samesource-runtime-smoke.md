# W8-A 同源 runtime 重建与真机验证（2026-12-13，子代理执行 + 主线复核）

## 结论

- **「本机无法重建 Android arm64 runtime」的旧结论被推翻**：官方 fresh 管线 `runtime/scripts/build-fresh-runtime-package-android-arm64.py` 可在本地产出 format-2 runtime zip。
- 新 runtime 与内嵌包（e05e044b）逐组件对比仅 `runtime.backend` 变化；字节级核对确认新 backend 不含旧校验串「所属角色不能为空」。
- 通过 `FROZEN_RUNTIME_PACKAGE_PATH` 构建的 debug APK 已成功安装到 JV9LT8JB8TVKNJ65，Runtime READY，真机 API 级回归 PASS。
- 未完成：UI 两 kind 创建/编辑/立即执行/历史回读——uiautomator dump 时设备掉线并伴随主机工具整体超时（非本任务引入）。

## 产物（已主线复核哈希）

| 产物 | 位置 | SHA-256 |
|---|---|---|
| 新 backend | /tmp/w8a/backend/amitia-server（临时目录，待设备复验后可清理） | 9f22a2fb… |
| 新 runtime zip | `artifacts/rsi/w8a/amitia-runtime-1.0.0.zip`（189,512,136 B） | `58d74cd33e6fb7f7…` |
| 新 APK | `mobile_app/build/app/outputs/flutter-apk/app-debug.apk`（306,701,208 B，2026-12-13 23:56） | `091a14e6f1dc5d74…` |

- `validate-runtime-package.py --expected-source-commit 495c3af77…` 对新 zip 退出 0。
- bundled 资产未被改动（仓库 git status 无 android assets 变更），打包使用 FROZEN_RUNTIME_PACKAGE_PATH 覆盖。

## 真机 API 验收（PASS）

- Runtime READY、Core 端口就绪、plugin_manager READY。
- `POST /api/reminders` 不带 characterId：返回 200，`data.id=1763563522511097856`，`binding.roleId=50ea7429…`（旧 runtime 此处返回 400「所属角色不能为空」）。
- 设备随后 offline，UI 自动化终止；主机工具面同时出现整体执行超时（连续影响后续三个目标轮次）。

## 遗留与恢复条件

1. 真机 UI 全链（两 kind 创建、编辑、立即执行、历史回读、默认角色发送、探针清理）需设备重新连接后执行；APK 已就绪可直接安装。
2. iOS 无条件，保持环境边界登记。
3. 完成 1 后 E01-02 可收口（手机项用户已裁定通过；iOS 按环境边界如实登记）。
