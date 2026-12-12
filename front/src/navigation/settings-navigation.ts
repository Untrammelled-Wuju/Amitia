export const settingsGroups = [
  { title: "使用偏好", items: [
    { label: "通用", path: "/settings/system" },
    { label: "外观", path: "/settings/theme" },
    { label: "通知", path: "/settings/notifications" },
    { label: "时间与地区", path: "/settings/temporal" },
  ] },
  { title: "AI 与安全", items: [
    { label: "模型配置", path: "/settings/model" },
    { label: "安全调控", path: "/settings/safety" },
  ] },
  { title: "数据与隐私", items: [
    { label: "数据管理", path: "/settings/data-management" },
    { label: "存储维护", path: "/storage" },
    { label: "聊天导入", path: "/import" },
    { label: "隐私扫描", path: "/settings/privacy-scan" },
    { label: "隐私说明", path: "/settings/privacy" },
    { label: "使用边界", path: "/settings/usage-boundary" },
  ] },
  { title: "运行与监控", items: [
    { label: "运行概览", path: "/settings/overview" },
    { label: "运行统计", path: "/settings/data" },
    { label: "我的运行状态", path: "/my-observability" },
    { label: "长期运行维护", path: "/long-running" },
  ] },
  { title: "诊断与高级", items: [
    { label: "维护诊断", path: "/settings/maintenance" },
    { label: "运行日志", path: "/settings/system-logs" },
    { label: "Prompt Trace", path: "/settings/prompt-trace" },
    { label: "BDI 决策可视化", path: "/decision-viz" },
    { label: "运行时调试", path: "/runtime-debug" },
    { label: "工作区浏览", path: "/workspaces" },
    { label: "界面提供者", path: "/settings/ui-providers" },
    { label: "高级系统", path: "/settings/advanced" },
  ] },
  { title: "支持与关于", items: [
    { label: "问题反馈", path: "/settings/feedback" },
    { label: "关于", path: "/settings/about" },
  ] },
];

export function resolveSettingsEntry(path: string): string {
  return settingsGroups.flatMap(group => group.items).find(
    item => path === item.path || path.startsWith(`${item.path}/`),
  )?.path ?? "";
}
