//go:build rsi_chain

package acquisition

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const ChainCoreIdentity = "core"

var (
	ErrChainInvalid        = errors.New("acquisition: creation chain input invalid")
	ErrChainNoEvaluation   = errors.New("acquisition: publish request requires an evaluation receipt")
	ErrChainReceiptStale   = errors.New("acquisition: evaluation receipt does not cover this artifact")
	ErrChainCorePublish    = errors.New("acquisition: core cannot publish its own artifact")
	ErrChainSelfVerify     = errors.New("acquisition: author cannot verify its own artifact")
	ErrChainDuplicate      = errors.New("acquisition: publish request already exists")
	ErrChainNotFound       = errors.New("acquisition: publish request not found")
	ErrChainCanceled       = errors.New("acquisition: publish request canceled")
	ErrChainVersionMissing = errors.New("acquisition: rollback version not found")
)

type EvaluationReceipt struct {
	ArtifactKey    string
	ArtifactDigest string
	VerifierID     string
	Cases          int
	PassedCases    int
	NegativeCases  int
	IssuedAt       time.Time
}

func (r EvaluationReceipt) Passed() bool {
	return r.Cases > 0 && r.PassedCases == r.Cases && r.NegativeCases > 0
}

type ArtifactRef struct {
	Key      string
	AuthorID string
	Digest   string
}

type Approval struct {
	ApproverID string
	ApprovedAt time.Time
}

type PublishState string

const (
	PublishPending   PublishState = "pending"
	PublishPublished PublishState = "published"
	PublishCanceled  PublishState = "canceled"
)

type PublishRequest struct {
	ID          string
	Artifact    ArtifactRef
	Receipt     EvaluationReceipt
	Approval    Approval
	State       PublishState
	RequestedAt time.Time
	PublisherID string
	PublishedAt time.Time
}

type ArtifactVersion struct {
	Version string
	Digest  string
}

type CreationChain struct {
	requests map[string]*PublishRequest
	versions map[string][]ArtifactVersion
	now      func() time.Time
	seq      int
}

func NewCreationChain() *CreationChain {
	return &CreationChain{
		requests: make(map[string]*PublishRequest),
		versions: make(map[string][]ArtifactVersion),
		now:      time.Now,
	}
}

func (c *CreationChain) RecordVersion(key, version, digest string) error {
	if strings.TrimSpace(key) == "" || strings.TrimSpace(version) == "" || strings.TrimSpace(digest) == "" {
		return fmt.Errorf("%w: version record needs key, version and digest", ErrChainInvalid)
	}
	for _, existing := range c.versions[key] {
		if existing.Version == version {
			if existing.Digest == digest {
				return nil
			}
			return fmt.Errorf("%w: version=%s already binds another digest", ErrChainInvalid, version)
		}
	}
	c.versions[key] = append(c.versions[key], ArtifactVersion{Version: version, Digest: digest})
	return nil
}

func (c *CreationChain) Request(ctx context.Context, artifact ArtifactRef, receipt EvaluationReceipt, approval Approval) (PublishRequest, error) {
	if err := ctx.Err(); err != nil {
		return PublishRequest{}, err
	}
	if strings.TrimSpace(artifact.Key) == "" || strings.TrimSpace(artifact.AuthorID) == "" || strings.TrimSpace(artifact.Digest) == "" {
		return PublishRequest{}, fmt.Errorf("%w: incomplete artifact reference", ErrChainInvalid)
	}
	if receipt.ArtifactKey == "" || receipt.VerifierID == "" {
		return PublishRequest{}, fmt.Errorf("%w: missing evaluation receipt", ErrChainNoEvaluation)
	}
	if receipt.ArtifactKey != artifact.Key || receipt.ArtifactDigest != artifact.Digest {
		return PublishRequest{}, fmt.Errorf("%w: artifact=%s receipt=%s/%s", ErrChainReceiptStale, artifact.Key, receipt.ArtifactKey, receipt.ArtifactDigest)
	}
	if !receipt.Passed() {
		return PublishRequest{}, fmt.Errorf("%w: cases=%d passed=%d negative=%d", ErrChainNoEvaluation, receipt.Cases, receipt.PassedCases, receipt.NegativeCases)
	}
	if receipt.VerifierID == artifact.AuthorID {
		return PublishRequest{}, fmt.Errorf("%w: actor=%s", ErrChainSelfVerify, artifact.AuthorID)
	}
	if strings.TrimSpace(approval.ApproverID) == "" {
		return PublishRequest{}, fmt.Errorf("%w: approval is empty", ErrChainInvalid)
	}
	if approval.ApproverID == ChainCoreIdentity {
		return PublishRequest{}, fmt.Errorf("%w: approver=%s", ErrChainCorePublish, approval.ApproverID)
	}
	for _, existing := range c.requests {
		if existing.Artifact.Key == artifact.Key && existing.Artifact.Digest == artifact.Digest && existing.State != PublishCanceled {
			return PublishRequest{}, fmt.Errorf("%w: artifact=%s digest=%s", ErrChainDuplicate, artifact.Key, artifact.Digest)
		}
	}
	c.seq++
	request := PublishRequest{
		ID:          fmt.Sprintf("req-%d", c.seq),
		Artifact:    artifact,
		Receipt:     receipt,
		Approval:    approval,
		State:       PublishPending,
		RequestedAt: c.now().UTC(),
	}
	c.requests[request.ID] = &request
	return request, nil
}

func (c *CreationChain) Publish(ctx context.Context, requestID, publisherID string) (PublishRequest, error) {
	if err := ctx.Err(); err != nil {
		return PublishRequest{}, err
	}
	request, found := c.requests[requestID]
	if !found {
		return PublishRequest{}, fmt.Errorf("%w: id=%s", ErrChainNotFound, requestID)
	}
	if request.State == PublishCanceled {
		return PublishRequest{}, fmt.Errorf("%w: id=%s", ErrChainCanceled, requestID)
	}
	if request.State == PublishPublished {
		return *request, nil
	}
	if publisherID == ChainCoreIdentity {
		return PublishRequest{}, fmt.Errorf("%w: publisher=%s", ErrChainCorePublish, publisherID)
	}
	if strings.TrimSpace(publisherID) == "" {
		return PublishRequest{}, fmt.Errorf("%w: publisher is empty", ErrChainInvalid)
	}
	if !request.Receipt.Passed() {
		return PublishRequest{}, fmt.Errorf("%w: receipt regressed", ErrChainNoEvaluation)
	}
	request.State = PublishPublished
	request.PublisherID = publisherID
	request.PublishedAt = c.now().UTC()
	return *request, nil
}

func (c *CreationChain) Cancel(requestID, actorID string) error {
	request, found := c.requests[requestID]
	if !found {
		return fmt.Errorf("%w: id=%s", ErrChainNotFound, requestID)
	}
	if request.State == PublishPublished {
		return fmt.Errorf("%w: id=%s already published", ErrChainInvalid, requestID)
	}
	request.State = PublishCanceled
	request.PublisherID = actorID
	return nil
}

func (c *CreationChain) Lookup(requestID string) (PublishRequest, bool) {
	request, found := c.requests[requestID]
	if !found {
		return PublishRequest{}, false
	}
	return *request, true
}

func (c *CreationChain) Rollback(key, version string) (ArtifactVersion, error) {
	versions, found := c.versions[key]
	if !found {
		return ArtifactVersion{}, fmt.Errorf("%w: key=%s version=%s", ErrChainVersionMissing, key, version)
	}
	for _, candidate := range versions {
		if candidate.Version == version {
			return candidate, nil
		}
	}
	return ArtifactVersion{}, fmt.Errorf("%w: key=%s version=%s", ErrChainVersionMissing, key, version)
}

func (c *CreationChain) Versions(key string) []ArtifactVersion {
	versions := append([]ArtifactVersion(nil), c.versions[key]...)
	sort.Slice(versions, func(left, right int) bool { return versions[left].Version < versions[right].Version })
	return versions
}
