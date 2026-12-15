package auth

const (
	PermSystemAdmin             = "system.admin"
	PermWorkbenchBrowserControl = "workbench.browser.control"
	PermMaintenanceRead         = "system.maintenance.read"
	PermBackupCreate            = "system.backup.create"
	PermExportCreate            = "system.export.create"
	PermSecurityAuditRead       = "security.audit.read"
	PermDoctorRun               = "doctor.run"
	PermDoctorRepair            = "doctor.repair"
	SystemShutdown              = "system.shutdown"
)

func StandardPermissions() []string {
	return []string{}
}

func OwnerDevicePermissions() []string {
	return []string{
		PermSystemAdmin,
		PermWorkbenchBrowserControl,
		PermMaintenanceRead,
		PermBackupCreate,
		PermExportCreate,
		PermSecurityAuditRead,
		PermDoctorRun,
		PermDoctorRepair,
		SystemShutdown,
	}
}

func SystemWorkerPermissions() []string {
	return []string{}
}

func RepairPermissions() []string {
	return []string{PermDoctorRun, PermDoctorRepair}
}
