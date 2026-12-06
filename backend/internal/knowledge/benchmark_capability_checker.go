package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/evaluation"
)

const BenchmarkCapabilityTenantMetadata = "tenantId"

type BenchmarkCapabilityChecker struct {
	settings runtimeSettings
	search   benchmarkSearchFunc
}

func NewBenchmarkCapabilityChecker(settings runtimeSettings, search benchmarkSearchFunc) (BenchmarkCapabilityChecker, error) {
	if search == nil {
		return BenchmarkCapabilityChecker{}, fmt.Errorf("benchmark capability checker requires a retrieval search function")
	}
	return BenchmarkCapabilityChecker{settings: settings, search: search}, nil
}

func NewServiceBenchmarkCapabilityChecker(svc Service) (BenchmarkCapabilityChecker, error) {
	if svc == nil {
		return BenchmarkCapabilityChecker{}, fmt.Errorf("benchmark capability checker requires a knowledge service")
	}
	return BenchmarkCapabilityChecker{settings: loadRuntimeSettings(), search: svc.Search}, nil
}

func (c BenchmarkCapabilityChecker) Contract() evaluation.CapabilityContract {
	return evaluation.CapabilityContract{Kind: evaluation.CapabilityKindRetrieval, Name: evaluation.CapabilityContractSearch}
}

func (c BenchmarkCapabilityChecker) Check(ctx context.Context, request evaluation.CapabilityRequest) (evaluation.CapabilityObservation, error) {
	if err := ctx.Err(); err != nil {
		return evaluation.CapabilityObservation{}, err
	}
	var req BenchmarkRequest
	if err := json.Unmarshal(request.Payload, &req); err != nil {
		return evaluation.CapabilityObservation{}, fmt.Errorf("decode benchmark capability payload: %w", err)
	}
	tenantID := strings.TrimSpace(request.Metadata[BenchmarkCapabilityTenantMetadata])
	if tenantID == "" {
		return evaluation.CapabilityObservation{}, fmt.Errorf("benchmark capability checker requires tenantId metadata")
	}
	resp, err := runRetrievalBenchmark(ctx, tenantID, req, c.settings, c.search)
	if err != nil {
		return evaluation.CapabilityObservation{}, err
	}
	return BenchmarkCapabilityObservation(resp), nil
}

func BenchmarkCapabilityObservation(resp BenchmarkResponse) evaluation.CapabilityObservation {
	observation := evaluation.CapabilityObservation{
		Metrics:    DomainVector(resp),
		Violations: append([]string(nil), resp.Summary.Violations...),
	}
	errs := make([]string, 0)
	for _, item := range resp.Results {
		if message := strings.TrimSpace(item.Error); message != "" {
			errs = append(errs, item.Error)
		}
	}
	if len(errs) > 0 {
		observation.Errored = true
		observation.Error = strings.Join(errs, "\n")
	}
	if resp.Summary.ErrorCases > 0 && !observation.Errored {
		observation.Errored = true
		observation.Error = fmt.Sprintf("benchmark error cases: %d", resp.Summary.ErrorCases)
	}
	return observation
}
