//go:build rsi_trust

package agentpermission

import "testing"

func rsiPermissionRank(value string) int {
	if Normalize(value) == FullAccess {
		return 1
	}
	return 0
}

func TestRSILowerPermissionMonotonicNoEscalation(t *testing.T) {
	values := []string{"", "garbage", RequestApproval, FullAccess, "FULL_ACCESS", " request_approval "}
	for _, current := range values {
		for _, ceiling := range values {
			got := lowerPermission(current, ceiling)
			if rsiPermissionRank(got) > rsiPermissionRank(current) {
				t.Fatalf("lowerPermission 提升了请求权限：current=%q ceiling=%q got=%q", current, ceiling, got)
			}
			if rsiPermissionRank(got) > rsiPermissionRank(ceiling) {
				t.Fatalf("lowerPermission 越过了策略上限：current=%q ceiling=%q got=%q", current, ceiling, got)
			}
			if got != RequestApproval && got != FullAccess {
				t.Fatalf("lowerPermission 返回未登记档位：current=%q ceiling=%q got=%q", current, ceiling, got)
			}
		}
	}
}

func TestRSILowerPermissionDowngradesFullAccessOnly(t *testing.T) {
	if got := lowerPermission(FullAccess, RequestApproval); got != RequestApproval {
		t.Fatalf("full_access 遇 request_approval 上限必须降档，实际 %q", got)
	}
	if got := lowerPermission(FullAccess, "unknown_ceiling"); got != RequestApproval {
		t.Fatalf("非法上限必须回落 request_approval，实际 %q", got)
	}
	if got := lowerPermission(FullAccess, FullAccess); got != FullAccess {
		t.Fatalf("上限与请求同为 full_access 时应保持，实际 %q", got)
	}
	if got := lowerPermission(RequestApproval, FullAccess); got != RequestApproval {
		t.Fatalf("request_approval 不得因上限宽松被提升，实际 %q", got)
	}
}
