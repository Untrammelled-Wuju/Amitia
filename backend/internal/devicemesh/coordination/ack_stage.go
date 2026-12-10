package coordination

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrAckInvalid       = errors.New("跨端请求字段不完整")
	ErrAckNotFound      = errors.New("跨端 ACK 阶段不存在")
	ErrAckStageSkipped  = errors.New("ACK 阶段不能跳跃")
	ErrAckStageBackward = errors.New("ACK 阶段不能回退")
	ErrAckSealed        = errors.New("请求已进入终态，不再接受新的确认")
	ErrAckEvidence      = errors.New("ACK 证据不完整")
	ErrAckTransportOnly = errors.New("传输确认不等于执行完成")
	ErrAckNotVisible    = errors.New("执行回执不等于 UI 可见")
	ErrAckConflict      = errors.New("同一阶段证据不一致")
)

type AckStage string

const (
	AckAccepted   AckStage = "accepted"
	AckDispatched AckStage = "dispatched"
	AckExecuted   AckStage = "executed"
	AckVerified   AckStage = "verified"
	AckUnknown    AckStage = "unknown"
)

const AckStageSchema = `CREATE TABLE IF NOT EXISTS kernel_device_ack_stage (
	owner_key TEXT NOT NULL,
	operation_id TEXT NOT NULL,
	space_id TEXT NOT NULL,
	target_device_id TEXT NOT NULL,
	revision INTEGER NOT NULL,
	stage TEXT NOT NULL,
	confirmed_stage TEXT NOT NULL,
	transport_channel TEXT NOT NULL DEFAULT '',
	command_id TEXT NOT NULL DEFAULT '',
	receipt_id TEXT NOT NULL DEFAULT '',
	result_digest TEXT NOT NULL DEFAULT '',
	surface TEXT NOT NULL DEFAULT '',
	render_digest TEXT NOT NULL DEFAULT '',
	ui_visible INTEGER NOT NULL DEFAULT 0,
	auto_advance INTEGER NOT NULL DEFAULT 1,
	unknown_reason TEXT NOT NULL DEFAULT '',
	history TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY(owner_key, operation_id))`

type AckStageRank map[AckStage]int

var ackStageOrder = AckStageRank{
	AckAccepted:   1,
	AckDispatched: 2,
	AckExecuted:   3,
	AckVerified:   4,
}

func (s AckStage) Terminal() bool {
	return s == AckVerified || s == AckUnknown
}

func (s AckStage) Rank() int {
	return ackStageOrder[s]
}

type AckRequest struct {
	OperationID    string
	SpaceID        string
	TargetDeviceID string
	Revision       int64
}

type AckExecutionReceipt struct {
	DeviceID   string
	SessionID  string
	ReceiptID  string
	Digest     string
	Revision   int64
	Proof      string
	ObservedAt time.Time
}

func (r AckExecutionReceipt) targetProofPayload(operationID string) string {
	return strings.Join([]string{operationID, r.DeviceID, r.SessionID, r.ReceiptID, strconv.FormatInt(r.Revision, 10), r.Digest}, "\x00")
}

// ProofPayload 返回目标端回执的规范化签名载荷，供生产来源校验器复用同一口径。
func (r AckExecutionReceipt) ProofPayload(operationID string) string {
	return r.targetProofPayload(operationID)
}

// CrossDeviceSignaturePrefix 是跨设备身份签名的统一前缀，签发端与校验端共用。
const CrossDeviceSignaturePrefix = "ed25519."

// CrossDeviceError 是目标端执行失败时随回执一起回传的原文错误，消息不得截断或改写。
type CrossDeviceError struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

// CrossDeviceResultEnvelope 是目标端对跨设备命令的统一响应信封：成功与失败都携带
// 目标端签发的回执；失败时 Error 保留原始错误原文。
type CrossDeviceResultEnvelope struct {
	Receipt *AckExecutionReceipt `json:"receipt,omitempty"`
	Status  string               `json:"status,omitempty"`
	Result  json.RawMessage      `json:"result,omitempty"`
	Error   *CrossDeviceError    `json:"error,omitempty"`
}

// SignReceiptProof 用目标端签名器签发回执来源证明。sign 必须返回
// base64.RawURLEncoding 编码的签名文本，本方法只追加统一前缀。
func (r AckExecutionReceipt) SignReceiptProof(operationID string, sign func([]byte) (string, error)) (string, error) {
	if sign == nil {
		return "", fmt.Errorf("%w: 未配置目标端签名器", ErrAckEvidence)
	}
	signature, err := sign([]byte(r.ProofPayload(operationID)))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(signature) == "" {
		return "", fmt.Errorf("%w: 目标端签名器返回空签名", ErrAckEvidence)
	}
	return CrossDeviceSignaturePrefix + signature, nil
}

type AckVisibility struct {
	Surface      string
	RenderDigest string
	Revision     int64
	Visible      bool
	ObservedAt   time.Time
}

type AckTransition struct {
	Stage       AckStage `json:"stage"`
	EvidenceSHA string   `json:"evidenceSha"`
	At          string   `json:"at"`
}

type AckRecord struct {
	OperationID    string
	SpaceID        string
	TargetDeviceID string
	Revision       int64
	Stage          AckStage
	ConfirmedStage AckStage
	Channel        string
	CommandID      string
	ReceiptID      string
	ResultDigest   string
	Surface        string
	RenderDigest   string
	UIVisible      bool
	AutoAdvance    bool
	UnknownReason  string
	History        []AckTransition
	UpdatedAt      time.Time
}

func (r AckRecord) UIState() string {
	switch r.Stage {
	case AckUnknown:
		return "unknown"
	case AckVerified:
		if r.UIVisible {
			return "visible"
		}
		return "pending_render"
	case AckExecuted:
		return "pending_render"
	case AckDispatched:
		return "pending_target"
	default:
		return "pending_transport"
	}
}

type AckStageJournal struct {
	db                 *sql.DB
	ownerKey           string
	mu                 sync.Mutex
	Now                func() time.Time
	VerifyReceiptProof func(operationID string, receipt AckExecutionReceipt) error
}

func (j *AckStageJournal) SetReceiptProofVerifier(verifier func(operationID string, receipt AckExecutionReceipt) error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.VerifyReceiptProof = verifier
}

func NewAckStageJournal(ctx context.Context, db *sql.DB, ownerKey string) (*AckStageJournal, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: db", ErrAckInvalid)
	}
	if strings.TrimSpace(ownerKey) == "" {
		return nil, fmt.Errorf("%w: ownerKey", ErrAckInvalid)
	}
	if _, err := db.ExecContext(ctx, AckStageSchema); err != nil {
		return nil, err
	}
	return &AckStageJournal{db: db, ownerKey: ownerKey}, nil
}

func (j *AckStageJournal) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

func (j *AckStageJournal) load(ctx context.Context, operationID string) (AckRecord, error) {
	var (
		record                 AckRecord
		revision               int64
		uiVisible, autoAdvance int64
		history                string
		updatedAt              string
		stage, confirmed       string
	)
	err := j.db.QueryRowContext(ctx, `SELECT operation_id,space_id,target_device_id,revision,stage,confirmed_stage,
		transport_channel,command_id,receipt_id,result_digest,surface,render_digest,ui_visible,auto_advance,unknown_reason,history,updated_at
		FROM kernel_device_ack_stage WHERE owner_key=? AND operation_id=?`, j.ownerKey, operationID).Scan(
		&record.OperationID, &record.SpaceID, &record.TargetDeviceID, &revision, &stage, &confirmed,
		&record.Channel, &record.CommandID, &record.ReceiptID, &record.ResultDigest, &record.Surface, &record.RenderDigest,
		&uiVisible, &autoAdvance, &record.UnknownReason, &history, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AckRecord{}, fmt.Errorf("%w: %s", ErrAckNotFound, operationID)
	}
	if err != nil {
		return AckRecord{}, err
	}
	record.Revision = revision
	record.Stage = AckStage(stage)
	record.ConfirmedStage = AckStage(confirmed)
	record.UIVisible = uiVisible == 1
	record.AutoAdvance = autoAdvance == 1
	if err := json.Unmarshal([]byte(history), &record.History); err != nil {
		return AckRecord{}, fmt.Errorf("%w: history=%s: %w", ErrAckConflict, history, err)
	}
	parsed, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return AckRecord{}, fmt.Errorf("%w: updatedAt=%s: %w", ErrAckConflict, updatedAt, err)
	}
	record.UpdatedAt = parsed
	return record, nil
}

func (j *AckStageJournal) save(ctx context.Context, record AckRecord) error {
	history, err := json.Marshal(record.History)
	if err != nil {
		return err
	}
	uiVisible := 0
	if record.UIVisible {
		uiVisible = 1
	}
	autoAdvance := 0
	if record.AutoAdvance {
		autoAdvance = 1
	}
	_, err = j.db.ExecContext(ctx, `INSERT INTO kernel_device_ack_stage
		(owner_key,operation_id,space_id,target_device_id,revision,stage,confirmed_stage,transport_channel,command_id,
		 receipt_id,result_digest,surface,render_digest,ui_visible,auto_advance,unknown_reason,history,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(owner_key,operation_id) DO UPDATE SET
		space_id=excluded.space_id,target_device_id=excluded.target_device_id,revision=excluded.revision,
		stage=excluded.stage,confirmed_stage=excluded.confirmed_stage,transport_channel=excluded.transport_channel,
		command_id=excluded.command_id,receipt_id=excluded.receipt_id,result_digest=excluded.result_digest,
		surface=excluded.surface,render_digest=excluded.render_digest,ui_visible=excluded.ui_visible,
		auto_advance=excluded.auto_advance,unknown_reason=excluded.unknown_reason,history=excluded.history,
		updated_at=excluded.updated_at`,
		j.ownerKey, record.OperationID, record.SpaceID, record.TargetDeviceID, record.Revision,
		string(record.Stage), string(record.ConfirmedStage), record.Channel, record.CommandID,
		record.ReceiptID, record.ResultDigest, record.Surface, record.RenderDigest,
		uiVisible, autoAdvance, record.UnknownReason, string(history), record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	return err
}

func ackEvidenceSHA(stage AckStage, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(append([]string{string(stage)}, parts...), "\x00")))
	return hex.EncodeToString(sum[:])
}

func (j *AckStageJournal) appendHistory(record *AckRecord, stage AckStage, evidence string, at time.Time) {
	record.History = append(record.History, AckTransition{Stage: stage, EvidenceSHA: evidence, At: at.UTC().Format(time.RFC3339Nano)})
	record.UpdatedAt = at
}

func (j *AckStageJournal) Accept(ctx context.Context, request AckRequest) (AckRecord, error) {
	missing := make([]string, 0, 4)
	if strings.TrimSpace(request.OperationID) == "" {
		missing = append(missing, "operationId")
	}
	if strings.TrimSpace(request.SpaceID) == "" {
		missing = append(missing, "spaceId")
	}
	if strings.TrimSpace(request.TargetDeviceID) == "" {
		missing = append(missing, "targetDeviceId")
	}
	if request.Revision <= 0 {
		missing = append(missing, "revision")
	}
	if len(missing) > 0 {
		return AckRecord{}, fmt.Errorf("%w: %s", ErrAckInvalid, strings.Join(missing, ","))
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	existing, err := j.load(ctx, request.OperationID)
	if err == nil {
		if existing.SpaceID != request.SpaceID || existing.TargetDeviceID != request.TargetDeviceID || existing.Revision != request.Revision {
			return AckRecord{}, fmt.Errorf("%w: %s 已受理的目标设备或 revision 不同", ErrAckConflict, request.OperationID)
		}
		return existing, nil
	}
	if !errors.Is(err, ErrAckNotFound) {
		return AckRecord{}, err
	}
	now := j.now()
	record := AckRecord{
		OperationID:    request.OperationID,
		SpaceID:        request.SpaceID,
		TargetDeviceID: request.TargetDeviceID,
		Revision:       request.Revision,
		Stage:          AckAccepted,
		ConfirmedStage: AckAccepted,
		AutoAdvance:    true,
	}
	j.appendHistory(&record, AckAccepted, ackEvidenceSHA(AckAccepted, request.SpaceID, request.TargetDeviceID, strconv.FormatInt(request.Revision, 10)), now)
	if err := j.save(ctx, record); err != nil {
		return AckRecord{}, err
	}
	return record, nil
}

func (j *AckStageJournal) AcknowledgeTransport(ctx context.Context, operationID, channel, commandID string) (AckRecord, error) {
	if strings.TrimSpace(channel) == "" || strings.TrimSpace(commandID) == "" {
		return AckRecord{}, fmt.Errorf("%w: channel=%q commandId=%q", ErrAckEvidence, channel, commandID)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	record, err := j.load(ctx, operationID)
	if err != nil {
		return AckRecord{}, err
	}
	if record.Stage == AckUnknown || record.Stage == AckVerified {
		return AckRecord{}, fmt.Errorf("%w: stage=%s", ErrAckSealed, record.Stage)
	}
	evidence := ackEvidenceSHA(AckDispatched, channel, commandID)
	if record.Stage.Rank() >= AckDispatched.Rank() {
		if record.Channel != channel || record.CommandID != commandID {
			return AckRecord{}, fmt.Errorf("%w: %s 传输确认重复但通道或命令不同", ErrAckConflict, operationID)
		}
		return record, nil
	}
	now := j.now()
	record.Stage = AckDispatched
	record.ConfirmedStage = AckDispatched
	record.Channel = channel
	record.CommandID = commandID
	record.UIVisible = false
	j.appendHistory(&record, AckDispatched, evidence, now)
	if err := j.save(ctx, record); err != nil {
		return AckRecord{}, err
	}
	return record, nil
}

func (j *AckStageJournal) MarkExecuted(ctx context.Context, operationID string, receipt AckExecutionReceipt) (AckRecord, error) {
	if strings.TrimSpace(receipt.DeviceID) == "" || strings.TrimSpace(receipt.ReceiptID) == "" || strings.TrimSpace(receipt.Digest) == "" {
		return AckRecord{}, fmt.Errorf("%w: deviceId/receiptId/digest 必填", ErrAckEvidence)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	record, err := j.load(ctx, operationID)
	if err != nil {
		return AckRecord{}, err
	}
	if record.Stage == AckUnknown {
		return AckRecord{}, fmt.Errorf("%w: stage=unknown reason=%s", ErrAckSealed, record.UnknownReason)
	}
	if record.Stage == AckVerified {
		return AckRecord{}, fmt.Errorf("%w: %s -> executed", ErrAckStageBackward, record.Stage)
	}
	if record.Stage == AckAccepted {
		return AckRecord{}, fmt.Errorf("%w: %s 尚无传输确认，执行回执不能凭空出现", ErrAckStageSkipped, operationID)
	}
	if receipt.DeviceID != record.TargetDeviceID {
		return AckRecord{}, fmt.Errorf("%w: receipt device=%s target=%s", ErrAckConflict, receipt.DeviceID, record.TargetDeviceID)
	}
	if receipt.Revision != 0 && receipt.Revision != record.Revision {
		return AckRecord{}, fmt.Errorf("%w: receipt revision=%d accepted=%s", ErrAckConflict, receipt.Revision, strconv.FormatInt(record.Revision, 10))
	}
	if j.VerifyReceiptProof != nil {
		if strings.TrimSpace(receipt.Proof) == "" || strings.TrimSpace(receipt.SessionID) == "" {
			return AckRecord{}, fmt.Errorf("%w: 目标端回执缺少 session/proof", ErrAckEvidence)
		}
		if err := j.VerifyReceiptProof(operationID, receipt); err != nil {
			return AckRecord{}, fmt.Errorf("%w: %w", ErrAckConflict, err)
		}
	}
	evidence := ackEvidenceSHA(AckExecuted, receipt.DeviceID, receipt.SessionID, receipt.ReceiptID, strconv.FormatInt(receipt.Revision, 10), receipt.Digest)
	if record.Stage == AckExecuted {
		if record.ReceiptID != receipt.ReceiptID || record.ResultDigest != receipt.Digest {
			return AckRecord{}, fmt.Errorf("%w: %s 执行回执重复但内容不同", ErrAckConflict, operationID)
		}
		return record, nil
	}
	now := j.now()
	record.Stage = AckExecuted
	record.ConfirmedStage = AckExecuted
	record.ReceiptID = receipt.ReceiptID
	record.ResultDigest = receipt.Digest
	record.UIVisible = false
	j.appendHistory(&record, AckExecuted, evidence, now)
	if err := j.save(ctx, record); err != nil {
		return AckRecord{}, err
	}
	return record, nil
}

func (j *AckStageJournal) MarkVerified(ctx context.Context, operationID string, visibility AckVisibility) (AckRecord, error) {
	if strings.TrimSpace(visibility.Surface) == "" || strings.TrimSpace(visibility.RenderDigest) == "" {
		return AckRecord{}, fmt.Errorf("%w: surface/renderDigest 必填", ErrAckEvidence)
	}
	if !visibility.Visible {
		return AckRecord{}, fmt.Errorf("%w: surface=%s", ErrAckNotVisible, visibility.Surface)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	record, err := j.load(ctx, operationID)
	if err != nil {
		return AckRecord{}, err
	}
	if record.Stage == AckUnknown {
		return AckRecord{}, fmt.Errorf("%w: stage=unknown reason=%s", ErrAckSealed, record.UnknownReason)
	}
	if record.Stage == AckAccepted || record.Stage == AckDispatched {
		return AckRecord{}, fmt.Errorf("%w: %s -> verified 缺少目标端执行回执", ErrAckStageSkipped, record.Stage)
	}
	if visibility.Revision != 0 && visibility.Revision != record.Revision {
		return AckRecord{}, fmt.Errorf("%w: visibility revision=%d accepted=%s", ErrAckConflict, visibility.Revision, strconv.FormatInt(record.Revision, 10))
	}
	evidence := ackEvidenceSHA(AckVerified, visibility.Surface, strconv.FormatInt(visibility.Revision, 10), visibility.RenderDigest)
	if record.Stage == AckVerified {
		if record.Surface != visibility.Surface || record.RenderDigest != visibility.RenderDigest {
			return AckRecord{}, fmt.Errorf("%w: %s 可见性证明重复但内容不同", ErrAckConflict, operationID)
		}
		return record, nil
	}
	now := j.now()
	record.Stage = AckVerified
	record.ConfirmedStage = AckVerified
	record.Surface = visibility.Surface
	record.RenderDigest = visibility.RenderDigest
	record.UIVisible = true
	j.appendHistory(&record, AckVerified, evidence, now)
	if err := j.save(ctx, record); err != nil {
		return AckRecord{}, err
	}
	return record, nil
}

func (j *AckStageJournal) MarkUnknown(ctx context.Context, operationID, reason string) (AckRecord, error) {
	if strings.TrimSpace(reason) == "" {
		return AckRecord{}, fmt.Errorf("%w: reason", ErrAckEvidence)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	record, err := j.load(ctx, operationID)
	if err != nil {
		return AckRecord{}, err
	}
	if record.Stage == AckVerified {
		return AckRecord{}, fmt.Errorf("%w: verified 为终态", ErrAckStageBackward)
	}
	if record.Stage == AckUnknown {
		if record.UnknownReason == reason {
			return record, nil
		}
		return AckRecord{}, fmt.Errorf("%w: %s 已有 unknown 结论 %s", ErrAckConflict, operationID, record.UnknownReason)
	}
	now := j.now()
	record.Stage = AckUnknown
	record.AutoAdvance = false
	record.UIVisible = false
	record.UnknownReason = reason
	j.appendHistory(&record, AckUnknown, ackEvidenceSHA(AckUnknown, reason), now)
	if err := j.save(ctx, record); err != nil {
		return AckRecord{}, err
	}
	return record, nil
}

func (j *AckStageJournal) Record(ctx context.Context, operationID string) (AckRecord, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.load(ctx, operationID)
}
