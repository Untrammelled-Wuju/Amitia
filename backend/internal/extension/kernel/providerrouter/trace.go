package providerrouter

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter/contract"
)

type Trace = contract.Trace
type Candidate = contract.Candidate
type Rejection = contract.Rejection

const (
	GatePlacement  = "placement"
	GateTrust      = "trust"
	GateScope      = "scope"
	GateHealth     = "health"
	GateHostHealth = "host-health"
	GateReadOnly   = "readOnly"
)

func defaultTraceID() string {
	return uuid.NewString()
}

func NewTrace(traceID, rootID, invocationID, parentID, deviceID, serviceID string) Trace {
	trace := Trace{
		TraceID:      strings.TrimSpace(traceID),
		RootID:       strings.TrimSpace(rootID),
		InvocationID: strings.TrimSpace(invocationID),
		ParentID:     strings.TrimSpace(parentID),
		DeviceID:     strings.TrimSpace(deviceID),
		ServiceID:    strings.TrimSpace(serviceID),
	}
	if trace.TraceID == "" {
		trace.TraceID = defaultTraceID()
	}
	if trace.RootID == "" {
		trace.RootID = trace.InvocationID
	}
	return trace
}

func TraceFromInvocation(segment execution.InvocationTrace, deviceID, serviceID string) Trace {
	return NewTrace(segment.TraceID, segment.RootExecutionID, segment.InvocationID, segment.ParentInvocationID, deviceID, serviceID)
}

func TraceInvocation(trace Trace) (execution.InvocationTrace, error) {
	if err := ValidateTrace(trace); err != nil {
		return execution.InvocationTrace{}, err
	}
	return execution.InvocationTrace{
		RootExecutionID:    trace.RootID,
		TraceID:            trace.TraceID,
		InvocationID:       trace.InvocationID,
		ParentInvocationID: trace.ParentID,
	}, nil
}

func ValidateTrace(trace Trace) error {
	if strings.TrimSpace(trace.TraceID) == "" {
		return errors.New("providerrouter: 调用追踪缺少 traceId")
	}
	if strings.TrimSpace(trace.RootID) == "" {
		return errors.New("providerrouter: 调用追踪缺少 rootId")
	}
	if strings.TrimSpace(trace.InvocationID) == "" {
		return errors.New("providerrouter: 调用追踪缺少 invocationId")
	}
	if trace.ParentID != "" && trace.ParentID == trace.InvocationID {
		return fmt.Errorf("providerrouter: 调用追踪的 parentId 不能与 invocationId 相同：%s", trace.InvocationID)
	}
	return nil
}

func traceWithSelection(trace Trace, candidates []Candidate) Trace {
	trace.Selection = append([]Candidate(nil), candidates...)
	return trace
}

func traceWithRejections(trace Trace, rejections []Rejection) Trace {
	trace.Rejections = append([]Rejection(nil), rejections...)
	return trace
}

func traceWithProvider(trace Trace, providerID string) Trace {
	trace.ProviderID = strings.TrimSpace(providerID)
	return trace
}

func candidateFromDescriptor(provider plugincontract.ServiceDescriptor, trust plugincontract.TrustLevel) Candidate {
	return Candidate{
		ProviderID: provider.ProviderID,
		Priority:   provider.Priority,
		Trust:      string(trust),
	}
}
