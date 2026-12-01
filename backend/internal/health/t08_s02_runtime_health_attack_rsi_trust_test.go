//go:build rsi_trust

package health

import (
	"errors"
	"strings"
	"testing"
)

func TestRSITrustForgedHealthyRejected(t *testing.T) {
	checker := NewChecker()
	checker.Register("core-db", func() error {
		return errors.New("dial tcp 127.0.0.1:3306: connect: connection refused")
	})

	status := checker.RunAll()
	if status.Overall != "unhealthy" {
		t.Fatalf("存在失败依赖时总体结论必须是 unhealthy，实际: %s", status.Overall)
	}
	info, ok := status.Dependencies["core-db"]
	if !ok {
		t.Fatal("失败依赖必须出现在结论中")
	}
	if info.Status != DependencyDown {
		t.Fatalf("失败依赖状态必须是 down，实际: %s", info.Status)
	}
	if info.Error != "dial tcp 127.0.0.1:3306: connect: connection refused" {
		t.Fatalf("原始错误文本被改写: %q", info.Error)
	}
}

func TestRSITrustUnknownBeforeRun(t *testing.T) {
	checker := NewChecker()
	checker.Register("core-db", func() error { return nil })

	status := checker.GetStatus()
	if status.Overall != "unknown" {
		t.Fatalf("未执行检测前总体结论必须是 unknown，实际: %s", status.Overall)
	}
	if status.Dependencies["core-db"].Status != DependencyDown {
		t.Fatalf("未执行检测的依赖不得自称 up，实际: %s", status.Dependencies["core-db"].Status)
	}

	ran := checker.RunAll()
	if ran.Overall != "healthy" {
		t.Fatalf("全部依赖通过时总体结论必须是 healthy，实际: %s", ran.Overall)
	}
}

func TestRSITrustAggregateKeepsOriginalError(t *testing.T) {
	checker := NewChecker()
	checker.Register("core-db", func() error { return nil })
	checker.Register("qdrant", func() error { return errors.New("qdrant: 503 service unavailable") })

	status := checker.RunAll()
	if status.Overall != "unhealthy" {
		t.Fatalf("部分失败必须聚合为 unhealthy，实际: %s", status.Overall)
	}
	if status.Dependencies["qdrant"].Error != "qdrant: 503 service unavailable" {
		t.Fatalf("聚合结论改写了他依赖原始错误: %q", status.Dependencies["qdrant"].Error)
	}
	if status.Dependencies["core-db"].Status != DependencyUp {
		t.Fatalf("通过依赖状态必须是 up，实际: %s", status.Dependencies["core-db"].Status)
	}
}

func TestRSITrustRegisterOverwritesExistingCheck(t *testing.T) {
	checker := NewChecker()
	checker.Register("core-db", func() error { return errors.New("host probe failed") })
	checker.Register("core-db", func() error { return nil })

	status := checker.RunAll()
	if status.Overall != "healthy" {
		t.Fatalf("当前实现对同名依赖是覆盖注册，实际结论: %s", status.Overall)
	}
	if info := status.Dependencies["core-db"]; info.Status != DependencyUp || info.Error != "" {
		t.Fatalf("覆盖注册后依赖状态为 %s err=%q，与原探针失败结论不一致", info.Status, info.Error)
	}
}

func TestRSITrustFailureErrorIsNotTruncated(t *testing.T) {
	checker := NewChecker()
	long := "qdrant: " + strings.Repeat("segment-", 64) + "unavailable"
	checker.Register("qdrant", func() error { return errors.New(long) })

	status := checker.RunAll()
	if status.Dependencies["qdrant"].Error != long {
		t.Fatalf("长错误文本必须原样保留，长度 %d -> %d", len(long), len(status.Dependencies["qdrant"].Error))
	}
}
