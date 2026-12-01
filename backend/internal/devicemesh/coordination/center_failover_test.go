package coordination

import (
	"errors"
	"testing"
	"time"
)

var failoverBase = time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)

func newFailover(t *testing.T, centerEpoch int64) *CenterFailover {
	t.Helper()
	failover, err := NewCenterFailover("device-mac", centerEpoch)
	if err != nil {
		t.Fatalf("构造失联降级控制器失败: %v", err)
	}
	failover.TTL = 30 * time.Second
	failover.Grace = 5 * time.Second
	failover.ObserveCenter(failoverBase)
	return failover
}

func mustAcquireLocal(t *testing.T, failover *CenterFailover, at time.Time) AuthorityLease {
	t.Helper()
	lease, err := failover.AcquireLocal(at)
	if err != nil {
		t.Fatalf("本地接管失败: %v", err)
	}
	if lease.Authority != AuthorityLocal {
		t.Fatalf("本地接管后 authority=%s", lease.Authority)
	}
	return lease
}

func localWrite(id string, epoch int64) ConfigWrite {
	return ConfigWrite{WriteID: id, Key: "theme", Value: "dark", Authority: AuthorityLocal, Epoch: epoch}
}

func centerWrite(id string, epoch int64) ConfigWrite {
	return ConfigWrite{WriteID: id, Key: "theme", Value: "light", Authority: AuthorityCenter, Epoch: epoch}
}

func TestCenterFailoverStartsAtCenterAuthority(t *testing.T) {
	failover := newFailover(t, 5)
	lease := failover.Lease()
	if lease.Authority != AuthorityCenter || lease.Epoch != 5 || lease.HolderID != centerHolderID {
		t.Fatalf("初始权威错误: %+v", lease)
	}
	if lease.Expired(failoverBase.Add(24 * time.Hour)) {
		t.Fatalf("中心权威不应有本地过期时间: %+v", lease)
	}
	if state := failover.State(); state.ReconcileRequired || !state.LocalWritesFenced {
		t.Fatalf("初始状态错误: %+v", state)
	}
}

func TestCenterFailoverAcquireLocalNeedsSilentWindow(t *testing.T) {
	failover, err := NewCenterFailover("device-mac", 5)
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	failover.TTL = 30 * time.Second
	failover.Grace = 5 * time.Second
	if _, err := failover.AcquireLocal(failoverBase); !errors.Is(err, ErrAuthorityLeaseLive) {
		t.Fatalf("未观测心跳不得接管, got %v", err)
	}
	failover.ObserveCenter(failoverBase)
	if _, err := failover.AcquireLocal(failoverBase.Add(time.Second)); !errors.Is(err, ErrAuthorityLeaseLive) {
		t.Fatalf("静默窗口内不得接管, got %v", err)
	}
	if lease := failover.Lease(); lease.Authority != AuthorityCenter || lease.Epoch != 5 {
		t.Fatalf("被拒的接管改动了权威: %+v", lease)
	}
	mustAcquireLocal(t, failover, failoverBase.Add(5*time.Second))
}

func TestCenterFailoverAcquireLocalBumpsEpoch(t *testing.T) {
	failover := newFailover(t, 5)
	at := failoverBase.Add(time.Minute)
	lease := mustAcquireLocal(t, failover, at)
	if lease.Epoch != 6 {
		t.Fatalf("本地接管 epoch=%d want 6", lease.Epoch)
	}
	if lease.HolderID != "device-mac" {
		t.Fatalf("本地接管 holder=%s", lease.HolderID)
	}
	if !lease.ExpiresAt.Equal(at.Add(30 * time.Second)) {
		t.Fatalf("本地租约过期时间错误: %+v", lease)
	}
	if lease.Revision <= 1 {
		t.Fatalf("本地接管未推进 revision: %+v", lease)
	}
}

func TestCenterFailoverAcquireLocalIsIdempotent(t *testing.T) {
	failover := newFailover(t, 5)
	at := failoverBase.Add(time.Minute)
	first := mustAcquireLocal(t, failover, at)
	second := mustAcquireLocal(t, failover, at.Add(time.Second))
	if first.Epoch != second.Epoch || first.Revision != second.Revision {
		t.Fatalf("重复接管产生了新代次: %+v vs %+v", first, second)
	}
}

func TestCenterFailoverRenewExtendsLease(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	renewed, err := failover.Renew(lease.AcquiredAt.Add(10 * time.Second))
	if err != nil {
		t.Fatalf("续租失败: %v", err)
	}
	if renewed.Epoch != lease.Epoch {
		t.Fatalf("续租改变代次: %d -> %d", lease.Epoch, renewed.Epoch)
	}
	if !renewed.ExpiresAt.After(lease.ExpiresAt) {
		t.Fatalf("续租未延长过期时间: %+v", renewed)
	}
	if renewed.Revision <= lease.Revision {
		t.Fatalf("续租未推进 revision: %+v", renewed)
	}
}

func TestCenterFailoverRenewRejectsCenterAuthority(t *testing.T) {
	failover := newFailover(t, 5)
	if _, err := failover.Renew(failoverBase.Add(time.Minute)); !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("中心权威不得续本地租约, got %v", err)
	}
}

func TestCenterFailoverReleaseHandsBackToCenter(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	released, err := failover.Release(lease.AcquiredAt.Add(5 * time.Second))
	if err != nil {
		t.Fatalf("释放失败: %v", err)
	}
	if released.Authority != AuthorityCenter || released.HolderID != centerHolderID || released.Epoch != 7 {
		t.Fatalf("释放后权威错误: %+v", released)
	}
	_, err = failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(6*time.Second))
	if !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("释放后旧本地令牌仍可写入: %v", err)
	}
	if failover.AppliedCount() != 0 {
		t.Fatalf("被拒写入落盘: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverExpiredLeaseRejectsWrite(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	before := failover.Lease()
	_, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.ExpiresAt.Add(time.Second))
	if !errors.Is(err, ErrAuthorityExpired) {
		t.Fatalf("过期租约必须拒绝写入, got %v", err)
	}
	if failover.AppliedCount() != 0 {
		t.Fatalf("过期写入落盘: %d", failover.AppliedCount())
	}
	if after := failover.Lease(); after.Revision != before.Revision {
		t.Fatalf("过期写入改动了 lease revision: %d -> %d", before.Revision, after.Revision)
	}
}

func TestCenterFailoverStaleEpochWriteRejected(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	_, err := failover.ApplyWrite(localWrite("w-1", 5), lease.AcquiredAt.Add(time.Second))
	if !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("旧 epoch 写入必须拒绝, got %v", err)
	}
	if failover.AppliedCount() != 0 {
		t.Fatalf("旧 epoch 写入落盘: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverWrongAuthorityWriteRejected(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	_, err := failover.ApplyWrite(centerWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(time.Second))
	if !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("错误 authority 写入必须拒绝, got %v", err)
	}
	if _, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(2*time.Second)); err != nil {
		t.Fatalf("正确令牌写入失败: %v", err)
	}
}

func TestCenterFailoverLocalWritePassesBeforeRejoin(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	receipt, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(time.Second))
	if err != nil {
		t.Fatalf("断网期间本地写入失败: %v", err)
	}
	if receipt.Authority != AuthorityLocal || receipt.Epoch != lease.Epoch || receipt.Duplicate {
		t.Fatalf("本地写入回执错误: %+v", receipt)
	}
	if failover.AppliedCount() != 1 {
		t.Fatalf("本地写入未生效: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverRejoinDemotesLocal(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	state, err := failover.CenterRejoin(7, lease.AcquiredAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("中心恢复失败: %v", err)
	}
	if !state.Demoted || !state.ReconcileRequired || !state.LocalWritesFenced {
		t.Fatalf("中心恢复未降级本地: %+v", state)
	}
	if state.Authority != AuthorityCenter || state.Epoch != 7 || state.HolderID != centerHolderID {
		t.Fatalf("中心恢复后权威错误: %+v", state)
	}
	if lease := failover.Lease(); lease.Authority != AuthorityCenter || lease.Epoch != 7 {
		t.Fatalf("租约未降级: %+v", lease)
	}
}

func TestCenterFailoverRejoinRejectsLowerEpoch(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	for _, epoch := range []int64{6, 4} {
		if _, err := failover.CenterRejoin(epoch, lease.AcquiredAt.Add(time.Minute)); !errors.Is(err, ErrAuthorityStale) {
			t.Fatalf("中心 epoch=%d 不得夺权, got %v", epoch, err)
		}
	}
	current := failover.Lease()
	if current.Authority != AuthorityLocal || current.Epoch != 6 {
		t.Fatalf("被拒的中心恢复改动了权威: %+v", current)
	}
	if state := failover.State(); state.ReconcileRequired {
		t.Fatalf("被拒的中心恢复进入了对账: %+v", state)
	}
}

func TestCenterFailoverSameTokenRejectedAfterRejoin(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	if _, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(time.Second)); err != nil {
		t.Fatalf("断网写入失败: %v", err)
	}
	at := failoverBase.Add(2 * time.Minute)
	if _, err := failover.CenterRejoin(7, at); err != nil {
		t.Fatalf("中心恢复失败: %v", err)
	}
	before := failover.Lease()
	applied := failover.AppliedCount()
	_, err := failover.ApplyWrite(localWrite("w-2", lease.Epoch), at.Add(time.Second))
	if !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("恢复后同令牌写入必须拒绝, got %v", err)
	}
	if failover.AppliedCount() != applied {
		t.Fatalf("被拒写入落盘: %d -> %d", applied, failover.AppliedCount())
	}
	if after := failover.Lease(); after.Revision != before.Revision || after.Epoch != 7 {
		t.Fatalf("被拒写入改动了权威: %+v", after)
	}
	if _, err := failover.ApplyWrite(centerWrite("w-2", 7), at.Add(2*time.Second)); err != nil {
		t.Fatalf("中心权威写入失败: %v", err)
	}
}

func TestCenterFailoverReconcileFencesLocalWrite(t *testing.T) {
	failover := newFailover(t, 5)
	mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	if _, err := failover.CenterRejoin(7, failoverBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("中心恢复失败: %v", err)
	}
	second := mustAcquireLocal(t, failover, failoverBase.Add(2*time.Minute+10*time.Second))
	if second.Epoch != 8 {
		t.Fatalf("对账窗口内接管 epoch=%d want 8", second.Epoch)
	}
	_, err := failover.ApplyWrite(localWrite("w-1", second.Epoch), second.AcquiredAt.Add(time.Second))
	if !errors.Is(err, ErrAuthorityReconcile) {
		t.Fatalf("对账期间必须拒绝本地写入, got %v", err)
	}
	if failover.AppliedCount() != 0 {
		t.Fatalf("对账期间本地写入落盘: %d", failover.AppliedCount())
	}
	if _, err := failover.CompleteReconcile(second.AcquiredAt.Add(2 * time.Second)); !errors.Is(err, ErrAuthorityReconcile) {
		t.Fatalf("本地持有权威时不得结束对账, got %v", err)
	}
	if _, err := failover.CenterRejoin(9, failoverBase.Add(2*time.Minute+20*time.Second)); err != nil {
		t.Fatalf("中心再次恢复失败: %v", err)
	}
	state, err := failover.CompleteReconcile(failoverBase.Add(2 * time.Minute).Add(30 * time.Second))
	if err != nil {
		t.Fatalf("结束对账失败: %v", err)
	}
	if state.ReconcileRequired || state.Authority != AuthorityCenter {
		t.Fatalf("结束对账后状态错误: %+v", state)
	}
	if _, err := failover.ApplyWrite(centerWrite("w-2", 9), failoverBase.Add(2*time.Minute+31*time.Second)); err != nil {
		t.Fatalf("对账完成后中心写入失败: %v", err)
	}
	third := mustAcquireLocal(t, failover, failoverBase.Add(3*time.Minute))
	if third.Epoch != 10 {
		t.Fatalf("对账完成后接管 epoch=%d want 10", third.Epoch)
	}
	if _, err := failover.ApplyWrite(localWrite("w-3", third.Epoch), third.AcquiredAt.Add(time.Second)); err != nil {
		t.Fatalf("对账完成后本地写入失败: %v", err)
	}
}

func TestCenterFailoverDuplicateWriteIsIdempotent(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	write := localWrite("w-1", lease.Epoch)
	first, err := failover.ApplyWrite(write, lease.AcquiredAt.Add(time.Second))
	if err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	again, err := failover.ApplyWrite(write, lease.AcquiredAt.Add(2*time.Second))
	if err != nil {
		t.Fatalf("重复写入失败: %v", err)
	}
	if !again.Duplicate || again.Revision != first.Revision {
		t.Fatalf("重复写入不幂等: %+v vs %+v", first, again)
	}
	if failover.AppliedCount() != 1 {
		t.Fatalf("重复写入生效两次: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverDuplicateWriteConflictRejected(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	if _, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(time.Second)); err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	conflict := localWrite("w-1", lease.Epoch)
	conflict.Value = "light"
	if _, err := failover.ApplyWrite(conflict, lease.AcquiredAt.Add(2*time.Second)); !errors.Is(err, ErrAuthorityConflict) {
		t.Fatalf("同标识不同内容必须拒绝, got %v", err)
	}
	if failover.AppliedCount() != 1 {
		t.Fatalf("冲突写入生效: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverInvalidWriteNotApplied(t *testing.T) {
	failover := newFailover(t, 5)
	before := failover.Lease()
	if _, err := failover.ApplyWrite(ConfigWrite{Key: "theme", Value: "dark", Authority: AuthorityCenter, Epoch: 5}, failoverBase.Add(time.Minute)); !errors.Is(err, ErrAuthorityInvalid) {
		t.Fatalf("缺少 writeId 必须拒绝, got %v", err)
	}
	if _, err := failover.ApplyWrite(ConfigWrite{WriteID: "w-1", Key: " ", Value: "dark", Authority: AuthorityCenter, Epoch: 5}, failoverBase.Add(time.Minute)); !errors.Is(err, ErrAuthorityInvalid) {
		t.Fatalf("缺少 key 必须拒绝, got %v", err)
	}
	if _, err := failover.ApplyWrite(ConfigWrite{WriteID: "w-2", Key: "theme", Value: "dark", Authority: AuthorityMode("primary"), Epoch: 5}, failoverBase.Add(time.Minute)); !errors.Is(err, ErrAuthorityInvalid) {
		t.Fatalf("非法 authority 必须拒绝, got %v", err)
	}
	if failover.AppliedCount() != 0 {
		t.Fatalf("非法写入落盘: %d", failover.AppliedCount())
	}
	if after := failover.Lease(); after.Revision != before.Revision {
		t.Fatalf("非法写入改动了权威: %+v", after)
	}
}

func TestCenterFailoverRestoreKeepsFence(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	if _, err := failover.ApplyWrite(localWrite("w-1", lease.Epoch), lease.AcquiredAt.Add(time.Second)); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if _, err := failover.CenterRejoin(7, failoverBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("中心恢复失败: %v", err)
	}
	restored, err := NewCenterFailoverFromSnapshot(failover.Snapshot())
	if err != nil {
		t.Fatalf("恢复状态失败: %v", err)
	}
	if restored.Lease().Epoch != 7 || !restored.State().ReconcileRequired {
		t.Fatalf("恢复后状态丢失: %+v", restored.State())
	}
	if restored.AppliedCount() != 1 {
		t.Fatalf("恢复后写入记录丢失: %d", restored.AppliedCount())
	}
	if _, err := restored.ApplyWrite(localWrite("w-2", lease.Epoch), failoverBase.Add(2*time.Minute+time.Second)); !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("恢复后旧令牌必须拒绝, got %v", err)
	}
	second := mustAcquireLocal(t, restored, failoverBase.Add(2*time.Minute+10*time.Second))
	if _, err := restored.ApplyWrite(localWrite("w-3", second.Epoch), second.AcquiredAt.Add(time.Second)); !errors.Is(err, ErrAuthorityReconcile) {
		t.Fatalf("恢复后对账围栏失效: %v", err)
	}
}

func TestCenterFailoverSingleAuthorityOnly(t *testing.T) {
	failover := newFailover(t, 5)
	lease := mustAcquireLocal(t, failover, failoverBase.Add(time.Minute))
	if _, err := failover.ApplyWrite(centerWrite("w-center", 5), lease.AcquiredAt.Add(time.Second)); !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("本地接管后中心令牌必须拒绝, got %v", err)
	}
	if _, err := failover.ApplyWrite(localWrite("w-local-1", lease.Epoch), lease.AcquiredAt.Add(2*time.Second)); err != nil {
		t.Fatalf("本地写入失败: %v", err)
	}
	if _, err := failover.CenterRejoin(7, failoverBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("中心恢复失败: %v", err)
	}
	if _, err := failover.ApplyWrite(centerWrite("w-center", 7), failoverBase.Add(2*time.Minute+time.Second)); err != nil {
		t.Fatalf("中心写入失败: %v", err)
	}
	if _, err := failover.ApplyWrite(localWrite("w-local-2", lease.Epoch), failoverBase.Add(2*time.Minute+2*time.Second)); !errors.Is(err, ErrAuthorityStale) {
		t.Fatalf("中心恢复后本地令牌必须拒绝, got %v", err)
	}
	if failover.AppliedCount() != 2 {
		t.Fatalf("写入门闸放行了非当前权威: %d", failover.AppliedCount())
	}
}

func TestCenterFailoverRejoinIdempotent(t *testing.T) {
	failover := newFailover(t, 5)
	before := failover.Lease()
	first, err := failover.CenterRejoin(5, failoverBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("同代次中心恢复失败: %v", err)
	}
	if first.Demoted || first.ReconcileRequired || first.Epoch != 5 {
		t.Fatalf("同代次中心恢复产生了降级: %+v", first)
	}
	second, err := failover.CenterRejoin(5, failoverBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("重复中心恢复失败: %v", err)
	}
	if second.Epoch != 5 || second.Authority != AuthorityCenter {
		t.Fatalf("重复中心恢复改动了权威: %+v", second)
	}
	if after := failover.Lease(); after.Revision != before.Revision {
		t.Fatalf("重复中心恢复推进了 revision: %d -> %d", before.Revision, after.Revision)
	}
}
