//go:build rsi_echo

package chat

import (
	"context"
	"errors"
	"testing"
	"time"
)

func echoFixture(t *testing.T) (EchoInvocation, EchoReceipt, []byte) {
	t.Helper()
	output := []byte(`{"theme":"dark"}`)
	invocation := EchoInvocation{ID: "inv-1", CapabilityID: "setting.read", InputHash: EchoHash([]byte("theme"))}
	receipt := EchoReceipt{InvocationID: "inv-1", OutputHash: EchoHash(output), Status: "succeeded", RecordedAt: time.Unix(1764000000, 0).UTC()}
	return invocation, receipt, output
}

func TestEchoBuildsVerifiedResult(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	if !echo.Verify.Match || !echo.Verify.Verified {
		t.Fatalf("expected verified echo, got %+v", echo.Verify)
	}
	if echo.Verify.OutputHash != receipt.OutputHash {
		t.Fatalf("output hash drift: %s", echo.Verify.OutputHash)
	}
	t.Log("m09-s11 verified result")
}

func TestEchoRejectsTamperedOutput(t *testing.T) {
	invocation, receipt, _ := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, []byte(`{"theme":"light"}`), time.Unix(1764000100, 0))
	if !errors.Is(err, ErrEchoHashMismatch) {
		t.Fatalf("expected hash mismatch, got %v", err)
	}
	if echo.Verify.Match {
		t.Fatal("tampered output must not match")
	}
	t.Log("m09-s11 tampered output rejected")
}

func TestEchoFailedReceiptIsUnverified(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	receipt.Status = "failed"
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	if !echo.Verify.Match {
		t.Fatal("output still matches the failed receipt")
	}
	if echo.Verify.Verified {
		t.Fatal("failed receipt must not verify")
	}
	if err := ValidateResultEcho(echo); !errors.Is(err, ErrEchoUnverified) {
		t.Fatalf("validate failed receipt: %v", err)
	}
	t.Log("m09-s11 failed receipt unverified")
}

func TestEchoValidateAcceptsCompleteEvidence(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	if err := ValidateResultEcho(echo); err != nil {
		t.Fatalf("validate: %v", err)
	}
	t.Log("m09-s11 complete evidence accepted")
}

func TestEchoRequiresInvocationIdentity(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	invocation.ID = " "
	if _, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected invalid invocation, got %v", err)
	}
	t.Log("m09-s11 invocation identity required")
}

func TestEchoRequiresCapabilityIdentity(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	invocation.CapabilityID = ""
	if _, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected invalid capability, got %v", err)
	}
	t.Log("m09-s11 capability identity required")
}

func TestEchoRequiresReceiptHash(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	receipt.OutputHash = ""
	if _, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected missing receipt hash, got %v", err)
	}
	t.Log("m09-s11 receipt hash required")
}

func TestEchoRejectsInvocationDrift(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	receipt.InvocationID = "inv-2"
	if _, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected invocation drift rejection, got %v", err)
	}
	t.Log("m09-s11 invocation drift rejected")
}

func TestEchoRejectsUnknownStatus(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	receipt.Status = "pending"
	if _, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected unknown status rejection, got %v", err)
	}
	t.Log("m09-s11 unknown receipt status rejected")
}

func TestEchoValidateDetectsReceiptTamper(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	echo.Receipt.RecordedAt = echo.Receipt.RecordedAt.Add(time.Hour)
	if err := ValidateResultEcho(echo); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("expected receipt tamper detection, got %v", err)
	}
	t.Log("m09-s11 receipt tamper detected")
}

func TestEchoValidateRejectsUncheckedVerify(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	echo.Verify.CheckedAt = time.Time{}
	if err := ValidateResultEcho(echo); !errors.Is(err, ErrEchoUnverified) {
		t.Fatalf("expected unchecked verify rejection, got %v", err)
	}
	t.Log("m09-s11 unchecked verify rejected")
}

func TestEchoFieldsCarryVerifiableEvidence(t *testing.T) {
	invocation, receipt, output := echoFixture(t)
	echo, err := NewResultEcho(context.Background(), invocation, receipt, output, time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("build echo: %v", err)
	}
	fields := EchoFields(echo)
	for _, key := range []string{"invocationId", "capabilityId", "inputHash", "outputHash", "receiptHash", "verified"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("echo field %q missing", key)
		}
	}
	if fields["verified"] != true {
		t.Fatalf("verified field=%v", fields["verified"])
	}
	if fields["outputHash"] != receipt.OutputHash {
		t.Fatalf("output hash not echoed: %v", fields["outputHash"])
	}
	t.Log("m09-s11 echo fields carry evidence")
}

func TestEchoSettingReadCarriesEvidence(t *testing.T) {
	echo, err := EchoSettingRead(context.Background(), "inv-set-1", "theme", "dark", time.Unix(1764000100, 0))
	if err != nil {
		t.Fatalf("setting echo: %v", err)
	}
	if echo.Invocation.CapabilityID != "setting.read" || echo.Invocation.ID != "inv-set-1" {
		t.Fatalf("setting invocation=%+v", echo.Invocation)
	}
	if string(echo.Output) != "theme=dark" {
		t.Fatalf("setting output=%q", echo.Output)
	}
	if err := ValidateResultEcho(echo); err != nil {
		t.Fatalf("setting echo validate: %v", err)
	}
	if _, err := EchoSettingRead(context.Background(), "inv-set-2", " ", "dark", time.Unix(1764000100, 0)); !errors.Is(err, ErrEchoInvalid) {
		t.Fatalf("empty key: %v", err)
	}
	t.Log("m09-s11 setting read carries evidence")
}

func TestEchoCancelledContextStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	invocation, receipt, output := echoFixture(t)
	if _, err := NewResultEcho(ctx, invocation, receipt, output, time.Unix(1764000100, 0)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	t.Log("m09-s11 cancelled context stops echo")
}
