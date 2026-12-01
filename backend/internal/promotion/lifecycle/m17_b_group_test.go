//go:build rsi_promote

package lifecycle

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/u-ai/backend/internal/promotion/core"
)

func championOf(id, version, digest, generation string) core.Champion {
	return core.Champion{ID: id, Version: version, Digest: digest, Generation: generation}
}

func seedChampionTable(t *testing.T) *ChampionTable {
	t.Helper()
	table := NewChampionTable()
	seeds := []core.Champion{
		championOf("champ-a", "1.0.0", "dg-a", "g1"),
		championOf("champ-b", "2.3.1", "dg-b", "g2"),
		championOf("champ-c", "0.9.0", "dg-c", "g3"),
	}
	for index, champion := range seeds {
		if err := table.CommitChampion(uint64(index), champion); err != nil {
			t.Fatalf("预置 champion 失败: %v", err)
		}
	}
	return table
}

func observation(success bool) core.Observation {
	return core.Observation{ScopeKey: "scope-1", Variant: core.VariantCandidate, Success: success}
}

func crasheObservation() core.Observation {
	return core.Observation{ScopeKey: "scope-1", Variant: core.VariantCandidate, Success: false, Crashed: true}
}

func TestM17BS03CompareVersionDegraded(t *testing.T) {
	current := championOf("champ-a", "1.0.0", "dg-a", "g1")
	next := current
	next.Version = "1.0.1"
	delta, err := CompareChampion(current, next)
	if err != nil {
		t.Fatalf("合法比对被拒绝: %v", err)
	}
	if !delta.VersionChanged || delta.DigestChanged || delta.GenerationChanged {
		t.Fatalf("版本维度标记错误: %+v", delta)
	}
	if !delta.Degraded || delta.Equal {
		t.Fatalf("版本变化必须判降级: %+v", delta)
	}
	if !reflect.DeepEqual(delta.Dimensions, []string{DimensionVersion}) {
		t.Fatalf("降级维度应为 version: %v", delta.Dimensions)
	}
}

func TestM17BS03CompareDigestDegraded(t *testing.T) {
	current := championOf("champ-a", "1.0.0", "dg-a", "g1")
	next := current
	next.Digest = "dg-a2"
	delta, err := CompareChampion(current, next)
	if err != nil {
		t.Fatalf("合法比对被拒绝: %v", err)
	}
	if !delta.DigestChanged || delta.VersionChanged || delta.GenerationChanged {
		t.Fatalf("摘要维度标记错误: %+v", delta)
	}
	if !delta.Degraded {
		t.Fatalf("摘要变化必须判降级: %+v", delta)
	}
	if !reflect.DeepEqual(delta.Dimensions, []string{DimensionDigest}) {
		t.Fatalf("降级维度应为 digest: %v", delta.Dimensions)
	}
}

func TestM17BS03CompareGenerationDegraded(t *testing.T) {
	current := championOf("champ-a", "1.0.0", "dg-a", "g1")
	next := current
	next.Generation = "g2"
	delta, err := CompareChampion(current, next)
	if err != nil {
		t.Fatalf("合法比对被拒绝: %v", err)
	}
	if !delta.GenerationChanged || delta.VersionChanged || delta.DigestChanged {
		t.Fatalf("代维度标记错误: %+v", delta)
	}
	if !delta.Degraded {
		t.Fatalf("代变化必须判降级: %+v", delta)
	}
	if !reflect.DeepEqual(delta.Dimensions, []string{DimensionGeneration}) {
		t.Fatalf("降级维度应为 generation: %v", delta.Dimensions)
	}
	all := current
	all.Version = "1.0.1"
	all.Digest = "dg-a2"
	all.Generation = "g2"
	triple, err := CompareChampion(current, all)
	if err != nil {
		t.Fatalf("三重变化比对被拒绝: %v", err)
	}
	if !triple.Degraded || len(triple.Dimensions) != 3 {
		t.Fatalf("三重变化必须全部标记: %+v", triple)
	}
}

func TestM17BS03CompareStableNoDegrade(t *testing.T) {
	current := championOf("champ-a", "1.0.0", "dg-a", "g1")
	delta, err := CompareChampion(current, current)
	if err != nil {
		t.Fatalf("相同 champion 比对被拒绝: %v", err)
	}
	if delta.Degraded || !delta.Equal || delta.IdentityChanged || delta.Initial {
		t.Fatalf("相同 champion 不得判降级: %+v", delta)
	}
	initial, err := CompareChampion(core.Champion{}, current)
	if err != nil {
		t.Fatalf("首次装配比对被拒绝: %v", err)
	}
	if !initial.Initial || initial.Degraded || initial.Equal {
		t.Fatalf("首次装配必须是装入而非降级: %+v", initial)
	}
	moved := current
	moved.ID = "champ-z"
	changed, err := CompareChampion(current, moved)
	if err != nil {
		t.Fatalf("换标比对被拒绝: %v", err)
	}
	if !changed.IdentityChanged || changed.Equal {
		t.Fatalf("换标必须标记身份变化: %+v", changed)
	}
	if _, err := CompareChampion(core.Champion{}, core.Champion{}); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("非法 champion 必须被拒绝: %v", err)
	}
}

func TestM17BS03CommitCasConflictUntouched(t *testing.T) {
	table := seedChampionTable(t)
	before := table.Snapshot()
	conflict := championOf("champ-d", "3.0.0", "dg-d", "g4")
	err := table.CommitChampion(1, conflict)
	if !errors.Is(err, core.ErrPromotionConflict) {
		t.Fatalf("revision 落后必须报冲突: %v", err)
	}
	after := table.Snapshot()
	if after.Revision != before.Revision || after.Digest != before.Digest {
		t.Fatalf("冲突不得改动表: before=%d/%s after=%d/%s", before.Revision, before.Digest, after.Revision, after.Digest)
	}
	if _, ok := table.Lookup("champ-d"); ok {
		t.Fatalf("冲突不得写入条目")
	}
	if err := table.CommitChampion(3, conflict); err != nil {
		t.Fatalf("匹配 revision 的提交失败: %v", err)
	}
	if table.CurrentRevision() != 4 || table.Size() != 4 {
		t.Fatalf("成功提交后 revision=%d size=%d", table.CurrentRevision(), table.Size())
	}
	if err := table.CommitChampion(4, core.Champion{ID: "champ-e"}); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("非法 champion 提交必须被拒绝: %v", err)
	}
	var nilTable *ChampionTable
	if err := nilTable.CommitChampion(0, conflict); !errors.Is(err, ErrLifecycleChampion) {
		t.Fatalf("空表提交必须被拒绝: %v", err)
	}
}

func TestM17BS03SnapshotDigestStable(t *testing.T) {
	forward := NewChampionTable()
	backward := NewChampionTable()
	seeds := []core.Champion{
		championOf("champ-a", "1.0.0", "dg-a", "g1"),
		championOf("champ-b", "2.3.1", "dg-b", "g2"),
		championOf("champ-c", "0.9.0", "dg-c", "g3"),
	}
	for index, champion := range seeds {
		if err := forward.CommitChampion(uint64(index), champion); err != nil {
			t.Fatalf("顺序写入失败: %v", err)
		}
	}
	reverse := []core.Champion{seeds[2], seeds[1], seeds[0]}
	for index, champion := range reverse {
		if err := backward.CommitChampion(uint64(index), champion); err != nil {
			t.Fatalf("逆序写入失败: %v", err)
		}
	}
	first := forward.Snapshot()
	second := forward.Snapshot()
	if first.Digest != second.Digest {
		t.Fatalf("同表快照摘要必须稳定: %s != %s", first.Digest, second.Digest)
	}
	if first.Digest != backward.Snapshot().Digest {
		t.Fatalf("写入顺序不得影响快照摘要")
	}
	if !strings.HasPrefix(first.Digest, core.PrefixSnapshot) {
		t.Fatalf("快照摘要缺少前缀 %s: %s", core.PrefixSnapshot, first.Digest)
	}
	keys := make([]string, 0, len(first.Entries))
	for _, entry := range first.Entries {
		keys = append(keys, entry.Key)
	}
	if !reflect.DeepEqual(keys, []string{"champ-a", "champ-b", "champ-c"}) {
		t.Fatalf("快照条目必须按键排序: %v", keys)
	}
	first.Entries[0].Champion.Version = "9.9.9"
	if forward.Digest() == ChampionSnapshotDigest(first.Revision, first.Entries) {
		t.Fatalf("快照必须是副本，不得共享底层条目")
	}
}

func TestM17BS03RestoreRoundtrip(t *testing.T) {
	table := seedChampionTable(t)
	snapshot := table.Snapshot()
	restored := NewChampionTable()
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("快照恢复失败: %v", err)
	}
	if restored.CurrentRevision() != snapshot.Revision {
		t.Fatalf("恢复后 revision=%d 期望=%d", restored.CurrentRevision(), snapshot.Revision)
	}
	if restored.Digest() != snapshot.Digest {
		t.Fatalf("恢复后摘要=%s 期望=%s", restored.Digest(), snapshot.Digest)
	}
	if restored.Size() != table.Size() {
		t.Fatalf("恢复后条目数=%d 期望=%d", restored.Size(), table.Size())
	}
	for _, entry := range snapshot.Entries {
		champion, ok := restored.Lookup(entry.Key)
		if !ok {
			t.Fatalf("恢复后缺少条目 %s", entry.Key)
		}
		if !reflect.DeepEqual(champion, entry.Champion) {
			t.Fatalf("恢复后字段不一致 %s: %+v != %+v", entry.Key, champion, entry.Champion)
		}
	}
	restoredSnap := restored.Snapshot()
	if !reflect.DeepEqual(restoredSnap.Entries, snapshot.Entries) {
		t.Fatalf("恢复后快照条目不一致: %+v != %+v", restoredSnap.Entries, snapshot.Entries)
	}
	dirty := seedChampionTable(t)
	if err := dirty.CommitChampion(3, championOf("champ-z", "5.0.0", "dg-z", "g9")); err != nil {
		t.Fatalf("脏表写入失败: %v", err)
	}
	if err := dirty.Restore(snapshot); err != nil {
		t.Fatalf("回滚恢复失败: %v", err)
	}
	if dirty.CurrentRevision() != snapshot.Revision || dirty.Digest() != snapshot.Digest {
		t.Fatalf("回滚后表未回到快照: revision=%d digest=%s", dirty.CurrentRevision(), dirty.Digest())
	}
	if _, ok := dirty.Lookup("champ-z"); ok {
		t.Fatalf("回滚必须丢弃快照之后的条目")
	}
}

func TestM17BS03SnapshotMissingRejected(t *testing.T) {
	table := seedChampionTable(t)
	if err := NewChampionTable().Restore(ChampionSnapshot{}); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("空快照必须报错: %v", err)
	}
	snapshot := table.Snapshot()
	tampered := snapshot
	tampered.Digest = core.PrefixSnapshot + "0000000000000000000000000000dead"
	if err := NewChampionTable().Restore(tampered); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("摘要被篡改必须报错: %v", err)
	}
	shifted := snapshot
	shifted.Revision = snapshot.Revision + 7
	if err := NewChampionTable().Restore(shifted); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("revision 被篡改必须报错: %v", err)
	}
	mismatched := snapshot
	mismatched.Entries = append([]ChampionEntry(nil), snapshot.Entries...)
	mismatched.Entries[0].Key = "champ-x"
	if err := NewChampionTable().Restore(mismatched); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("键与标识不一致必须报错: %v", err)
	}
	emptyEntry := snapshot
	emptyEntry.Entries = append([]ChampionEntry(nil), snapshot.Entries...)
	emptyEntry.Entries[1].Champion = core.Champion{ID: emptyEntry.Entries[1].Key}
	if err := NewChampionTable().Restore(emptyEntry); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("条目非法必须报错: %v", err)
	}
	if err := table.Restore(ChampionSnapshot{Digest: snapshot.Digest}); !errors.Is(err, core.ErrPromotionSnapshot) {
		t.Fatalf("缺少条目必须报错: %v", err)
	}
	var nilTable *ChampionTable
	if err := nilTable.Restore(snapshot); !errors.Is(err, ErrLifecycleChampion) {
		t.Fatalf("空表恢复必须报错: %v", err)
	}
}

func TestM17BS03ConcurrentSingleWinner(t *testing.T) {
	table := NewChampionTable()
	if err := table.CommitChampion(0, championOf("champ-base", "1.0.0", "dg-base", "g1")); err != nil {
		t.Fatalf("初始提交失败: %v", err)
	}
	const workers = 32
	results := make([]error, workers)
	gate := make(chan struct{})
	var group sync.WaitGroup
	worker := func(index int) {
		defer group.Done()
		<-gate
		results[index] = table.CommitChampion(1, championOf(fmt.Sprintf("champ-%02d", index), "1.0.1", "dg-next", "g1"))
	}
	for index := 0; index < workers; index++ {
		group.Add(1)
		go worker(index)
	}
	close(gate)
	group.Wait()
	winners := 0
	conflicts := 0
	for index, err := range results {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, core.ErrPromotionConflict):
			conflicts++
		default:
			t.Fatalf("并发提交出现非冲突错误 index=%d: %v", index, err)
		}
	}
	if winners != 1 {
		t.Fatalf("并发写入必须只有一个 winner，实际 %d", winners)
	}
	if conflicts != workers-1 {
		t.Fatalf("其余写入必须全部冲突，实际 %d", conflicts)
	}
	if table.CurrentRevision() != 2 {
		t.Fatalf("并发后 revision=%d 期望 2", table.CurrentRevision())
	}
	if table.Size() != 2 {
		t.Fatalf("并发后条目数=%d 期望 2", table.Size())
	}
}

func TestM17BS07PublishInterruptedResumes(t *testing.T) {
	state, evidence, err := ReplayInterrupt([]Event{{Kind: EventPublishInterrupted, Desired: core.StateFull}}, core.StateCanary)
	if err != nil {
		t.Fatalf("发布中断重放失败: %v", err)
	}
	if state != core.StateFull {
		t.Fatalf("发布中断必须恢复到目标状态，实际 %q", state)
	}
	if !evidence.GatePassed || evidence.Coverage != 1 || len(evidence.ReceiptIDs) != 1 {
		t.Fatalf("发布中断证据异常: %+v", evidence)
	}
	if !strings.HasPrefix(evidence.Digest, core.PrefixEvidence) {
		t.Fatalf("证据摘要缺少前缀: %s", evidence.Digest)
	}
	held, _, err := ReplayInterrupt([]Event{{Kind: EventPublishInterrupted}}, core.StateCanary)
	if err != nil {
		t.Fatalf("无目标中断重放失败: %v", err)
	}
	if held != core.StateCanary {
		t.Fatalf("无目标中断必须停在原状态，实际 %q", held)
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventPublishInterrupted, Desired: core.StateShadow}}, core.StateFull); !errors.Is(err, core.ErrPromotionState) {
		t.Fatalf("恢复目标回退必须被拒绝: %v", err)
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventPublishInterrupted, Desired: core.StateRejected}}, core.StateCanary); !errors.Is(err, core.ErrPromotionState) {
		t.Fatalf("恢复目标为终态必须被拒绝: %v", err)
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventPublishInterrupted}}, core.StateAborting)
	if err != nil {
		t.Fatalf("中止态中断重放失败: %v", err)
	}
	if plan.Steps[0].Action != ActionManual || plan.Evidence.GatePassed {
		t.Fatalf("中止态必须人工恢复: %+v", plan.Steps[0])
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventPublishInterrupted}}, core.StateRolledBack); !errors.Is(err, core.ErrPromotionState) {
		t.Fatalf("终态不接受发布中断: %v", err)
	}
}

func TestM17BS07PluginCrashRollback(t *testing.T) {
	state, evidence, err := ReplayInterrupt([]Event{{Kind: EventPluginCrash}}, core.StateExpanded)
	if err != nil {
		t.Fatalf("插件 crash 重放失败: %v", err)
	}
	if state != core.StateRolledBack {
		t.Fatalf("插件 crash 必须回滚，实际 %q", state)
	}
	if !evidence.GatePassed || evidence.Coverage != 1 {
		t.Fatalf("插件 crash 证据异常: %+v", evidence)
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventPluginCrash}}, core.StateCanary)
	if err != nil {
		t.Fatalf("canary 插件 crash 重放失败: %v", err)
	}
	step := plan.Steps[0]
	if step.Action != ActionRollback || !step.Retryable || step.Reason != ReasonPluginCrash {
		t.Fatalf("插件 crash 动作错误: %+v", step)
	}
	idempotent, _, err := ReplayInterrupt([]Event{{Kind: EventPluginCrash}}, core.StateRolledBack)
	if err != nil {
		t.Fatalf("终态幂等重放失败: %v", err)
	}
	if idempotent != core.StateRolledBack {
		t.Fatalf("终态重复回滚必须幂等，实际 %q", idempotent)
	}
}

func TestM17BS07VersionConflictManual(t *testing.T) {
	state, evidence, err := ReplayInterrupt([]Event{{Kind: EventVersionConflict}}, core.StateCanary)
	if err != nil {
		t.Fatalf("版本冲突重放失败: %v", err)
	}
	if state != core.StateAborting {
		t.Fatalf("版本冲突必须进入 aborting，实际 %q", state)
	}
	if evidence.GatePassed {
		t.Fatalf("版本冲突必须标记未通过证据门: %+v", evidence)
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventVersionConflict}}, core.StateLimited)
	if err != nil {
		t.Fatalf("版本冲突计划失败: %v", err)
	}
	step := plan.Steps[0]
	if step.Action != ActionManual || step.Retryable {
		t.Fatalf("版本冲突必须人工且不可重试: %+v", step)
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventVersionConflict, AutoRetry: true}}, core.StateCanary); !errors.Is(err, ErrLifecycleRetry) {
		t.Fatalf("版本冲突自动重试必须被拒绝: %v", err)
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventVersionConflict}}, core.StateRejected); !errors.Is(err, core.ErrPromotionState) {
		t.Fatalf("终态版本冲突必须被拒绝: %v", err)
	}
}

func TestM17BS07UnknownSideEffectBlocked(t *testing.T) {
	state, evidence, err := ReplayInterrupt([]Event{{Kind: EventUnknownSideEffect}}, core.StateExpanded)
	if !errors.Is(err, ErrLifecycleSideEffect) {
		t.Fatalf("未知副作用无补偿必须报错: %v", err)
	}
	if state != core.StateAborting {
		t.Fatalf("未知副作用必须停在 aborting，实际 %q", state)
	}
	if evidence.GatePassed || evidence.Coverage != 1 {
		t.Fatalf("未知副作用证据异常: %+v", evidence)
	}
	script := []Event{{Kind: EventUnknownSideEffect}, {Kind: EventPluginCrash}}
	_, blocked, err := ReplayInterrupt(script, core.StateExpanded)
	if !errors.Is(err, ErrLifecycleSideEffect) {
		t.Fatalf("未知副作用必须终止重放: %v", err)
	}
	if blocked.Coverage != 1 {
		t.Fatalf("未知副作用后续事件不得被重放，coverage=%d", blocked.Coverage)
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventUnknownSideEffect}}, core.StateCanary)
	if !errors.Is(err, ErrLifecycleSideEffect) {
		t.Fatalf("未知副作用计划必须报错: %v", err)
	}
	step := plan.Steps[0]
	if step.Action != ActionManual || step.Retryable || step.Reason != ReasonUnknownSideEffect {
		t.Fatalf("未知副作用必须人工且不可重试: %+v", step)
	}
}

func TestM17BS07UnknownSideEffectCompensated(t *testing.T) {
	state, evidence, err := ReplayInterrupt([]Event{{Kind: EventUnknownSideEffect, Compensated: true}}, core.StateExpanded)
	if err != nil {
		t.Fatalf("已有补偿的未知副作用重放失败: %v", err)
	}
	if state != core.StateRolledBack {
		t.Fatalf("已补偿必须回滚，实际 %q", state)
	}
	if !evidence.GatePassed {
		t.Fatalf("已补偿证据必须通过: %+v", evidence)
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventUnknownSideEffect, Compensated: true}}, core.StateCanary)
	if err != nil {
		t.Fatalf("已补偿计划失败: %v", err)
	}
	if plan.Steps[0].Action != ActionRollback || plan.Steps[0].Reason != ReasonCompensatedRollback {
		t.Fatalf("已补偿动作错误: %+v", plan.Steps[0])
	}
	idempotent, _, err := ReplayInterrupt([]Event{{Kind: EventUnknownSideEffect, Compensated: true}}, core.StateRolledBack)
	if err != nil || idempotent != core.StateRolledBack {
		t.Fatalf("终态已补偿必须幂等: state=%q err=%v", idempotent, err)
	}
}

func TestM17BS07UndoDuringCommitRollback(t *testing.T) {
	for _, start := range []core.State{core.StateCanary, core.StateLimited, core.StateExpanded, core.StateFull} {
		state, evidence, err := ReplayInterrupt([]Event{{Kind: EventUndoDuringCommit}}, start)
		if err != nil {
			t.Fatalf("提交阶段撤销失败 start=%q: %v", start, err)
		}
		if state != core.StateRolledBack {
			t.Fatalf("提交阶段撤销必须回滚 start=%q 实际=%q", start, state)
		}
		if !evidence.GatePassed || evidence.Coverage != 1 {
			t.Fatalf("撤销证据异常 start=%q: %+v", start, evidence)
		}
	}
	for _, start := range []core.State{core.StateProposed, core.StateShadow} {
		if _, _, err := ReplayInterrupt([]Event{{Kind: EventUndoDuringCommit}}, start); !errors.Is(err, core.ErrPromotionState) {
			t.Fatalf("未进入提交阶段不得撤销 start=%q: %v", start, err)
		}
	}
	plan, err := PlanInterrupt([]Event{{Kind: EventUndoDuringCommit}}, core.StateExpanded)
	if err != nil {
		t.Fatalf("撤销计划失败: %v", err)
	}
	if plan.Steps[0].Action != ActionRollback || !plan.Steps[0].Retryable || plan.Steps[0].Reason != ReasonUndoDuringCommit {
		t.Fatalf("撤销动作错误: %+v", plan.Steps[0])
	}
}

func TestM17BS07RecoveryActionDeterministic(t *testing.T) {
	cases := []struct {
		name  string
		state core.State
		event Event
		want  Action
	}{
		{"interrupt", core.StateCanary, Event{Kind: EventPublishInterrupted}, ActionResume},
		{"crash", core.StateExpanded, Event{Kind: EventPluginCrash}, ActionRollback},
		{"conflict", core.StateCanary, Event{Kind: EventVersionConflict}, ActionManual},
		{"compensated", core.StateExpanded, Event{Kind: EventUnknownSideEffect, Compensated: true}, ActionRollback},
		{"undo", core.StateLimited, Event{Kind: EventUndoDuringCommit}, ActionRollback},
		{"aborting", core.StateAborting, Event{Kind: EventPublishInterrupted}, ActionManual},
	}
	for _, testCase := range cases {
		action, err := RecoveryAction(testCase.state, testCase.event)
		if err != nil {
			t.Fatalf("恢复动作求解失败 %s: %v", testCase.name, err)
		}
		if action != testCase.want {
			t.Fatalf("恢复动作错误 %s: %q != %q", testCase.name, action, testCase.want)
		}
		if Retryable(action) != (action != ActionManual) {
			t.Fatalf("可重试判定错误 %s: %q", testCase.name, action)
		}
	}
	action, err := RecoveryAction(core.StateCanary, Event{Kind: EventUnknownSideEffect})
	if !errors.Is(err, ErrLifecycleSideEffect) || action != ActionManual || Retryable(action) {
		t.Fatalf("未知副作用必须人工且不可重试: action=%q err=%v", action, err)
	}
	if _, err := RecoveryAction(core.StateCanary, Event{Kind: EventVersionConflict, AutoRetry: true}); !errors.Is(err, ErrLifecycleRetry) {
		t.Fatalf("人工事件自动重试必须被拒绝: %v", err)
	}
	if _, err := RecoveryAction(core.State("unknown"), Event{Kind: EventPluginCrash}); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("未知状态必须被拒绝: %v", err)
	}
	if _, err := RecoveryAction(core.StateCanary, Event{Kind: EventKind("replay")}); !errors.Is(err, ErrLifecycleEvent) {
		t.Fatalf("未知事件必须被拒绝: %v", err)
	}
}

func TestM17BS07EvidenceDigestStable(t *testing.T) {
	script := []Event{{Kind: EventPublishInterrupted, Desired: core.StateLimited}, {Kind: EventPluginCrash}}
	firstState, first, err := ReplayInterrupt(script, core.StateCanary)
	if err != nil {
		t.Fatalf("脚本重放失败: %v", err)
	}
	secondState, second, err := ReplayInterrupt(script, core.StateCanary)
	if err != nil {
		t.Fatalf("脚本重放失败: %v", err)
	}
	if firstState != secondState || firstState != core.StateRolledBack {
		t.Fatalf("重放终态不稳定: %q != %q", firstState, secondState)
	}
	if first.Digest != second.Digest {
		t.Fatalf("同脚本证据摘要必须稳定: %s != %s", first.Digest, second.Digest)
	}
	if !reflect.DeepEqual(first.ReceiptIDs, second.ReceiptIDs) {
		t.Fatalf("同脚本收据必须一致: %v != %v", first.ReceiptIDs, second.ReceiptIDs)
	}
	if first.Coverage != 2 || len(first.ReceiptIDs) != 2 || !first.GatePassed {
		t.Fatalf("脚本证据异常: %+v", first)
	}
	_, other, err := ReplayInterrupt(script, core.StateShadow)
	if err != nil {
		t.Fatalf("另一入口脚本重放失败: %v", err)
	}
	if other.Digest == first.Digest {
		t.Fatalf("不同起始状态必须产生不同证据摘要")
	}
	_, manual, err := ReplayInterrupt([]Event{{Kind: EventVersionConflict}}, core.StateCanary)
	if err != nil {
		t.Fatalf("人工事件重放失败: %v", err)
	}
	if manual.GatePassed || manual.Digest == first.Digest {
		t.Fatalf("人工事件证据必须区分: %+v", manual)
	}
	if _, _, err := ReplayInterrupt(nil, core.StateCanary); !errors.Is(err, ErrLifecycleEvent) {
		t.Fatalf("空脚本必须被拒绝: %v", err)
	}
	if _, _, err := ReplayInterrupt([]Event{{Kind: EventPluginCrash}}, core.State("bogus")); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("未知起始状态必须被拒绝: %v", err)
	}
}

func TestM17BS07ScriptSequence(t *testing.T) {
	script := []Event{
		{Kind: EventPublishInterrupted, Desired: core.StateExpanded},
		{Kind: EventPluginCrash},
		{Kind: EventUndoDuringCommit},
	}
	plan, err := PlanInterrupt(script, core.StateCanary)
	if err != nil {
		t.Fatalf("序列重放失败: %v", err)
	}
	if plan.Final != core.StateRolledBack || len(plan.Steps) != 3 {
		t.Fatalf("序列终态或步数错误: final=%q steps=%d", plan.Final, len(plan.Steps))
	}
	wantKinds := []EventKind{EventPublishInterrupted, EventPluginCrash, EventUndoDuringCommit}
	wantActions := []Action{ActionResume, ActionRollback, ActionRollback}
	wantStates := []core.State{core.StateExpanded, core.StateRolledBack, core.StateRolledBack}
	for index, step := range plan.Steps {
		if step.Index != index || step.Kind != wantKinds[index] || step.Action != wantActions[index] || step.To != wantStates[index] {
			t.Fatalf("步 %d 错误: %+v", index, step)
		}
	}
	if plan.Evidence.Coverage != 3 || len(plan.Evidence.ReceiptIDs) != 3 {
		t.Fatalf("序列证据异常: %+v", plan.Evidence)
	}
	seen := map[string]bool{}
	for _, receipt := range plan.Evidence.ReceiptIDs {
		if seen[receipt] {
			t.Fatalf("收据重复: %s", receipt)
		}
		seen[receipt] = true
	}
}

func TestM17BS11NoFallbackTripsOnFirstFailure(t *testing.T) {
	policy := FusePolicy{NoFallbackTripAfter: 5, Window: 10, MinSamples: 3}
	decision, err := DecideFuse(policy, []core.Observation{observation(true), observation(false)}, false)
	if err != nil {
		t.Fatalf("无保底判定失败: %v", err)
	}
	if !decision.Trip {
		t.Fatalf("无保底第一次失败必须熔断: %+v", decision)
	}
	if decision.Threshold != 1 || decision.MinSamples != 1 {
		t.Fatalf("无保底阈值必须降为 1: threshold=%d minSamples=%d", decision.Threshold, decision.MinSamples)
	}
	if decision.Reason != ReasonNoFallback {
		t.Fatalf("无保底熔断原因必须为 no_fallback_provider，实际 %q", decision.Reason)
	}
	if !decision.NoFallback || decision.Failures != 1 || decision.Samples != 2 {
		t.Fatalf("无保底计数异常: %+v", decision)
	}
	crash, err := DecideFuse(policy, []core.Observation{crasheObservation()}, false)
	if err != nil {
		t.Fatalf("无保底 crash 判定失败: %v", err)
	}
	if !crash.Trip || crash.Reason != ReasonNoFallback {
		t.Fatalf("无保底 crash 必须熔断: %+v", crash)
	}
	healthy, err := DecideFuse(policy, []core.Observation{observation(true)}, false)
	if err != nil {
		t.Fatalf("无保底健康判定失败: %v", err)
	}
	if healthy.Trip || healthy.Reason != ReasonHealthy {
		t.Fatalf("无保底无失败不得熔断: %+v", healthy)
	}
	empty, err := DecideFuse(policy, nil, false)
	if err != nil {
		t.Fatalf("无样本判定失败: %v", err)
	}
	if empty.Trip || empty.Reason != ReasonNoSamples || empty.Samples != 0 {
		t.Fatalf("无样本不得熔断: %+v", empty)
	}
}

func TestM17BS11FallbackRespectsThreshold(t *testing.T) {
	policy := FusePolicy{NoFallbackTripAfter: 3, Window: 10, MinSamples: 3}
	three, err := DecideFuse(policy, []core.Observation{observation(false), observation(false), observation(false)}, true)
	if err != nil {
		t.Fatalf("有保底判定失败: %v", err)
	}
	if !three.Trip || three.Reason != ReasonConsecutive || three.Threshold != 3 {
		t.Fatalf("有保底达到阈值必须熔断: %+v", three)
	}
	two, err := DecideFuse(policy, []core.Observation{observation(false), observation(false)}, true)
	if err != nil {
		t.Fatalf("有保底样本不足判定失败: %v", err)
	}
	if two.Trip || two.Reason != ReasonBelowThreshold {
		t.Fatalf("有保底样本不足不得熔断: %+v", two)
	}
	reset, err := DecideFuse(policy, []core.Observation{observation(false), observation(false), observation(true), observation(false)}, true)
	if err != nil {
		t.Fatalf("有保底恢复判定失败: %v", err)
	}
	if reset.Trip || reset.Failures != 1 || reset.Reason != ReasonBelowThreshold {
		t.Fatalf("成功后连续失败必须重新计数: %+v", reset)
	}
	loose, err := DecideFuse(FusePolicy{NoFallbackTripAfter: 2, Window: 5, MinSamples: 1}, []core.Observation{observation(false), observation(false)}, true)
	if err != nil {
		t.Fatalf("有保底宽松阈值判定失败: %v", err)
	}
	if !loose.Trip || loose.Threshold != 2 || loose.MinSamples != 1 {
		t.Fatalf("有保底必须走正常阈值: %+v", loose)
	}
	if loose.Threshold == 1 {
		t.Fatalf("有保底不得降到 1")
	}
}

func TestM17BS11WindowScopedFailures(t *testing.T) {
	policy := FusePolicy{NoFallbackTripAfter: 2, Window: 2, MinSamples: 1}
	recovered := []core.Observation{
		observation(false), observation(false), observation(false), observation(false),
		observation(true), observation(true),
	}
	decision, err := DecideFuse(policy, recovered, true)
	if err != nil {
		t.Fatalf("窗口判定失败: %v", err)
	}
	if decision.Trip || decision.Window != 2 || decision.Samples != 2 || decision.Failures != 0 {
		t.Fatalf("窗口外失败不得计入: %+v", decision)
	}
	declining := []core.Observation{
		observation(true), observation(true), observation(true),
		observation(false), observation(false),
	}
	second, err := DecideFuse(policy, declining, true)
	if err != nil {
		t.Fatalf("窗口判定失败: %v", err)
	}
	if !second.Trip || second.Failures != 2 {
		t.Fatalf("窗口内连续失败必须熔断: %+v", second)
	}
	single, err := DecideFuse(FusePolicy{NoFallbackTripAfter: 2, Window: 1, MinSamples: 1}, []core.Observation{observation(false), observation(true)}, true)
	if err != nil {
		t.Fatalf("单样本窗口判定失败: %v", err)
	}
	if single.Trip || single.Samples != 1 || single.Failures != 0 {
		t.Fatalf("单样本窗口只看最后一条: %+v", single)
	}
}

func TestM17BS11BreakerOpenAndReset(t *testing.T) {
	table := NewBreakerTable()
	if state, reason := table.State("scope-1", "svc-1", "prov-1"); state != BreakerClosed || reason != "" {
		t.Fatalf("初始状态错误: %q %q", state, reason)
	}
	if err := table.Open("scope-1", "svc-1", "prov-1", ReasonNoFallback); err != nil {
		t.Fatalf("熔断打开失败: %v", err)
	}
	if state, reason := table.State("scope-1", "svc-1", "prov-1"); state != BreakerOpen || reason != ReasonNoFallback {
		t.Fatalf("熔断未打开: %q %q", state, reason)
	}
	if other, _ := table.State("scope-1", "svc-2", "prov-1"); other != BreakerClosed {
		t.Fatalf("熔断必须按目标隔离: %q", other)
	}
	if table.Opens("scope-1", "svc-1", "prov-1") != 1 {
		t.Fatalf("熔断次数错误: %d", table.Opens("scope-1", "svc-1", "prov-1"))
	}
	if err := table.Reset("scope-1", "svc-1", "prov-1"); err != nil {
		t.Fatalf("熔断复位失败: %v", err)
	}
	if state, reason := table.State("scope-1", "svc-1", "prov-1"); state != BreakerClosed || reason != "" {
		t.Fatalf("复位后必须恢复: %q %q", state, reason)
	}
	if table.Opens("scope-1", "svc-1", "prov-1") != 1 {
		t.Fatalf("复位不得清空熔断次数")
	}
	if err := table.Reset("scope-1", "svc-9", "prov-1"); err != nil {
		t.Fatalf("复位未知目标必须幂等: %v", err)
	}
	if err := table.Open("", "svc-1", "prov-1", ReasonNoFallback); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("空 scope 必须被拒绝: %v", err)
	}
	if err := table.Reset("scope-1", "", "prov-1"); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("空 service 必须被拒绝: %v", err)
	}
	var nilTable *BreakerTable
	if err := nilTable.Open("scope-1", "svc-1", "prov-1", ReasonNoFallback); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("空熔断表必须被拒绝: %v", err)
	}
	if err := nilTable.Reset("scope-1", "svc-1", "prov-1"); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("空熔断表复位必须被拒绝: %v", err)
	}
	var fuser core.Fuser = table
	if err := fuser.Open("scope-1", "svc-3", "prov-1", ReasonNoFallback); err != nil {
		t.Fatalf("core.Fuser 兼容失败: %v", err)
	}
}

func TestM17BS11PolicyRejected(t *testing.T) {
	if _, err := DecideFuse(FusePolicy{Window: -1}, nil, true); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("负窗口必须被拒绝: %v", err)
	}
	if _, err := DecideFuse(FusePolicy{MinSamples: -1}, nil, true); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("负最小样本必须被拒绝: %v", err)
	}
	if _, err := DecideFuse(FusePolicy{NoFallbackTripAfter: -2}, nil, false); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("负阈值必须被拒绝: %v", err)
	}
	defaulted, err := DecideFuse(FusePolicy{}, []core.Observation{observation(true)}, true)
	if err != nil {
		t.Fatalf("零值策略必须使用默认值: %v", err)
	}
	if defaulted.Threshold != DefaultTripAfter || defaulted.Window != DefaultWindow || defaulted.MinSamples != DefaultMinSamples {
		t.Fatalf("默认策略错误: %+v", defaulted)
	}
}

func TestM17BS11EvaluateFuseOpensBreaker(t *testing.T) {
	table := NewBreakerTable()
	decision, err := EvaluateFuse(table, "scope-1", "svc-1", "prov-1", FusePolicy{NoFallbackTripAfter: 5, Window: 10, MinSamples: 2}, []core.Observation{observation(true), observation(false)}, false)
	if err != nil {
		t.Fatalf("无保底融合判定失败: %v", err)
	}
	if !decision.Trip || decision.Reason != ReasonNoFallback {
		t.Fatalf("无保底必须熔断: %+v", decision)
	}
	if state, reason := table.State("scope-1", "svc-1", "prov-1"); state != BreakerOpen || reason != ReasonNoFallback {
		t.Fatalf("融合判定必须打开熔断: %q %q", state, reason)
	}
	if err := table.Reset("scope-1", "svc-1", "prov-1"); err != nil {
		t.Fatalf("熔断复位失败: %v", err)
	}
	adapted, err := EvaluateFuse(table, "scope-1", "svc-1", "prov-1", FusePolicy{NoFallbackTripAfter: 3, Window: 10, MinSamples: 3}, []core.Observation{observation(false)}, true)
	if err != nil {
		t.Fatalf("有保底融合判定失败: %v", err)
	}
	if adapted.Trip {
		t.Fatalf("有保底单次失败不得熔断: %+v", adapted)
	}
	if state, _ := table.State("scope-1", "svc-1", "prov-1"); state != BreakerClosed {
		t.Fatalf("未熔断时状态必须保持 closed: %q", state)
	}
	if _, err := EvaluateFuse(nil, "scope-1", "svc-1", "prov-1", FusePolicy{}, nil, false); !errors.Is(err, core.ErrPromotionFuse) {
		t.Fatalf("空熔断表必须被拒绝: %v", err)
	}
	if _, err := EvaluateFuse(table, "", "svc-1", "prov-1", FusePolicy{}, []core.Observation{observation(false)}, false); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("空目标必须被拒绝: %v", err)
	}
}
