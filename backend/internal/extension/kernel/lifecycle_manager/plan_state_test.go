package lifecycle_manager

import (
	"testing"
)

func stepActions(steps []LifecycleStep) map[string]bool {
	actions := make(map[string]bool, len(steps))
	for _, step := range steps {
		actions[step.Action] = true
	}
	return actions
}

// R08-03：安装与启用只维护 installed/enabled 元数据，计划层不得包含宿主启动步骤；
// 宿主由事件/任务/页面触发按需激活。
func TestR08InstallAndEnablePlansStayCold(t *testing.T) {
	for _, kind := range []CommandKind{CmdInstall, CmdEnable} {
		actions := stepActions(buildStepsForCommand(LifecycleCommand{Kind: kind}))
		if actions["start"] || actions["stop"] {
			t.Fatalf("%s plan contains host runtime steps: %v", kind, actions)
		}
	}
	enable := buildStepsForCommand(LifecycleCommand{Kind: CmdEnable})
	actions := stepActions(enable)
	if !actions["write"] || !actions["activate"] {
		t.Fatalf("enable plan lost enablement/contribution steps: %v", enable)
	}
}

// 更新/回滚会替换运行文件，仍需显式重启宿主，因此保留 start_runtime 步骤。
func TestR08UpdateAndRollbackKeepExplicitRestart(t *testing.T) {
	for _, kind := range []CommandKind{CmdUpdate, CmdRollback} {
		if actions := stepActions(buildStepsForCommand(LifecycleCommand{Kind: kind})); !actions["start"] {
			t.Fatalf("%s plan lost explicit runtime restart: %v", kind, actions)
		}
	}
}
