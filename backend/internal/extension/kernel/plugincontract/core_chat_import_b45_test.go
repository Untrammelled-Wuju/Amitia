package plugincontract

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestCoreChatImportContractHashStable(t *testing.T) {
	const want = "sha256:5f89097a618ecc79b4f841124e5f61ea6b2e82defe4c0788c19d61aa39f4e96d"
	if CoreChatImportContractHash != want {
		t.Fatalf("CoreChatImportContractHash 漂移：got %q want %q", CoreChatImportContractHash, want)
	}
	if !strings.HasPrefix(CoreChatImportContractHash, "sha256:") {
		t.Fatalf("CoreChatImportContractHash 必须带 sha256: 前缀：%q", CoreChatImportContractHash)
	}
	digest, err := hex.DecodeString(strings.TrimPrefix(CoreChatImportContractHash, "sha256:"))
	if err != nil || len(digest) != 32 {
		t.Fatalf("CoreChatImportContractHash 必须是 64 位十六进制：%q err=%v", CoreChatImportContractHash, err)
	}
}

func TestDefaultCoreDescriptorCatalogExcludesChatImport(t *testing.T) {
	catalog, err := DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Entries) != 1 {
		t.Fatalf("默认 Core 目录 entries=%d，want 1（B 域全仓仅 memory.search 一条 spec）", len(catalog.Entries))
	}
	if _, found := catalog.Find(CoreChatImportServiceID); found {
		t.Fatal("chat.import 不得进入 CoreCapabilitySpec 描述符目录")
	}
	if _, found := catalog.Find(CoreMemorySearchServiceID); !found {
		t.Fatal("默认目录不得丢失 memory.search")
	}
}
