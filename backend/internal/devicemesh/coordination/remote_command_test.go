package coordination

import (
	"context"
	"errors"
	"testing"
	"time"
)

func validRemoteCommand() RemoteCommand {
	return RemoteCommand{
		CommandID:      "command-1",
		TargetDeviceID: "device-b",
		Surface:        "chat",
		SessionID:      "session-1",
		Revision:       4,
		Deadline:       time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		Scope: ExecutionScope{
			SpaceID:           "space",
			CoreID:            "core",
			RoleID:            "role",
			RoleRevision:      3,
			InitiatorDeviceID: "device-a",
			TargetDeviceID:    "device-b",
			ResourceOwnerID:   "device-b",
			RoleOwnerID:       "device-b",
			RequestID:         "request-1",
		},
		Signature: CommandSignature{KeyID: "key-1", Value: "sig-ok"},
	}
}

func testVerifier() RemoteCommandVerifier {
	return RemoteCommandVerifier{
		Now:         func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) },
		MaxDeadline: 30 * 24 * time.Hour,
		Verify: func(payload []byte, signature CommandSignature) error {
			if signature.Value != "sig-ok" {
				return errors.New("signature mismatch")
			}
			return nil
		},
	}
}

func TestRemoteCommandValid(t *testing.T) {
	gate := &RemoteCommandGate{}
	if err := gate.Check(context.Background(), testVerifier(), validRemoteCommand()); err != nil {
		t.Fatalf("valid command rejected: %v", err)
	}
}

func TestRemoteCommandMissingFields(t *testing.T) {
	command := validRemoteCommand()
	command.Surface = " "
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandInvalid) {
		t.Fatalf("want invalid, got %v", err)
	}
}

func TestRemoteCommandScopeTargetMismatch(t *testing.T) {
	command := validRemoteCommand()
	command.TargetDeviceID = "device-c"
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandScope) {
		t.Fatalf("want scope mismatch, got %v", err)
	}
}

func TestRemoteCommandRevisionZero(t *testing.T) {
	command := validRemoteCommand()
	command.Revision = 0
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandRevision) {
		t.Fatalf("want revision error, got %v", err)
	}
}

func TestRemoteCommandStaleRevision(t *testing.T) {
	command := validRemoteCommand()
	command.Scope.RoleRevision = 5
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandRevision) {
		t.Fatalf("want stale revision, got %v", err)
	}
}

func TestRemoteCommandDeadlinePast(t *testing.T) {
	command := validRemoteCommand()
	command.Deadline = time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandDeadline) {
		t.Fatalf("want deadline error, got %v", err)
	}
}

func TestRemoteCommandDeadlineTooFar(t *testing.T) {
	command := validRemoteCommand()
	command.Deadline = time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandDeadline) {
		t.Fatalf("want deadline window error, got %v", err)
	}
}

func TestRemoteCommandSignatureMissing(t *testing.T) {
	command := validRemoteCommand()
	command.Signature = CommandSignature{}
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandSignature) {
		t.Fatalf("want signature error, got %v", err)
	}
}

func TestRemoteCommandSignaturePassthrough(t *testing.T) {
	command := validRemoteCommand()
	command.Signature.Value = "sig-bad"
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandSignature) || !stringsContain(err.Error(), "signature mismatch") {
		t.Fatalf("signature cause lost: %v", err)
	}
}

func TestRemoteCommandVerifierMissing(t *testing.T) {
	verifier := testVerifier()
	verifier.Verify = nil
	err := (&RemoteCommandGate{}).Check(context.Background(), verifier, validRemoteCommand())
	if !errors.Is(err, ErrRemoteCommandSignature) {
		t.Fatalf("want signature error, got %v", err)
	}
}

func TestRemoteCommandDuplicate(t *testing.T) {
	gate := &RemoteCommandGate{}
	verifier := testVerifier()
	if err := gate.Check(context.Background(), verifier, validRemoteCommand()); err != nil {
		t.Fatal(err)
	}
	err := gate.Check(context.Background(), verifier, validRemoteCommand())
	if !errors.Is(err, ErrRemoteCommandDuplicate) {
		t.Fatalf("want duplicate, got %v", err)
	}
	gate.Reset("command-1")
	if err := gate.Check(context.Background(), verifier, validRemoteCommand()); err != nil {
		t.Fatalf("reset did not allow replay: %v", err)
	}
}

func TestRemoteCommandCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := (&RemoteCommandGate{}).Check(ctx, testVerifier(), validRemoteCommand())
	if !errors.Is(err, ErrRemoteCommandCanceled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("want canceled passthrough, got %v", err)
	}
}

func TestRemoteCommandDigest(t *testing.T) {
	command := validRemoteCommand()
	first, err := command.Digest()
	if err != nil {
		t.Fatal(err)
	}
	second, err := command.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if first != second || len(first) != 64 {
		t.Fatalf("digest unstable: %s %s", first, second)
	}
	command.SessionID = "session-2"
	changed, err := command.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatal("digest ignored session change")
	}
}

func TestRemoteCommandMissingScopeAuthority(t *testing.T) {
	command := validRemoteCommand()
	command.Scope.CoreID = ""
	err := (&RemoteCommandGate{}).Check(context.Background(), testVerifier(), command)
	if !errors.Is(err, ErrRemoteCommandScope) {
		t.Fatalf("want scope error, got %v", err)
	}
}

func stringsContain(value, part string) bool {
	for index := 0; index+len(part) <= len(value); index++ {
		if value[index:index+len(part)] == part {
			return true
		}
	}
	return false
}
