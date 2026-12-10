package acquisition

import (
	"github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

type AcquisitionContext struct {
	Source string `json:"source,omitempty"`
}

type AcquisitionRequest struct {
	Query        string                      `json:"query,omitempty"`
	SourceURI    string                      `json:"sourceUri,omitempty"`
	Install      *CandidateInstallDescriptor `json:"install,omitempty"`
	ExtensionID  string                      `json:"extensionId,omitempty"`
	Version      string                      `json:"version,omitempty"`
	CapabilityID capability.CapabilityID     `json:"capabilityId"`

	RequestedCandidateID string `json:"candidateId,omitempty"`

	SpaceID runtimeidentity.SpaceID `json:"spaceId"`

	ExecContext *execution.ExecutionContext `json:"-"`

	Description string `json:"description,omitempty"`
	Intent      string `json:"intent,omitempty"`

	PreferredKinds []CandidateKind `json:"preferredKinds,omitempty"`

	PreferredPlacement capability.ProviderPlacement `json:"preferredPlacement,omitempty"`
	RequiredPlacement  capability.ProviderPlacement `json:"requiredPlacement,omitempty"`

	PreferredDeviceID runtimeidentity.DeviceID `json:"preferredDeviceID,omitempty"`
	RequiredDeviceID  runtimeidentity.DeviceID `json:"requiredDeviceID,omitempty"`

	PreferredRuntimeID runtimeidentity.RuntimeID `json:"preferredRuntimeID,omitempty"`
	RequiredRuntimeID  runtimeidentity.RuntimeID `json:"requiredRuntimeID,omitempty"`

	AllowGeneratedSkill bool `json:"allowGeneratedSkill"`
	AutoInstallAllowed  bool `json:"autoInstallAllowed"`

	// Provisioning carries a caller-declared candidate specification that must
	// be built, independently verified, published and bound through the single
	// authoritative acquisition lifecycle. It is nil for normal discovery-based
	// acquisitions, which keep the existing search/install path unchanged.
	Provisioning *CandidateProvisioningSpec `json:"provisioning,omitempty"`

	Context AcquisitionContext `json:"context,omitempty"`
}

func (r AcquisitionRequest) HasPlacementConstraint() bool {
	return r.RequiredPlacement != "" || r.RequiredDeviceID != "" || r.PreferredRuntimeID != ""
}

func (r AcquisitionRequest) WantsDevice() bool {
	return r.RequiredPlacement == capability.ProviderPlacementDevice ||
		r.RequiredDeviceID != ""
}

func (r AcquisitionRequest) ConversationID() string {
	if r.ExecContext != nil {
		return r.ExecContext.ConversationID
	}
	return ""
}
