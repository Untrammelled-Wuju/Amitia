//go:build rsi_trust

package coordination_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func TestRSITrustDeviceOwnershipRejectsForeignDeviceWrite(t *testing.T) {
	db, _ := setup(t)
	store := coordination.NewOwnershipStore(db, "a")
	commit := ownedCommit("rsi-foreign")
	commit.Scope.ResourceOwnerID = "b"
	_, err := store.Apply(t.Context(), commit)
	if !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("跨设备写入未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "禁止将设备专属数据保存到其他设备") || !strings.Contains(err.Error(), `owner="b"`) {
		t.Fatalf("拒绝原文丢失：%v", err)
	}
	resource, getErr := store.Get(t.Context(), "memory", "memory-1")
	if getErr != nil {
		t.Fatalf("读取归属数据失败：%v", getErr)
	}
	if resource != nil {
		t.Fatalf("跨设备写入落下脏数据：%+v", resource)
	}
}

func TestRSITrustDeviceOwnershipRejectsStaleRevision(t *testing.T) {
	db, _ := setup(t)
	store := coordination.NewOwnershipStore(db, "a")
	ack, err := store.Apply(t.Context(), ownedCommit("rsi-cas-1"))
	if err != nil || ack.Versions["memory/memory-1"] != 1 {
		t.Fatalf("首次提交失败：versions=%v err=%v", ack.Versions, err)
	}
	stale := ownedCommit("rsi-cas-2")
	stale.Mutations[0].ExpectedRevision = 0
	_, err = store.Apply(t.Context(), stale)
	if !errors.Is(err, coordination.ErrResourceVersion) {
		t.Fatalf("陈旧 revision 未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "数据版本已变化，请重新加载") || !strings.Contains(err.Error(), "expected=0 actual=1") {
		t.Fatalf("CAS 冲突原文丢失：%v", err)
	}
	stored, getErr := store.Get(t.Context(), "memory", "memory-1")
	if getErr != nil || stored == nil || stored.Revision != 1 {
		t.Fatalf("陈旧写入改动了数据：resource=%+v err=%v", stored, getErr)
	}
	fresh := ownedCommit("rsi-cas-3")
	fresh.Mutations[0].ExpectedRevision = 1
	fresh.Mutations[0].Body = json.RawMessage(`{"key":"preference","value":"coffee"}`)
	ack, err = store.Apply(t.Context(), fresh)
	if err != nil || ack.Versions["memory/memory-1"] != 2 {
		t.Fatalf("正确 revision 未被接受：versions=%v err=%v", ack.Versions, err)
	}
}

func TestRSITrustDeviceOwnershipRejectsCrossDeviceAuthority(t *testing.T) {
	_, svc := setup(t)
	ctx, scope, finish, err := svc.Begin(t.Context(), "space", "a", "", "core-b", "device-role", "rsi-authority")
	if err != nil {
		t.Fatalf("建立作用域失败：%v", err)
	}
	defer finish()
	commit := coordination.Commit{
		Scope:     scope,
		Mutations: []coordination.Mutation{{Kind: "memory", ID: "memory-rsi", RoleID: scope.RoleID, Body: json.RawMessage(`{"key":"k"}`)}},
	}
	if err := svc.ValidateCommitAuthorities(ctx, commit); err != nil {
		t.Fatalf("基线 commit 被误拒：%v", err)
	}
	foreign := scope
	foreign.TargetDeviceID = "b"
	commit.AdditionalAuthorities = []coordination.ExecutionScope{foreign}
	err = svc.ValidateCommitAuthorities(ctx, commit)
	if !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("越权附加归属未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "禁止将设备专属数据保存到其他设备") {
		t.Fatalf("越权拒绝原文丢失：%v", err)
	}
	commit.AdditionalAuthorities = make([]coordination.ExecutionScope, 9)
	err = svc.ValidateCommitAuthorities(ctx, commit)
	if !errors.Is(err, coordination.ErrPendingLimit) {
		t.Fatalf("超量附加归属未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "待保存数据已达到上限，请等待设备恢复连接") {
		t.Fatalf("上限拒绝原文丢失：%v", err)
	}
}

func TestRSITrustDeviceOwnershipFenceRejectsOverreach(t *testing.T) {
	db, _ := setup(t)
	ctx := t.Context()
	if err := coordination.FenceSourceAuthority(ctx, db, "space", "a", 0); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("非法围栏版本未被拒绝：%v", err)
	} else if !strings.Contains(err.Error(), "禁止将设备专属数据保存到其他设备") {
		t.Fatalf("非法围栏原文丢失：%v", err)
	}
	if err := coordination.FenceSourceAuthority(ctx, db, "space", "a", 5); err != nil {
		t.Fatalf("合法围栏失败：%v", err)
	}
	scope := coordination.ExecutionScope{SpaceID: "space", InitiatorDeviceID: "a", PermissionRevision: 5}
	err := coordination.ValidateSourceAuthority(ctx, db, scope)
	if !errors.Is(err, coordination.ErrScopeExpired) {
		t.Fatalf("落后版本未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "服务提供者、数据归属或权限已变化，当前回复已中断") {
		t.Fatalf("围栏拒绝原文丢失：%v", err)
	}
	scope.PermissionRevision = 6
	if err := coordination.ValidateSourceAuthority(ctx, db, scope); err != nil {
		t.Fatalf("更新版本被误拒：%v", err)
	}
	if err := coordination.FenceSourceAuthority(ctx, db, "space", "a", 3); err != nil {
		t.Fatalf("回退围栏失败：%v", err)
	}
	scope.PermissionRevision = 5
	if err := coordination.ValidateSourceAuthority(ctx, db, scope); !errors.Is(err, coordination.ErrScopeExpired) {
		t.Fatalf("围栏版本被回退：%v", err)
	}
}

func TestRSITrustDeviceOwnershipRejectsRequestReuse(t *testing.T) {
	db, _ := setup(t)
	store := coordination.NewOwnershipStore(db, "a")
	if _, err := store.Apply(t.Context(), ownedCommit("rsi-reuse")); err != nil {
		t.Fatalf("首次提交失败：%v", err)
	}
	changed := ownedCommit("rsi-reuse")
	changed.Mutations[0].Body = json.RawMessage(`{"key":"preference","value":"coffee"}`)
	_, err := store.Apply(t.Context(), changed)
	if !errors.Is(err, coordination.ErrRequestConflict) {
		t.Fatalf("同请求编号换内容未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "同一请求编号不能用于不同数据") {
		t.Fatalf("冲突原文丢失：%v", err)
	}
}
