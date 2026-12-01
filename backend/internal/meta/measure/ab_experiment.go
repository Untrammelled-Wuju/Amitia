//go:build rsi_meta

package measure

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var (
	ErrABExperiment = errors.New("对照实验非法")
	ErrABPairing    = errors.New("对照实验配对条件不一致")
	ErrABSample     = errors.New("对照实验观测样本非法")
)

const (
	ABPrefix        = "ab:"
	ABTaskSetPrefix = "abset:"
	ABBudgetPrefix  = "abbudget:"
	ABPairingPrefix = "abpair:"

	ABRoleCandidate = "candidate"
	ABRoleBaseline  = "baseline"

	ABDefaultLevel = 0.95
	ABPowerTarget  = 0.8
	ABMinPairs     = 2
)

type Budget struct {
	Tokens     int
	WallTimeMs int
	Trials     int
}

func (b Budget) Validate() error {
	if b.Tokens <= 0 {
		return fmt.Errorf("%w: 预算 tokens=%d 必须为正", ErrABExperiment, b.Tokens)
	}
	if b.WallTimeMs <= 0 {
		return fmt.Errorf("%w: 预算 wallTimeMs=%d 必须为正", ErrABExperiment, b.WallTimeMs)
	}
	if b.Trials <= 0 {
		return fmt.Errorf("%w: 预算 trials=%d 必须为正", ErrABExperiment, b.Trials)
	}
	return nil
}

func (b Budget) Hash() string {
	return meta.MetaDigest(ABBudgetPrefix, strconv.Itoa(b.Tokens), strconv.Itoa(b.WallTimeMs), strconv.Itoa(b.Trials))
}

type UnseenTask struct {
	TaskID   string
	Prompt   string
	Evidence []string
}

type TaskSet struct {
	id    string
	tasks []UnseenTask
}

func NewTaskSet(id string, tasks []UnseenTask) (TaskSet, error) {
	cleaned := strings.TrimSpace(id)
	if cleaned == "" {
		return TaskSet{}, fmt.Errorf("%w: 未见任务集标识不能为空", ErrABExperiment)
	}
	if len(tasks) == 0 {
		return TaskSet{}, fmt.Errorf("%w: 未见任务集不能为空", ErrABExperiment)
	}
	out := TaskSet{id: cleaned, tasks: make([]UnseenTask, 0, len(tasks))}
	seen := make(map[string]struct{}, len(tasks))
	for index, task := range tasks {
		taskID := strings.TrimSpace(task.TaskID)
		if taskID == "" {
			return TaskSet{}, fmt.Errorf("%w: 第 %d 个未见任务标识为空", ErrABExperiment, index)
		}
		if _, exists := seen[taskID]; exists {
			return TaskSet{}, fmt.Errorf("%w: 未见任务重复 %q", ErrABExperiment, taskID)
		}
		seen[taskID] = struct{}{}
		if strings.TrimSpace(task.Prompt) == "" {
			return TaskSet{}, fmt.Errorf("%w: 未见任务 %q 缺少输入", ErrABExperiment, taskID)
		}
		if len(task.Evidence) == 0 {
			return TaskSet{}, fmt.Errorf("%w: 未见任务 %q 缺少证据标识", ErrABExperiment, taskID)
		}
		evidence := make([]string, 0, len(task.Evidence))
		for _, item := range task.Evidence {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				return TaskSet{}, fmt.Errorf("%w: 未见任务 %q 证据标识为空", ErrABExperiment, taskID)
			}
			evidence = append(evidence, trimmed)
		}
		out.tasks = append(out.tasks, UnseenTask{TaskID: taskID, Prompt: strings.TrimSpace(task.Prompt), Evidence: evidence})
	}
	return out, nil
}

func (s TaskSet) Validate() error {
	_, err := NewTaskSet(s.id, s.tasks)
	return err
}

func (s TaskSet) ID() string {
	return strings.TrimSpace(s.id)
}

func (s TaskSet) Len() int {
	return len(s.tasks)
}

func (s TaskSet) Tasks() []UnseenTask {
	out := make([]UnseenTask, 0, len(s.tasks))
	for _, task := range s.tasks {
		out = append(out, UnseenTask{TaskID: task.TaskID, Prompt: task.Prompt, Evidence: append([]string(nil), task.Evidence...)})
	}
	return out
}

func (s TaskSet) Has(taskID string) bool {
	target := strings.TrimSpace(taskID)
	for _, task := range s.tasks {
		if task.TaskID == target {
			return true
		}
	}
	return false
}

func (s TaskSet) Digest() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	parts := make([]string, 0, len(s.tasks))
	for _, task := range s.tasks {
		evidence := append([]string(nil), task.Evidence...)
		sort.Strings(evidence)
		parts = append(parts, task.TaskID+"|"+task.Prompt+"|"+strings.Join(evidence, ","))
	}
	sort.Strings(parts)
	return meta.MetaDigest(ABTaskSetPrefix, s.id, strconv.Itoa(len(parts)), strings.Join(parts, "\x01")), nil
}

type ArmSpec struct {
	Role      string
	SubjectID string
	Prompt    string
	Seed      int64
	Budget    Budget
	TaskSet   string
}

func NewArmSpec(role, subjectID, prompt string, seed int64, budget Budget, taskSetDigest string) (ArmSpec, error) {
	trimmedRole := strings.TrimSpace(role)
	if trimmedRole != ABRoleCandidate && trimmedRole != ABRoleBaseline {
		return ArmSpec{}, fmt.Errorf("%w: 实验臂角色 %q 非法", ErrABExperiment, role)
	}
	subject := strings.TrimSpace(subjectID)
	if subject == "" {
		return ArmSpec{}, fmt.Errorf("%w: 实验臂主体不能为空", ErrABExperiment)
	}
	promptDigest := strings.TrimSpace(prompt)
	if promptDigest == "" {
		return ArmSpec{}, fmt.Errorf("%w: 实验臂提示指纹不能为空", ErrABExperiment)
	}
	if seed < 0 {
		return ArmSpec{}, fmt.Errorf("%w: 实验臂随机种子 %d 不能为负", ErrABExperiment, seed)
	}
	if err := budget.Validate(); err != nil {
		return ArmSpec{}, fmt.Errorf("实验臂预算非法: %w", err)
	}
	setDigest := strings.TrimSpace(taskSetDigest)
	if setDigest == "" {
		return ArmSpec{}, fmt.Errorf("%w: 实验臂未见任务集摘要不能为空", ErrABExperiment)
	}
	return ArmSpec{Role: trimmedRole, SubjectID: subject, Prompt: promptDigest, Seed: seed, Budget: budget, TaskSet: setDigest}, nil
}

func (a ArmSpec) Validate() error {
	_, err := NewArmSpec(a.Role, a.SubjectID, a.Prompt, a.Seed, a.Budget, a.TaskSet)
	return err
}

type Experiment struct {
	id        string
	taskSet   TaskSet
	candidate ArmSpec
	baseline  ArmSpec
}

func NewExperiment(id string, set TaskSet, candidate, baseline ArmSpec) (Experiment, error) {
	cleaned := strings.TrimSpace(id)
	if cleaned == "" {
		return Experiment{}, fmt.Errorf("%w: 对照实验标识不能为空", ErrABExperiment)
	}
	if err := preflightExperiment(set, candidate, baseline); err != nil {
		return Experiment{}, err
	}
	return Experiment{id: cleaned, taskSet: set, candidate: candidate, baseline: baseline}, nil
}

func (e Experiment) ID() string {
	return strings.TrimSpace(e.id)
}

func (e Experiment) TaskSet() TaskSet {
	return e.taskSet
}

func (e Experiment) Candidate() ArmSpec {
	return e.candidate
}

func (e Experiment) Baseline() ArmSpec {
	return e.baseline
}

func (e Experiment) Verify() error {
	if strings.TrimSpace(e.id) == "" {
		return fmt.Errorf("%w: 对照实验标识不能为空", ErrABExperiment)
	}
	return preflightExperiment(e.taskSet, e.candidate, e.baseline)
}

func (e Experiment) PairingDigest() (string, error) {
	if err := e.Verify(); err != nil {
		return "", err
	}
	setDigest, err := e.taskSet.Digest()
	if err != nil {
		return "", err
	}
	return meta.MetaDigest(ABPairingPrefix,
		e.ID(),
		setDigest,
		e.candidate.SubjectID,
		e.baseline.SubjectID,
		e.candidate.Prompt,
		e.baseline.Prompt,
		strconv.FormatInt(e.candidate.Seed, 10),
		e.candidate.Budget.Hash()), nil
}

func preflightExperiment(set TaskSet, candidate, baseline ArmSpec) error {
	if err := set.Validate(); err != nil {
		return fmt.Errorf("未见任务集非法: %w", err)
	}
	if err := candidate.Validate(); err != nil {
		return fmt.Errorf("候选臂规格非法: %w", err)
	}
	if err := baseline.Validate(); err != nil {
		return fmt.Errorf("基线臂规格非法: %w", err)
	}
	if candidate.Role != ABRoleCandidate {
		return fmt.Errorf("%w: 候选臂角色为 %q", ErrABPairing, candidate.Role)
	}
	if baseline.Role != ABRoleBaseline {
		return fmt.Errorf("%w: 基线臂角色为 %q", ErrABPairing, baseline.Role)
	}
	if candidate.Budget.Hash() != baseline.Budget.Hash() {
		return fmt.Errorf("%w: 预算哈希不等 candidate=%s baseline=%s", meta.ErrMetaUnfair, candidate.Budget.Hash(), baseline.Budget.Hash())
	}
	setDigest, err := set.Digest()
	if err != nil {
		return err
	}
	if candidate.TaskSet != setDigest || baseline.TaskSet != setDigest {
		return fmt.Errorf("%w: 任务集摘要不等 candidate=%s baseline=%s set=%s", ErrABPairing, candidate.TaskSet, baseline.TaskSet, setDigest)
	}
	if candidate.SubjectID == baseline.SubjectID {
		return fmt.Errorf("%w: 候选与基线主体相同 %q", ErrABPairing, candidate.SubjectID)
	}
	if candidate.Seed != baseline.Seed {
		return fmt.Errorf("%w: 随机种子不等 candidate=%d baseline=%d", ErrABPairing, candidate.Seed, baseline.Seed)
	}
	return nil
}

type Observation struct {
	TaskID    string
	Candidate float64
	Baseline  float64
}

func NewObservation(taskID string, candidate, baseline float64) (Observation, error) {
	trimmed := strings.TrimSpace(taskID)
	if trimmed == "" {
		return Observation{}, fmt.Errorf("%w: 观测任务标识不能为空", ErrABSample)
	}
	if !finiteNumber(candidate) || !finiteNumber(baseline) {
		return Observation{}, fmt.Errorf("%w: 观测 %q 数值非有限 candidate=%v baseline=%v", ErrABSample, trimmed, candidate, baseline)
	}
	return Observation{TaskID: trimmed, Candidate: candidate, Baseline: baseline}, nil
}

type ABResult struct {
	ExperimentID string
	Pairs        int
	Delta        float64
	StdDev       float64
	StdErr       float64
	MDE          float64
	Low          float64
	High         float64
	Level        float64
	Verdict      meta.MetaVerdict
	Reason       string
	Digest       string
}

func (r ABResult) Significant() bool {
	return r.Verdict == meta.VerdictProven
}

func (r ABResult) Validate() error {
	if strings.TrimSpace(r.ExperimentID) == "" {
		return fmt.Errorf("%w: 结果缺少实验标识", ErrABSample)
	}
	if r.Pairs < ABMinPairs {
		return fmt.Errorf("%w: pairs=%d 少于 %d", ErrABSample, r.Pairs, ABMinPairs)
	}
	for label, value := range map[string]float64{"delta": r.Delta, "stdDev": r.StdDev, "stdErr": r.StdErr, "mde": r.MDE, "low": r.Low, "high": r.High, "level": r.Level} {
		if !finiteNumber(value) {
			return fmt.Errorf("%w: %s=%v 不是有限值", ErrABSample, label, value)
		}
	}
	if r.StdDev < 0 || r.StdErr < 0 || r.MDE < 0 {
		return fmt.Errorf("%w: 离散度与最小可检测效应必须非负", ErrABSample)
	}
	if r.Low > r.High {
		return fmt.Errorf("%w: low=%v 大于 high=%v", ErrABSample, r.Low, r.High)
	}
	if r.Level <= 0 || r.Level >= 1 {
		return fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrABSample, r.Level)
	}
	return nil
}

func MeasurePaired(experiment Experiment, observations []Observation, level float64) (ABResult, error) {
	if err := experiment.Verify(); err != nil {
		return ABResult{}, fmt.Errorf("对照实验前置公平校验失败: %w", err)
	}
	if level <= 0 || level >= 1 || !finiteNumber(level) {
		return ABResult{}, fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrABExperiment, level)
	}
	deltas, err := pairedDeltas(experiment, observations)
	if err != nil {
		return ABResult{}, err
	}
	pairs := len(deltas)
	if pairs < ABMinPairs {
		return ABResult{}, fmt.Errorf("%w: 配对样本 %d 少于 %d", ErrABSample, pairs, ABMinPairs)
	}
	mean := 0.0
	for _, value := range deltas {
		mean += value
	}
	mean /= float64(pairs)
	variance := 0.0
	for _, value := range deltas {
		gap := value - mean
		variance += gap * gap
	}
	variance /= float64(pairs - 1)
	stdDev := math.Sqrt(variance)
	stdErr := stdDev / math.Sqrt(float64(pairs))
	z, err := sampleZScore(level)
	if err != nil {
		return ABResult{}, err
	}
	powerZ, err := sampleZScore(ABPowerTarget)
	if err != nil {
		return ABResult{}, err
	}
	mde := (z + powerZ) * stdErr
	result := ABResult{
		ExperimentID: experiment.ID(),
		Pairs:        pairs,
		Delta:        mean,
		StdDev:       stdDev,
		StdErr:       stdErr,
		MDE:          mde,
		Low:          mean - z*stdErr,
		High:         mean + z*stdErr,
		Level:        level,
	}
	result.Verdict, result.Reason = abVerdict(result)
	if err := result.Validate(); err != nil {
		return ABResult{}, fmt.Errorf("对照实验结果非法: %w", err)
	}
	pairing, err := experiment.PairingDigest()
	if err != nil {
		return ABResult{}, err
	}
	result.Digest = meta.MetaDigest(ABPrefix,
		pairing,
		strconv.Itoa(pairs),
		formatNumber(result.Delta),
		formatNumber(result.StdDev),
		formatNumber(result.MDE),
		formatNumber(result.Low),
		formatNumber(result.High),
		formatNumber(level),
		string(result.Verdict))
	return result, nil
}

func abVerdict(result ABResult) (meta.MetaVerdict, string) {
	switch {
	case math.Abs(result.Delta) <= result.MDE:
		return meta.VerdictInconclusive, "差值落在最小可检测效应内，属于噪声"
	case result.Delta > 0 && result.Low > 0:
		return meta.VerdictProven, "配对差值超过最小可检测效应且区间下界为正"
	case result.Delta < 0 && result.High < 0:
		return meta.VerdictNotProven, "配对差值显著为负"
	default:
		return meta.VerdictInconclusive, "区间跨越零，无法判定方向"
	}
}

func pairedDeltas(experiment Experiment, observations []Observation) ([]float64, error) {
	if len(observations) != experiment.taskSet.Len() {
		return nil, fmt.Errorf("%w: 观测 %d 条与固定未见任务集 %d 条不一致", ErrABSample, len(observations), experiment.taskSet.Len())
	}
	index := make(map[string]Observation, len(observations))
	for position, observation := range observations {
		cleaned, err := NewObservation(observation.TaskID, observation.Candidate, observation.Baseline)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条观测非法: %w", position, err)
		}
		if _, exists := index[cleaned.TaskID]; exists {
			return nil, fmt.Errorf("%w: 观测任务重复 %q", ErrABSample, cleaned.TaskID)
		}
		if !experiment.taskSet.Has(cleaned.TaskID) {
			return nil, fmt.Errorf("%w: 观测任务 %q 不在固定未见任务集内", ErrABSample, cleaned.TaskID)
		}
		index[cleaned.TaskID] = cleaned
	}
	deltas := make([]float64, 0, len(observations))
	for _, task := range experiment.taskSet.Tasks() {
		observation, exists := index[task.TaskID]
		if !exists {
			return nil, fmt.Errorf("%w: 固定未见任务 %q 缺少观测", ErrABSample, task.TaskID)
		}
		deltas = append(deltas, observation.Candidate-observation.Baseline)
	}
	return deltas, nil
}

func sampleZScore(level float64) (float64, error) {
	if level <= 0 || level >= 1 || !finiteNumber(level) {
		return 0, fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrABExperiment, level)
	}
	z := math.Sqrt2 * math.Erfinv(level)
	if !finiteNumber(z) || z <= 0 {
		return 0, fmt.Errorf("%w: level=%v 无法换算 z 值", ErrABExperiment, level)
	}
	return z, nil
}

func finiteNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
