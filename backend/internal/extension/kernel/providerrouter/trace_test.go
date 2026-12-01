package providerrouter

import (
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestNewTraceFillsTraceIDAndRootID(t *testing.T) {
	trace := NewTrace("", "", "inv-9", "inv-8", "device-1", "svc.chat")
	if trace.TraceID == "" {
		t.Fatal("traceId 必须自动生成")
	}
	if trace.RootID != "inv-9" {
		t.Fatalf("缺少 root 时应回落到 invocationId，实际=%s", trace.RootID)
	}
	if strings.TrimSpace(trace.TraceID) == "inv-9" {
		t.Fatal("traceId 不得复用 invocationId")
	}
	if err := ValidateTrace(trace); err != nil {
		t.Fatalf("新生成的轨迹应合法: %v", err)
	}
}

func TestNewTraceKeepsProvidedIdentity(t *testing.T) {
	trace := NewTrace("trace-1", "root-1", "inv-1", "parent-1", "device-1", "svc.chat")
	if trace.TraceID != "trace-1" || trace.RootID != "root-1" || trace.ParentID != "parent-1" {
		t.Fatalf("显式提供的标识必须保留: %+v", trace)
	}
}

func TestValidateTraceRejectsIncompleteIdentity(t *testing.T) {
	cases := map[string]Trace{
		"missing traceId":    {RootID: "root", InvocationID: "inv"},
		"missing rootId":     {TraceID: "trace", InvocationID: "inv"},
		"missing invocation": {TraceID: "trace", RootID: "root"},
		"parent equals self": {TraceID: "trace", RootID: "root", InvocationID: "inv", ParentID: "inv"},
	}
	for name, trace := range cases {
		if err := ValidateTrace(trace); err == nil {
			t.Fatalf("%s 必须被拒绝", name)
		}
	}
}

func TestTraceInvocationRoundTrip(t *testing.T) {
	segment := execution.InvocationTrace{
		RootExecutionID:    "root-1",
		TraceID:            "trace-1",
		InvocationID:       "inv-2",
		ParentInvocationID: "inv-1",
	}
	trace := TraceFromInvocation(segment, "device-1", "svc.chat")
	if trace.RootID != segment.RootExecutionID || trace.TraceID != segment.TraceID || trace.ParentID != segment.ParentInvocationID {
		t.Fatalf("四段语义必须与 execution.InvocationTrace 对齐: %+v", trace)
	}
	if trace.DeviceID != "device-1" || trace.ServiceID != "svc.chat" {
		t.Fatalf("设备与服务标识丢失: %+v", trace)
	}
	restored, err := TraceInvocation(trace)
	if err != nil {
		t.Fatalf("还原失败: %v", err)
	}
	if restored != segment {
		t.Fatalf("往返必须一致，期望=%+v 实际=%+v", segment, restored)
	}
	if err := restored.Validate(); err != nil {
		t.Fatalf("还原结果必须满足既有契约校验: %v", err)
	}
}

func TestTraceInvocationRejectsInvalidTrace(t *testing.T) {
	if _, err := TraceInvocation(Trace{RootID: "root", InvocationID: "inv"}); err == nil {
		t.Fatal("缺少 traceId 的轨迹不得还原为 execution.InvocationTrace")
	}
}

func TestTraceWithSelectionAndRejectionsCopies(t *testing.T) {
	trace := NewTrace("trace-1", "root-1", "inv-1", "", "", "svc.chat")
	selection := []Candidate{{ProviderID: "p1", Priority: 10, Trust: string(plugincontract.TrustOfficial)}}
	rejections := []Rejection{{ProviderID: "p2", Gate: GatePlacement, Reason: "落地位不匹配"}}

	trace = traceWithSelection(trace, selection)
	trace = traceWithRejections(trace, rejections)
	trace = traceWithProvider(trace, "p1")

	selection[0].ProviderID = "mutated"
	rejections[0].ProviderID = "mutated"
	if trace.Selection[0].ProviderID != "p1" || trace.Rejections[0].ProviderID != "p2" {
		t.Fatalf("轨迹必须复制入参，实际=%+v %+v", trace.Selection, trace.Rejections)
	}
	if trace.ProviderID != "p1" {
		t.Fatalf("胜者未写入轨迹: %+v", trace)
	}
}

func TestCandidateFromDescriptorCarriesTrust(t *testing.T) {
	candidate := candidateFromDescriptor(serviceDescriptor("provider.a", "svc.chat", 7, plugincontract.ServicePlacementCore, ""), plugincontract.TrustVerified)
	if candidate.ProviderID != "provider.a" || candidate.Priority != 7 || candidate.Trust != string(plugincontract.TrustVerified) {
		t.Fatalf("候选信息不完整: %+v", candidate)
	}
}
