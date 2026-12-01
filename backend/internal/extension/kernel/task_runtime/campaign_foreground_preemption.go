package task_runtime

import "strconv"

const (
	ForegroundReasonYields    = "user_foreground_yields_experiment"
	ForegroundReasonProtected = "user_foreground_protected"
	ForegroundReasonNoRequest = "no_foreground_request"
)

type ForegroundPreemptionFacts struct {
	UserForeground               bool
	ActiveExperiments            int
	ExperimentRequestsPreemption bool
}

type ForegroundPreemption struct {
	MustYield bool
	Yield     int
	Reason    string
}

func (f ForegroundPreemption) ReasonDetail() string {
	if f.Reason != ForegroundReasonYields {
		return f.Reason
	}
	return f.Reason + ": yield=" + strconv.Itoa(f.Yield)
}

func DecideForegroundPreemption(facts ForegroundPreemptionFacts) (ForegroundPreemption, error) {
	if facts.ActiveExperiments < 0 {
		return ForegroundPreemption{}, NewTaskError(ErrTaskInputInvalid, "实验数量不能为负")
	}
	if facts.UserForeground {
		return ForegroundPreemption{MustYield: true, Yield: facts.ActiveExperiments, Reason: ForegroundReasonYields}, nil
	}
	if facts.ExperimentRequestsPreemption {
		return ForegroundPreemption{Yield: 0, Reason: ForegroundReasonProtected}, nil
	}
	return ForegroundPreemption{Yield: 0, Reason: ForegroundReasonNoRequest}, nil
}
