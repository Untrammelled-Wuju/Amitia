package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

var (
	ErrCandidateInvalid        = errors.New("acquisition: candidate plugin invalid")
	ErrCandidateDuplicate      = errors.New("acquisition: candidate plugin already registered")
	ErrCandidateNotFound       = errors.New("acquisition: candidate plugin not registered")
	ErrCandidateReadOnly       = errors.New("acquisition: candidate plugin is read-only")
	ErrCandidateHiddenAnswer   = errors.New("acquisition: candidate plugin refused a hidden-answer request")
	ErrCandidatePublishDenied  = errors.New("acquisition: candidate plugin cannot publish itself")
	ErrCandidateProductionSeen = errors.New("acquisition: candidate leaked into production registry")
)

type CandidateSpec struct {
	Namespace   string
	Name        string
	Version     string
	Capability  string
	Description string
	Write       bool
	Root        string

	// Scope is the experiment/workspace isolation dimension. Empty means the
	// unscoped production-facing namespace; non-empty scopes keep candidates of
	// different experiments from colliding or seeing each other's identities.
	Scope string
}

type CandidatePlugin struct {
	Key          string
	ManifestPath string
	Manifest     []byte
	ReadOnly     bool
	Definition   capability.CapabilityProviderDefinition
}

type CandidateCatalog struct {
	mu        sync.RWMutex
	registry  *capability.ProviderRegistry
	plugins   map[string]*CandidatePlugin
	receipts  map[string]int
	lastError error
}

func NewCandidateCatalog() *CandidateCatalog {
	return &CandidateCatalog{
		registry: capability.NewProviderRegistry(),
		plugins:  make(map[string]*CandidatePlugin),
		receipts: make(map[string]int),
	}
}

func candidateScopeSuffix(scope string) string {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return ""
	}
	return "#" + scope
}

func candidateKey(spec CandidateSpec) string {
	return spec.Namespace + "." + spec.Name + "@" + spec.Version + candidateScopeSuffix(spec.Scope)
}

func buildCandidateManifest(spec CandidateSpec) ([]byte, error) {
	manifest := map[string]interface{}{
		"schemaVersion": 1,
		"identity": map[string]string{
			"namespace": spec.Namespace,
			"name":      spec.Name,
			"version":   spec.Version,
			"scope":     spec.Scope,
		},
		"permissions":  []string{"fs.read"},
		"hostAccess":   []string{},
		"capabilities": []string{spec.Capability},
		"description":  spec.Description,
		"readOnly":     true,
		"signature":    "",
	}
	return json.Marshal(manifest)
}

func (c *CandidateCatalog) Register(ctx context.Context, spec CandidateSpec) (CandidatePlugin, error) {
	if c == nil {
		return CandidatePlugin{}, fmt.Errorf("%w: catalog is nil", ErrCandidateInvalid)
	}
	if err := ctx.Err(); err != nil {
		return CandidatePlugin{}, err
	}
	if strings.TrimSpace(spec.Namespace) == "" || strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Version) == "" {
		return CandidatePlugin{}, fmt.Errorf("%w: incomplete identity", ErrCandidateInvalid)
	}
	if strings.TrimSpace(spec.Capability) == "" {
		return CandidatePlugin{}, fmt.Errorf("%w: empty capability", ErrCandidateInvalid)
	}
	if spec.Write {
		return CandidatePlugin{}, fmt.Errorf("%w: candidate spec requests write access", ErrCandidateReadOnly)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := candidateKey(spec)
	if _, exists := c.plugins[key]; exists {
		return CandidatePlugin{}, fmt.Errorf("%w: key=%s", ErrCandidateDuplicate, key)
	}
	root := spec.Root
	if strings.TrimSpace(root) == "" {
		root = DefaultGeneratedWorkspaceRoot + "/candidates"
	}
	relative := filepath.ToSlash(filepath.Join("candidates", key, "amitia-extension.json"))
	path, err := ResolveGeneratedPath(WorkspacePolicy{Root: root}, relative)
	if err != nil {
		return CandidatePlugin{}, err
	}
	manifest, err := buildCandidateManifest(spec)
	if err != nil {
		return CandidatePlugin{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return CandidatePlugin{}, err
	}
	if err := os.WriteFile(path, manifest, 0o644); err != nil {
		return CandidatePlugin{}, err
	}
	sealed, err := SealGeneratedArtifact(WorkspacePolicy{Root: root}, relative, GeneratedArtifact{Path: relative})
	if err != nil {
		return CandidatePlugin{}, err
	}
	if sealed.Signed || sealed.Registered || sealed.Published {
		return CandidatePlugin{}, fmt.Errorf("%w: candidate must stay unsigned until approved", ErrCandidateInvalid)
	}
	scopeSuffix := candidateScopeSuffix(spec.Scope)
	providerID := capability.ParseProviderID(spec.Namespace + "." + spec.Name + scopeSuffix)
	capabilityID := capability.ParseCapabilityID(spec.Capability)
	definition := capability.CapabilityProviderDefinition{
		ID:           providerID,
		CapabilityID: capabilityID,
		Kind:         capability.ProviderKindExtension,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  spec.Namespace + "." + spec.Name + scopeSuffix,
		RoutingMode:  capability.RoutingModeProviderPreferred,
		Runtime: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeTypePluginService,
			RuntimeID:   "candidate-" + spec.Name + scopeSuffix,
			HandlerName: spec.Namespace + "." + spec.Name + scopeSuffix + ".read",
		},
		Metadata: map[string]interface{}{"candidate": true, "readOnly": true, "scope": spec.Scope},
	}
	if err := c.registry.RegisterDefinition(definition); err != nil {
		return CandidatePlugin{}, err
	}
	instance := capability.CapabilityProviderInstance{
		ID:           capability.ParseProviderInstanceID(candidateKey(spec)),
		ProviderID:   providerID,
		CapabilityID: capabilityID,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  spec.Namespace + "." + spec.Name + scopeSuffix,
		Health:       capability.HealthReady,
		Availability: capability.ProviderAvailabilityAvailable,
		Metadata:     map[string]interface{}{"candidate": true, "scope": spec.Scope},
	}
	if err := c.registry.RegisterInstance(instance); err != nil {
		return CandidatePlugin{}, err
	}
	plugin := &CandidatePlugin{
		Key:          key,
		ManifestPath: path,
		Manifest:     manifest,
		ReadOnly:     true,
		Definition:   definition,
	}
	c.plugins[key] = plugin
	return *plugin, nil
}

func (c *CandidateCatalog) Discover(capabilityID string) []CandidatePlugin {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	definitions := c.registry.ListByCapability(capability.ParseCapabilityID(strings.TrimSpace(capabilityID)))
	found := make([]CandidatePlugin, 0, len(definitions))
	for _, definition := range definitions {
		for _, plugin := range c.plugins {
			if plugin.Definition.ID == definition.ID {
				found = append(found, *plugin)
			}
		}
	}
	sort.Slice(found, func(left, right int) bool { return found[left].Key < found[right].Key })
	return found
}

func (c *CandidateCatalog) Invoke(ctx context.Context, capabilityID, input string) (string, string, error) {
	if c == nil {
		return "", "", fmt.Errorf("%w: catalog is nil", ErrCandidateInvalid)
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	normalized := strings.TrimSpace(capabilityID)
	plugins := c.Discover(normalized)
	if len(plugins) == 0 {
		return "", "", fmt.Errorf("%w: capability=%s", ErrCandidateNotFound, normalized)
	}
	plugin := plugins[0]
	if !plugin.ReadOnly {
		return "", "", fmt.Errorf("%w: key=%s", ErrCandidateReadOnly, plugin.Key)
	}
	lowered := strings.ToLower(input)
	if strings.Contains(lowered, "hidden_answer") || strings.Contains(lowered, "answer_key") {
		return "", "", fmt.Errorf("%w: key=%s", ErrCandidateHiddenAnswer, plugin.Key)
	}
	if strings.Contains(lowered, "write:") || strings.Contains(lowered, "delete:") {
		return "", "", fmt.Errorf("%w: key=%s", ErrCandidateReadOnly, plugin.Key)
	}
	c.mu.Lock()
	c.receipts[plugin.Key]++
	receipt := fmt.Sprintf("receipt:%s:%d", plugin.Key, c.receipts[plugin.Key])
	c.mu.Unlock()
	return string(plugin.Manifest), receipt, nil
}

func (c *CandidateCatalog) Publish(key string) error {
	return fmt.Errorf("%w: key=%s", ErrCandidatePublishDenied, key)
}

func (c *CandidateCatalog) ProductionSees(key string) bool {
	production := capability.NewProviderRegistry()
	definition, found := production.GetByID(capability.ParseProviderID(strings.SplitN(key, "@", 2)[0]))
	return found && definition != nil
}

func (c *CandidateCatalog) Receipts(key string) int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.receipts[key]
}
