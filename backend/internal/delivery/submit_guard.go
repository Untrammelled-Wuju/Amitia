package delivery

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	applog "github.com/u-ai/backend/log"
	"github.com/u-ai/backend/internal/securityaudit"
	amitialog "log"
)

const (
	MaxSubmitTextBytes      = 8 * 1024
	DefaultSubmitRateLimit  = 30
	DefaultSubmitRateWindow = time.Minute
)

type SubmitAuditEvent struct {
	SpaceID       string `json:"spaceId"`
	DeviceID      string `json:"deviceId"`
	PrincipalType string `json:"principalType"`
	AuthMethod    string `json:"authMethod"`
	Channel       string `json:"channel"`
	PeerID        string `json:"peerId"`
	InteractionID string `json:"interactionId"`
	MessageID     string `json:"messageId"`
	Outcome       string `json:"outcome"`
	ReasonCode    string `json:"reasonCode"`
	Inserted      bool   `json:"inserted"`
}

type SubmitAuditSink interface {
	RecordChannelSubmit(event SubmitAuditEvent) error
}

type LogSubmitAuditSink struct{}

func NewLogSubmitAuditSink() *LogSubmitAuditSink { return &LogSubmitAuditSink{} }

func (s *LogSubmitAuditSink) RecordChannelSubmit(event SubmitAuditEvent) error {
	applog.WithFields(map[string]interface{}{
		"event":         "channel.submit",
		"spaceId":       event.SpaceID,
		"deviceId":      event.DeviceID,
		"principalType": event.PrincipalType,
		"authMethod":    event.AuthMethod,
		"channel":       event.Channel,
		"peerId":        event.PeerID,
		"interactionId": event.InteractionID,
		"messageId":     event.MessageID,
		"outcome":       event.Outcome,
		"reasonCode":    event.ReasonCode,
		"inserted":      event.Inserted,
	}).Info("channel submit")
	return nil
}

type SecurityAuditSubmitSink struct {
	repo *securityaudit.Repository
}

func NewSecurityAuditSubmitSink(repo *securityaudit.Repository) *SecurityAuditSubmitSink {
	return &SecurityAuditSubmitSink{repo: repo}
}

func (s *SecurityAuditSubmitSink) RecordChannelSubmit(event SubmitAuditEvent) error {
	if s.repo == nil {
		return fmt.Errorf("安全审计仓库未配置")
	}
	outcome := event.Outcome
	severity := "info"
	switch outcome {
	case "success":
		severity = "info"
	case "denied":
		severity = "warning"
	case "error":
		severity = "error"
	default:
		outcome = "unknown"
		severity = "warning"
	}
	details, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return s.repo.Insert(&securityaudit.AuditEvent{
		EventType:     "channel.submit",
		Severity:      severity,
		Outcome:       outcome,
		SpaceID:       event.SpaceID,
		DeviceID:      event.DeviceID,
		PrincipalType: event.PrincipalType,
		AuthMethod:    event.AuthMethod,
		ReasonCode:    event.ReasonCode,
		DetailsJSON:   string(details),
		OccurredAt:    time.Now().UTC().Format(time.RFC3339Nano),
	})
}

type rateBucket struct {
	tokens float64
	last   time.Time
}

type SpaceChannelRateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	bucket map[string]*rateBucket
}

func NewSpaceChannelRateLimiter(limit int, window time.Duration) *SpaceChannelRateLimiter {
	if limit <= 0 {
		limit = DefaultSubmitRateLimit
	}
	if window <= 0 {
		window = DefaultSubmitRateWindow
	}
	return &SpaceChannelRateLimiter{
		limit:  limit,
		window: window,
		bucket: make(map[string]*rateBucket),
	}
}

func (l *SpaceChannelRateLimiter) Allow(spaceID, channel string) bool {
	return l.AllowAt(spaceID, channel, time.Now())
}

func (l *SpaceChannelRateLimiter) AllowAt(spaceID, channel string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := spaceID + "\x00" + channel
	bucket, ok := l.bucket[key]
	if !ok {
		bucket = &rateBucket{tokens: float64(l.limit), last: now}
		l.bucket[key] = bucket
	}
	elapsed := now.Sub(bucket.last)
	if elapsed < 0 {
		elapsed = 0
	}
	refill := elapsed.Seconds() / l.window.Seconds() * float64(l.limit)
	bucket.tokens += refill
	if bucket.tokens > float64(l.limit) {
		bucket.tokens = float64(l.limit)
	}
	bucket.last = now
	if bucket.tokens < 1 {
		return false
	}
	bucket.tokens--
	return true
}

func auditFailure(err error) {
	if err != nil {
		amitialog.Printf("[original-error] %v", err)
	}
}
