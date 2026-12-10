package kernel

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

const ReleaseSigningKeysEnv = "AMITIA_RELEASE_SIGNING_KEYS"

type releaseSigningKeyEnvEntry struct {
	ID     string `json:"id"`
	Public string `json:"public"`
	Private string `json:"private"`
}

// LoadReleaseSigningKeysFromEnv reads trusted ed25519 signing keys from
// AMITIA_RELEASE_SIGNING_KEYS (JSON array with base64 key material). It never
// generates keys at runtime: an unset variable means no release authority is
// configured and publication fails closed. Parse errors are returned verbatim
// so a misconfigured deployment cannot silently run without an authority.
func LoadReleaseSigningKeysFromEnv() ([]acquisition.SigningKey, error) {
	raw := strings.TrimSpace(os.Getenv(ReleaseSigningKeysEnv))
	if raw == "" {
		return nil, nil
	}
	var entries []releaseSigningKeyEnvEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, fmt.Errorf("kernel: decode %s: %w", ReleaseSigningKeysEnv, err)
	}
	keys := make([]acquisition.SigningKey, 0, len(entries))
	for _, entry := range entries {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			return nil, fmt.Errorf("kernel: %s entry has empty id", ReleaseSigningKeysEnv)
		}
		public, err := base64.StdEncoding.DecodeString(strings.TrimSpace(entry.Public))
		if err != nil {
			return nil, fmt.Errorf("kernel: %s key=%q public: %w", ReleaseSigningKeysEnv, id, err)
		}
		private, err := base64.StdEncoding.DecodeString(strings.TrimSpace(entry.Private))
		if err != nil {
			return nil, fmt.Errorf("kernel: %s key=%q private: %w", ReleaseSigningKeysEnv, id, err)
		}
		if len(public) != ed25519.PublicKeySize || len(private) != ed25519.PrivateKeySize {
			return nil, fmt.Errorf("kernel: %s key=%q has invalid ed25519 key size", ReleaseSigningKeysEnv, id)
		}
		keys = append(keys, acquisition.SigningKey{ID: id, Public: public, Private: private})
	}
	return keys, nil
}
