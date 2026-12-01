package authority

import (
	"fmt"
	"sort"
	"strings"
)

type TrustDomain string

const (
	TrustDomainIdentity     TrustDomain = "trust.identity"
	TrustDomainAudit        TrustDomain = "trust.audit"
	TrustDomainPluginHost   TrustDomain = "trust.plugin_host"
	TrustDomainServiceGraph TrustDomain = "trust.service_graph"
	TrustDomainCapability   TrustDomain = "trust.capability"
	TrustDomainHostAPI      TrustDomain = "trust.host_api"
	TrustDomainLedger       TrustDomain = "trust.ledger"
	TrustDomainRuntime      TrustDomain = "trust.runtime"
	TrustDomainPackage      TrustDomain = "trust.package"
	TrustDomainDevice       TrustDomain = "trust.device"
	TrustDomainRelease      TrustDomain = "trust.release"
	TrustDomainStorage      TrustDomain = "trust.storage"
)

type TrustedRootEntry struct {
	CardID           string
	Domain           TrustDomain
	Title            string
	Canonical        Domain
	OwnerPackage     string
	TrustedRoot      bool
	EntryPoints      []string
	ApprovalRequired []string
	ExtensionPoints  []string
	CannotTakeOver   []string
	EvidenceRequired []string
}

var trustEvidenceFields = []string{
	"cardId",
	"domain",
	"trustedRoot",
	"sourceHash",
	"command",
	"exitCode",
	"isolationProof",
	"reviewer",
}

var trustedRootMatrix = []TrustedRootEntry{
	{
		CardID:       "T01",
		Domain:       TrustDomainIdentity,
		Title:        "身份与授权",
		Canonical:    DomainPermission,
		OwnerPackage: "backend/internal/extension/kernel/permission",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/permission/broker.go:Evaluate",
			"backend/internal/extension/kernel/permission/broker.go:Grant",
			"backend/internal/agentpermission/policy.go:Evaluate",
			"backend/internal/auth/permissions.go:StandardPermissions",
		},
		ApprovalRequired: []string{
			"plugin.install",
			"plugin.enable",
			"permission.grant",
			"permission.upgrade",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/permission/broker.go:TrustLevelChecker",
			"backend/internal/extension/kernel/permission/audit.go:Recorder",
		},
		CannotTakeOver: []string{
			"PermissionBroker.Evaluate",
			"PermissionBroker.Grant",
			"PermissionBroker.Revoke",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T02",
		Domain:       TrustDomainAudit,
		Title:        "审计与完整错误链",
		Canonical:    DomainEvent,
		OwnerPackage: "backend/internal/securityaudit",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/host_api/gateway.go:Call",
			"backend/internal/securityaudit/repository.go:Insert",
			"backend/internal/extension/kernel/persistence/sqlite/host_api_audit_repository.go:PutAuditLog",
		},
		ApprovalRequired: []string{
			"audit.export",
			"audit.retention.change",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/host_api/gateway.go:recordAudit",
			"backend/internal/securityaudit/repository.go:ListSpaceEvents",
		},
		CannotTakeOver: []string{
			"HostAPIGateway.Call",
			"AuditRepository.Insert",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T03",
		Domain:       TrustDomainPluginHost,
		Title:        "插件宿主与隔离",
		Canonical:    DomainPlugin,
		OwnerPackage: "backend/internal/extension/kernel/trusted_service",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/trusted_service/supervisor.go:NewProcessSupervisor",
			"backend/internal/extension/kernel/trusted_service/quarantine.go:Quarantine",
			"backend/internal/extension/kernel/trusted_service/network_sandbox.go",
		},
		ApprovalRequired: []string{
			"plugin.process.spawn",
			"plugin.network.allow",
			"plugin.quarantine.lift",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/trusted_service/scoped_breaker.go:BreakerKey",
			"backend/internal/extension/kernel/runtime_supervisor/fake.go",
		},
		CannotTakeOver: []string{
			"IsQuarantined",
			"NewProcessSupervisorWithVerifier",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T04",
		Domain:       TrustDomainServiceGraph,
		Title:        "服务图与服务目录",
		Canonical:    DomainCapability,
		OwnerPackage: "backend/internal/extension/kernel/plugincontract",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/plugincontract/service_graph.go:Resolve",
			"backend/internal/extension/kernel/plugincontract/service_catalog.go:Resolve",
			"backend/internal/extension/kernel/plugincontract/service_graph.go:validateProvider",
		},
		ApprovalRequired: []string{
			"service.binding.replace",
			"service.priority.override",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/plugincontract/adapter_registry.go:TrustLevel",
			"backend/internal/extension/kernel/plugincontract/service_catalog.go:Bindings",
		},
		CannotTakeOver: []string{
			"ServiceGraph.Resolve",
			"ServiceCatalog.Replace",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T05",
		Domain:       TrustDomainCapability,
		Title:        "Capability Provider 目录",
		Canonical:    DomainCapability,
		OwnerPackage: "backend/internal/extension/kernel/capability",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/capability/provider_registry.go",
			"backend/internal/extension/kernel/capability/resolver.go:applyHardFilter",
			"backend/internal/extension/kernel/capability/manifest_provider_adapter.go:providerRuntimeType",
		},
		ApprovalRequired: []string{
			"capability.provider.register",
			"capability.priority.override",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/capability/definition.go:Priority",
			"backend/internal/extension/kernel/capability/manifest_provider_adapter.go:Placement",
		},
		CannotTakeOver: []string{
			"CapabilityResolver.Resolve",
			"ProviderRegistry.Register",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T06",
		Domain:       TrustDomainHostAPI,
		Title:        "Host API 与最小授权",
		Canonical:    DomainCapability,
		OwnerPackage: "backend/internal/extension/kernel/host_api",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/host_api/gateway.go:Call",
			"backend/internal/extension/kernel/host_api/capability_matrix.go:AllRegisteredMethods",
			"backend/internal/extension/kernel/host_api/permission_mapping.go",
		},
		ApprovalRequired: []string{
			"hostapi.method.expose",
			"hostapi.scope.widen",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/host_api/gateway.go:recordAudit",
			"backend/internal/extension/kernel/host_api/capability_matrix.go:CapabilityEntry",
		},
		CannotTakeOver: []string{
			"HostAPIGateway.Call",
			"AllRegisteredMethods",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T07",
		Domain:       TrustDomainLedger,
		Title:        "事务与执行账本",
		Canonical:    DomainEvent,
		OwnerPackage: "backend/internal/devicemesh/executionjournal",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/devicemesh/executionjournal/ledger.go:Commit",
			"backend/internal/devicemesh/executionjournal/ledger.go:runAndRecord",
			"backend/internal/extension/kernel/event/event_outbox.go:ClaimNext",
			"backend/internal/outbox/model.go:ValidateTransition",
		},
		ApprovalRequired: []string{
			"ledger.manual.resolve",
			"outbox.force.dispatch",
		},
		ExtensionPoints: []string{
			"backend/internal/devicemesh/executionjournal/effect_token.go:IssueEffectToken",
			"backend/internal/extension/kernel/event/event_outbox.go:RenewLease",
		},
		CannotTakeOver: []string{
			"InvocationLedger.Commit",
			"ValidateTransition",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T08",
		Domain:       TrustDomainRuntime,
		Title:        "运行时基础与系统健康",
		Canonical:    DomainTask,
		OwnerPackage: "backend/internal/runtimehost",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/runtimehost/supervisor.go",
			"backend/internal/runtimehost/health_probe.go",
			"backend/internal/health/checker.go",
			"backend/internal/runtimeobservability/snapshot.go",
		},
		ApprovalRequired: []string{
			"runtime.restart",
			"runtime.health.override",
		},
		ExtensionPoints: []string{
			"backend/internal/runtimehost/capability.go",
			"backend/internal/runtimehost/process_spec.go",
		},
		CannotTakeOver: []string{
			"runtimehost.Supervisor",
			"health.Checker",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T09",
		Domain:       TrustDomainPackage,
		Title:        "插件包验证与更新",
		Canonical:    DomainPlugin,
		OwnerPackage: "backend/internal/extension/kernel/package_security",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/package_security/integrity.go:Verify",
			"backend/internal/extension/kernel/package_security/policy.go",
			"backend/internal/extension/kernel/trust/service.go:VerifyAndEvaluate",
			"backend/internal/extension/kernel/trust/revocation.go",
		},
		ApprovalRequired: []string{
			"package.trust.override",
			"package.revocation.lift",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/package_security/publisher.go",
			"backend/internal/extension/kernel/trust/official.go",
		},
		CannotTakeOver: []string{
			"Integrity.Verify",
			"TrustService.VerifyAndEvaluate",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T10",
		Domain:       TrustDomainDevice,
		Title:        "设备统筹与归属",
		Canonical:    DomainDevice,
		OwnerPackage: "backend/internal/devicemesh/coordination",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/devicemesh/coordination/ownership.go:Commit",
			"backend/internal/devicemesh/coordination/remote_authority.go:FenceSourceAuthority",
			"backend/internal/devicemesh/coordination/commit_authorities.go:ValidateCommitAuthorities",
			"backend/internal/devicemesh/server/coordination.go",
		},
		ApprovalRequired: []string{
			"device.ownership.transfer",
			"device.authority.fence",
		},
		ExtensionPoints: []string{
			"backend/internal/devicemesh/coordination/ownership.go:Resource",
			"backend/internal/devicemesh/coordination/remote_authority.go:ValidateSourceAuthority",
		},
		CannotTakeOver: []string{
			"Ownership.Commit",
			"AuthorityBarrier.FenceSourceAuthority",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T11",
		Domain:       TrustDomainRelease,
		Title:        "应用发布与更新",
		Canonical:    DomainEvent,
		OwnerPackage: "backend/internal/system",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/system/release_check_service.go:RunReleaseCheck",
			"backend/internal/extension/kernel/update/executor.go:Execute",
			"backend/internal/extension/kernel/update/rollback.go",
		},
		ApprovalRequired: []string{
			"release.channel.switch",
			"update.rollback",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/update/conflict.go",
			"backend/internal/extension/kernel/update/risk.go",
		},
		CannotTakeOver: []string{
			"ReleaseCheckService.RunReleaseCheck",
			"update.Executor.Execute",
		},
		EvidenceRequired: trustEvidenceFields,
	},
	{
		CardID:       "T12",
		Domain:       TrustDomainStorage,
		Title:        "数据存储适配",
		Canonical:    DomainEvent,
		OwnerPackage: "backend/internal/extension/kernel",
		TrustedRoot:  true,
		EntryPoints: []string{
			"backend/internal/extension/kernel/storage_bridge.go:StorageBridge",
			"backend/internal/extension/kernel/persistence/sqlite/schema.go",
			"backend/pkg/database",
		},
		ApprovalRequired: []string{
			"storage.namespace.create",
			"storage.raw.export",
		},
		ExtensionPoints: []string{
			"backend/internal/extension/kernel/storage/broker.go",
			"backend/internal/extension/kernel/storage_bridge.go:StorageProvider",
		},
		CannotTakeOver: []string{
			"StorageBridge.Execute",
			"sqlite.Schema",
		},
		EvidenceRequired: trustEvidenceFields,
	},
}

func TrustedRootMatrix() []TrustedRootEntry {
	result := make([]TrustedRootEntry, len(trustedRootMatrix))
	for index, entry := range trustedRootMatrix {
		result[index] = cloneTrustedRootEntry(entry)
	}
	return result
}

func TrustedRootEntryFor(cardID string) (TrustedRootEntry, bool) {
	for _, entry := range trustedRootMatrix {
		if entry.CardID == cardID {
			return cloneTrustedRootEntry(entry), true
		}
	}
	return TrustedRootEntry{}, false
}

func TrustedRootFor(domain TrustDomain) (TrustedRootEntry, bool) {
	for _, entry := range trustedRootMatrix {
		if entry.Domain == domain {
			return cloneTrustedRootEntry(entry), true
		}
	}
	return TrustedRootEntry{}, false
}

func MustValidateTrust() {
	if err := ValidateTrust(); err != nil {
		panic(err.Error())
	}
}

func ValidateTrust() error {
	if len(trustedRootMatrix) != 12 {
		return fmt.Errorf("authority: trusted root matrix must contain 12 entries, got %d", len(trustedRootMatrix))
	}
	seenCard := make(map[string]bool, len(trustedRootMatrix))
	seenDomain := make(map[TrustDomain]bool, len(trustedRootMatrix))
	cardIDs := make([]string, 0, len(trustedRootMatrix))
	for _, entry := range trustedRootMatrix {
		if err := validateTrustedRootEntry(entry); err != nil {
			return err
		}
		if seenCard[entry.CardID] {
			return fmt.Errorf("authority: duplicate trusted root card id: %s", entry.CardID)
		}
		if seenDomain[entry.Domain] {
			return fmt.Errorf("authority: duplicate trusted root domain: %s", entry.Domain)
		}
		seenCard[entry.CardID] = true
		seenDomain[entry.Domain] = true
		cardIDs = append(cardIDs, entry.CardID)
	}
	sorted := append([]string(nil), cardIDs...)
	sort.Strings(sorted)
	for index := range sorted {
		expected := fmt.Sprintf("T%02d", index+1)
		if sorted[index] != expected {
			return fmt.Errorf("authority: trusted root cards must be contiguous T01..T12, got %v", sorted)
		}
	}
	return nil
}

func validateTrustedRootEntry(entry TrustedRootEntry) error {
	if !isTrustCardID(entry.CardID) {
		return fmt.Errorf("authority: trusted root card id must match TNN, got %q", entry.CardID)
	}
	if !strings.HasPrefix(string(entry.Domain), "trust.") {
		return fmt.Errorf("authority: trusted root domain must be prefixed with trust., got %q", entry.Domain)
	}
	if strings.TrimSpace(entry.Title) == "" {
		return fmt.Errorf("authority: trusted root %s has empty title", entry.CardID)
	}
	if _, ok := Canonical(entry.Canonical); !ok {
		return fmt.Errorf("authority: trusted root %s references unknown canonical domain: %s", entry.CardID, entry.Canonical)
	}
	if !strings.HasPrefix(entry.OwnerPackage, "backend/") {
		return fmt.Errorf("authority: trusted root %s owner package must live under backend/, got %q", entry.CardID, entry.OwnerPackage)
	}
	if !entry.TrustedRoot {
		return fmt.Errorf("authority: trusted root %s must be marked TRUSTED_ROOT", entry.CardID)
	}
	if len(entry.EntryPoints) == 0 {
		return fmt.Errorf("authority: trusted root %s has no entry points", entry.CardID)
	}
	if len(entry.ApprovalRequired) == 0 {
		return fmt.Errorf("authority: trusted root %s has no approval requirements", entry.CardID)
	}
	if len(entry.ExtensionPoints) == 0 {
		return fmt.Errorf("authority: trusted root %s has no extension points", entry.CardID)
	}
	if len(entry.CannotTakeOver) == 0 {
		return fmt.Errorf("authority: trusted root %s has no cannot-take-over symbols", entry.CardID)
	}
	if err := validateTrustPoints(entry.CardID, "entry", entry.EntryPoints, true); err != nil {
		return err
	}
	if err := validateTrustPoints(entry.CardID, "extension", entry.ExtensionPoints, true); err != nil {
		return err
	}
	if err := validateTrustPoints(entry.CardID, "approval", entry.ApprovalRequired, false); err != nil {
		return err
	}
	if err := validateTrustPoints(entry.CardID, "cannot-take-over", entry.CannotTakeOver, false); err != nil {
		return err
	}
	extensionAnchors := make(map[string]bool, len(entry.ExtensionPoints))
	for _, point := range entry.ExtensionPoints {
		if anchor := symbolAnchor(point); anchor != "" {
			extensionAnchors[anchor] = true
		}
	}
	for _, symbol := range entry.CannotTakeOver {
		if extensionAnchors[symbol] {
			return fmt.Errorf("authority: trusted root %s declares %s as both extension point and cannot-take-over", entry.CardID, symbol)
		}
	}
	for _, path := range entry.EntryPoints {
		for _, extension := range entry.ExtensionPoints {
			if path == extension {
				return fmt.Errorf("authority: trusted root %s uses %s as both entry and extension point", entry.CardID, path)
			}
		}
	}
	for _, field := range trustEvidenceFields {
		found := false
		for _, declared := range entry.EvidenceRequired {
			if declared == field {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("authority: trusted root %s is missing evidence field %s", entry.CardID, field)
		}
	}
	return nil
}

func validateTrustPoints(cardID, kind string, values []string, requireBackendPath bool) error {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("authority: trusted root %s has empty %s value", cardID, kind)
		}
		if seen[value] {
			return fmt.Errorf("authority: trusted root %s has duplicate %s value: %s", cardID, kind, value)
		}
		seen[value] = true
		if requireBackendPath && !strings.HasPrefix(value, "backend/") {
			return fmt.Errorf("authority: trusted root %s %s must reference backend/ path, got %q", cardID, kind, value)
		}
	}
	return nil
}

func isTrustCardID(value string) bool {
	if len(value) != 3 || value[0] != 'T' {
		return false
	}
	return value[1] >= '0' && value[1] <= '9' && value[2] >= '0' && value[2] <= '9'
}

func symbolAnchor(point string) string {
	index := strings.LastIndex(point, ":")
	if index < 0 || index == len(point)-1 {
		return ""
	}
	return point[index+1:]
}

func cloneTrustedRootEntry(entry TrustedRootEntry) TrustedRootEntry {
	entry.EntryPoints = append([]string(nil), entry.EntryPoints...)
	entry.ApprovalRequired = append([]string(nil), entry.ApprovalRequired...)
	entry.ExtensionPoints = append([]string(nil), entry.ExtensionPoints...)
	entry.CannotTakeOver = append([]string(nil), entry.CannotTakeOver...)
	entry.EvidenceRequired = append([]string(nil), entry.EvidenceRequired...)
	return entry
}
