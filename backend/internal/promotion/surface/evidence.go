//go:build rsi_promote

package surface

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/promotion/core"
)

var ErrRoleCollision = errors.New("提交主体与发布主体不得兼任")

type Receipt struct {
	ReceiptID  string
	Submitter  core.Principal
	GatePassed bool
	Coverage   int
}

type SealedEvidence struct {
	Digest     string
	ReceiptIDs []string
	Submitter  core.Principal
	GatePassed bool
	Coverage   int
}

type Submitter struct {
	Principal core.Principal
}

type Publisher struct {
	Principal core.Principal
}

type RoleBinding struct {
	Submitter core.Principal
	Publisher core.Principal
	Digest    string
}

type Approval struct {
	ApprovalID     string
	Approver       core.Principal
	EvidenceDigest string
	Confirmed      bool
}

type PublishAuthorization struct {
	Allowed    bool
	Digest     string
	ReceiptIDs []string
	Submitter  core.Principal
	Publisher  core.Principal
	Approvals  []string
}

func (s SealedEvidence) Validate() error {
	if strings.TrimSpace(s.Digest) == "" {
		return fmt.Errorf("%w: 证据未密封", core.ErrPromotionEvidence)
	}
	if len(s.ReceiptIDs) == 0 {
		return fmt.Errorf("%w: 密封证据缺少收据", core.ErrPromotionEvidence)
	}
	if err := s.Submitter.Validate(); err != nil {
		return fmt.Errorf("%w: 密封证据提交主体非法", core.ErrPromotionEvidence)
	}
	sorted := append([]string(nil), s.ReceiptIDs...)
	sort.Strings(sorted)
	for index, id := range sorted {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("%w: 密封证据收据为空", core.ErrPromotionEvidence)
		}
		if index > 0 && sorted[index-1] == id {
			return fmt.Errorf("%w: 密封证据收据重复 %s", core.ErrPromotionEvidence, id)
		}
	}
	return nil
}

func SealEvidence(receipts []Receipt) (SealedEvidence, error) {
	if len(receipts) == 0 {
		return SealedEvidence{}, fmt.Errorf("%w: 证据收据为空", core.ErrPromotionEvidence)
	}
	ids := make([]string, 0, len(receipts))
	submitter := core.Principal{}
	gatePassed := true
	coverage := receipts[0].Coverage
	for index, receipt := range receipts {
		id := strings.TrimSpace(receipt.ReceiptID)
		if id == "" {
			return SealedEvidence{}, fmt.Errorf("%w: 第 %d 条收据缺少 ID", core.ErrPromotionEvidence, index+1)
		}
		if err := receipt.Submitter.Validate(); err != nil {
			return SealedEvidence{}, fmt.Errorf("%w: 收据 %s 提交主体非法", core.ErrPromotionEvidence, id)
		}
		if index == 0 {
			submitter = receipt.Submitter
		} else if submitter.ID != receipt.Submitter.ID {
			return SealedEvidence{}, fmt.Errorf("%w: 收据 %s 提交主体与 %s 不一致", core.ErrPromotionEvidence, id, submitter.ID)
		}
		if !receipt.GatePassed {
			gatePassed = false
		}
		if receipt.Coverage < coverage {
			coverage = receipt.Coverage
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for index := 1; index < len(ids); index++ {
		if ids[index-1] == ids[index] {
			return SealedEvidence{}, fmt.Errorf("%w: 收据重复 %s", core.ErrPromotionEvidence, ids[index])
		}
	}
	if coverage < 0 {
		coverage = 0
	}
	digest := core.PromotionDigest(core.PrefixEvidence, append([]string{submitter.ID}, ids...)...)
	return SealedEvidence{
		Digest:     digest,
		ReceiptIDs: ids,
		Submitter:  submitter,
		GatePassed: gatePassed,
		Coverage:   coverage,
	}, nil
}

func BindRoles(submitter Submitter, publisher Publisher) (RoleBinding, error) {
	if err := submitter.Principal.Validate(); err != nil {
		return RoleBinding{}, fmt.Errorf("%w: 提交主体非法", core.ErrPromotionInput)
	}
	if err := publisher.Principal.Validate(); err != nil {
		return RoleBinding{}, fmt.Errorf("%w: 发布主体非法", core.ErrPromotionInput)
	}
	if strings.TrimSpace(submitter.Principal.ID) == strings.TrimSpace(publisher.Principal.ID) {
		return RoleBinding{}, fmt.Errorf("%w: %s", ErrRoleCollision, submitter.Principal.ID)
	}
	return RoleBinding{
		Submitter: submitter.Principal,
		Publisher: publisher.Principal,
		Digest:    core.PromotionDigest("rb:", submitter.Principal.ID, publisher.Principal.ID),
	}, nil
}

func AuthorizePublish(sealed SealedEvidence, publisher Publisher, approvals []Approval) (PublishAuthorization, error) {
	if err := sealed.Validate(); err != nil {
		return PublishAuthorization{}, err
	}
	if err := publisher.Principal.Validate(); err != nil {
		return PublishAuthorization{}, fmt.Errorf("%w: 发布主体非法", core.ErrPromotionInput)
	}
	if strings.TrimSpace(sealed.Submitter.ID) == strings.TrimSpace(publisher.Principal.ID) {
		return PublishAuthorization{}, fmt.Errorf("%w: %s", ErrRoleCollision, publisher.Principal.ID)
	}
	if len(approvals) == 0 {
		return PublishAuthorization{}, fmt.Errorf("%w: 证据 %s", core.ErrPromotionNoApproval, sealed.Digest)
	}
	approvalIDs := make([]string, 0, len(approvals))
	seen := make(map[string]struct{}, len(approvals))
	for index, approval := range approvals {
		id := strings.TrimSpace(approval.ApprovalID)
		if id == "" {
			return PublishAuthorization{}, fmt.Errorf("%w: 第 %d 条审批缺少 ID", core.ErrPromotionInput, index+1)
		}
		if _, ok := seen[id]; ok {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批重复 %s", core.ErrPromotionInput, id)
		}
		seen[id] = struct{}{}
		if err := approval.Approver.Validate(); err != nil {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批 %s 批准主体非法", core.ErrPromotionInput, id)
		}
		if !approval.Confirmed {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批 %s 未确认", core.ErrPromotionNoApproval, id)
		}
		if approval.Approver.Type == core.PrincipalCandidate {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批 %s 由候选批准", core.ErrPromotionSelfApproval, id)
		}
		if strings.TrimSpace(approval.Approver.ID) == strings.TrimSpace(sealed.Submitter.ID) {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批 %s 由提交主体批准", core.ErrPromotionSelfApproval, id)
		}
		if strings.TrimSpace(approval.EvidenceDigest) != sealed.Digest {
			return PublishAuthorization{}, fmt.Errorf("%w: 审批 %s 绑定摘要 %s 与证据 %s 不一致", core.ErrPromotionEvidence, id, approval.EvidenceDigest, sealed.Digest)
		}
		approvalIDs = append(approvalIDs, id)
	}
	sort.Strings(approvalIDs)
	return PublishAuthorization{
		Allowed:    true,
		Digest:     sealed.Digest,
		ReceiptIDs: append([]string(nil), sealed.ReceiptIDs...),
		Submitter:  sealed.Submitter,
		Publisher:  publisher.Principal,
		Approvals:  approvalIDs,
	}, nil
}
