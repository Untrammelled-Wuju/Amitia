package plugincontract

// CoreChatImportServiceID 是聊天导入域的稳定 serviceId。chat.import 不进入
// CoreCapabilitySpec 描述符目录（B45 回退后全仓唯一 spec 仍是 memory.search），
// 因此该标识独立存放，供 provider/bridge 与共享服务图 offer 复用。
const CoreChatImportServiceID = "chat.import"

// CoreChatImportContractHash 是 chat.import Core offer 的稳定契约哈希。
// 由于不再由输入/输出 schema 推导，取值由固定源串
// "builtin.core/core/chat.import@1.0.0;placement=device;scopes=device"
// 的 SHA-256 确定性固化（2026-12-12 B45 回退时登记），禁止随机生成或随构建变化。
const CoreChatImportContractHash = "sha256:5f89097a618ecc79b4f841124e5f61ea6b2e82defe4c0788c19d61aa39f4e96d"
