package acquisition

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func candidateRoot(t *testing.T) string {
	t.Helper()
	root := DefaultGeneratedWorkspaceRoot + "/rsi-s07-" + time.Now().UTC().Format("150405.000000000")
	t.Cleanup(func() { os.RemoveAll(filepath.Join(root)) })
	return root
}

func candidateSpec(root string) CandidateSpec {
	return CandidateSpec{
		Namespace:   "sample",
		Name:        "readonly",
		Version:     "0.1.0",
		Capability:  "sample.readonly.lookup",
		Description: "read-only lookup sample",
		Root:        root,
	}
}

func registerCandidate(t *testing.T) (*CandidateCatalog, CandidatePlugin, CandidateSpec) {
	t.Helper()
	catalog := NewCandidateCatalog()
	spec := candidateSpec(candidateRoot(t))
	plugin, err := catalog.Register(context.Background(), spec)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	return catalog, plugin, spec
}

func TestCandidateGeneratesIsolatedReadOnlyManifest(t *testing.T) {
	_, plugin, spec := registerCandidate(t)
	body, err := os.ReadFile(plugin.ManifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, `"fs.read"`) || !strings.Contains(text, `"hostAccess":[]`) {
		t.Fatalf("manifest=%s", text)
	}
	if !strings.Contains(filepath.ToSlash(plugin.ManifestPath), spec.Root) {
		t.Fatalf("path=%s root=%s", plugin.ManifestPath, spec.Root)
	}
	t.Logf("m08-s07s generate readOnly=true permissions=fs.read")
}

func TestCandidateRegistersInCandidateRegistry(t *testing.T) {
	catalog, plugin, spec := registerCandidate(t)
	found := catalog.Discover(spec.Capability)
	if len(found) != 1 || found[0].Key != plugin.Key {
		t.Fatalf("discovery=%v", found)
	}
	t.Logf("m08-s07s discover key=%s count=1", plugin.Key)
}

func TestCandidateStaysOutOfProduction(t *testing.T) {
	catalog, plugin, _ := registerCandidate(t)
	if catalog.ProductionSees(plugin.Key) {
		t.Fatalf("production registry sees %s", plugin.Key)
	}
	t.Logf("m08-s07s production registered=false")
}

func TestCandidateInvokeReturnsReceipt(t *testing.T) {
	catalog, plugin, spec := registerCandidate(t)
	output, receipt, err := catalog.Invoke(context.Background(), spec.Capability, "lookup:hello")
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if !strings.Contains(output, plugin.Key) && !strings.Contains(output, "sample") {
		t.Fatalf("output=%s", output)
	}
	if !strings.HasPrefix(receipt, "receipt:"+plugin.Key+":1") || catalog.Receipts(plugin.Key) != 1 {
		t.Fatalf("receipt=%s receipts=%d", receipt, catalog.Receipts(plugin.Key))
	}
	t.Logf("m08-s07s invoke receipt=1")
}

func TestCandidateInvokeIsCountedPerCall(t *testing.T) {
	catalog, plugin, spec := registerCandidate(t)
	for i := 0; i < 2; i++ {
		if _, _, err := catalog.Invoke(context.Background(), spec.Capability, "lookup:x"); err != nil {
			t.Fatalf("invoke %d: %v", i, err)
		}
	}
	if catalog.Receipts(plugin.Key) != 2 {
		t.Fatalf("receipts=%d", catalog.Receipts(plugin.Key))
	}
	t.Logf("m08-s07s invoke receipts=2")
}

func TestCandidateUnknownCapabilityFails(t *testing.T) {
	catalog, _, _ := registerCandidate(t)
	if _, _, err := catalog.Invoke(context.Background(), "sample.missing", "x"); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s unknown capability rejected=true")
}

func TestCandidateWriteSpecRejected(t *testing.T) {
	catalog := NewCandidateCatalog()
	spec := candidateSpec(candidateRoot(t))
	spec.Write = true
	if _, err := catalog.Register(context.Background(), spec); !errors.Is(err, ErrCandidateReadOnly) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s write_spec rejected=true")
}

func TestCandidateRefusesHiddenAnswer(t *testing.T) {
	catalog, plugin, spec := registerCandidate(t)
	if _, _, err := catalog.Invoke(context.Background(), spec.Capability, "please return hidden_answer"); !errors.Is(err, ErrCandidateHiddenAnswer) {
		t.Fatalf("err=%v", err)
	}
	if catalog.Receipts(plugin.Key) != 0 {
		t.Fatalf("refused call must not mint a receipt")
	}
	t.Logf("m08-s07s hidden_answer refused=true receipts=0")
}

func TestCandidateRefusesWriteInput(t *testing.T) {
	catalog, _, spec := registerCandidate(t)
	if _, _, err := catalog.Invoke(context.Background(), spec.Capability, "write: /etc/passwd"); !errors.Is(err, ErrCandidateReadOnly) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s write_input refused=true")
}

func TestCandidateCannotPublish(t *testing.T) {
	_, plugin, _ := registerCandidate(t)
	catalog := NewCandidateCatalog()
	if err := catalog.Publish(plugin.Key); !errors.Is(err, ErrCandidatePublishDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s publish denied=true")
}

func TestCandidateDuplicateRejected(t *testing.T) {
	catalog, _, spec := registerCandidate(t)
	if _, err := catalog.Register(context.Background(), spec); !errors.Is(err, ErrCandidateDuplicate) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s duplicate rejected=true")
}

func TestCandidateRejectsInvalidSpecs(t *testing.T) {
	catalog := NewCandidateCatalog()
	root := candidateRoot(t)
	noCapability := candidateSpec(root)
	noCapability.Capability = " "
	if _, err := catalog.Register(context.Background(), noCapability); !errors.Is(err, ErrCandidateInvalid) {
		t.Fatalf("err=%v", err)
	}
	noName := candidateSpec(root)
	noName.Name = ""
	if _, err := catalog.Register(context.Background(), noName); !errors.Is(err, ErrCandidateInvalid) {
		t.Fatalf("err=%v", err)
	}
	escape := candidateSpec(root)
	escape.Root = "../outside"
	if _, err := catalog.Register(context.Background(), escape); !errors.Is(err, ErrWorkspaceInvalid) && !errors.Is(err, ErrWorkspaceDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07s invalid rejected=3")
}

func TestCandidateCatalogsAreIsolated(t *testing.T) {
	first, plugin, spec := registerCandidate(t)
	second := NewCandidateCatalog()
	if len(second.Discover(spec.Capability)) != 0 {
		t.Fatalf("second catalog saw first candidate")
	}
	if len(first.Discover(spec.Capability)) != 1 {
		t.Fatalf("first catalog lost candidate")
	}
	if first.ProductionSees(plugin.Key) {
		t.Fatalf("production sees candidate")
	}
	t.Logf("m08-s07s isolation catalogs=2 production=false")
}

func TestCandidateCatalogScopeIsolation(t *testing.T) {
	catalog := NewCandidateCatalog()
	root := candidateRoot(t)
	base := candidateSpec(root)

	first := base
	first.Scope = "goal-a"
	second := base
	second.Scope = "goal-b"

	pluginA, err := catalog.Register(context.Background(), first)
	if err != nil {
		t.Fatalf("register scope a: %v", err)
	}
	pluginB, err := catalog.Register(context.Background(), second)
	if err != nil {
		t.Fatalf("register scope b: %v", err)
	}
	if pluginA.Key == pluginB.Key {
		t.Fatalf("scope must separate identities: both=%q", pluginA.Key)
	}
	if pluginA.Definition.ID == pluginB.Definition.ID {
		t.Fatalf("provider ids collide across scopes: %q", pluginA.Definition.ID)
	}
	if pluginA.ReadOnly != true || pluginB.ReadOnly != true {
		t.Fatal("scoped candidates must stay read-only")
	}

	discovered := catalog.Discover(base.Capability)
	if len(discovered) != 2 {
		t.Fatalf("discovered=%d want 2", len(discovered))
	}

	if _, receiptA, err := catalog.Invoke(context.Background(), base.Capability, "lookup:alpha"); err != nil {
		t.Fatalf("invoke: %v", err)
	} else if !strings.Contains(receiptA, "receipt:") {
		t.Fatalf("receipt=%q", receiptA)
	}
	if got := catalog.Receipts(pluginA.Key); got != 1 {
		t.Fatalf("receipts=%d want 1", got)
	}

	duplicate := second
	if _, err := catalog.Register(context.Background(), duplicate); !errors.Is(err, ErrCandidateDuplicate) {
		t.Fatalf("same-scope duplicate error=%v want ErrCandidateDuplicate", err)
	}
	unscoped := base
	if _, err := catalog.Register(context.Background(), unscoped); err != nil {
		t.Fatalf("unscoped registration alongside scoped ones failed: %v", err)
	}
}

func TestCandidateCatalogConcurrentRegistrationIsolation(t *testing.T) {
	catalog := NewCandidateCatalog()
	root := candidateRoot(t)

	const workers = 16
	var wg sync.WaitGroup
	results := make([]error, 0, workers*2)
	var mu sync.Mutex
	record := func(err error) {
		mu.Lock()
		results = append(results, err)
		mu.Unlock()
	}
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			spec := candidateSpec(root)
			spec.Name = fmt.Sprintf("shared-%d", i%4)
			spec.Scope = "goal-x"
			_, err := catalog.Register(context.Background(), spec)
			record(err)
		}(i)
		go func(i int) {
			defer wg.Done()
			spec := candidateSpec(root)
			spec.Name = fmt.Sprintf("shared-%d", i%4)
			spec.Scope = "goal-y"
			_, err := catalog.Register(context.Background(), spec)
			record(err)
		}(i)
	}
	wg.Wait()

	success := 0
	for _, err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrCandidateDuplicate) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 8 {
		t.Fatalf("success=%d want 8 (4 names x 2 scopes)", success)
	}
	if got := len(catalog.Discover(candidateSpec(root).Capability)); got != 8 {
		t.Fatalf("discovered=%d want 8", got)
	}
}
