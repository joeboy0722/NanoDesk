package engine

import (
	"kvm/core/protocol"
	"testing"
)

func TestCancelledAttemptDoesNotConsumeRetry(t *testing.T) {
	for _, stage := range []string{"session", "error", "relay"} {
		t.Run(stage, func(t *testing.T) {
			e := &Engine{requests: []string{"old", "retry"}, pendingRelay: make(map[string]protocol.Signal)}
			old := protocol.Signal{Session: "a", Caller: true, RelayEnabled: true, Target: "1234567890"}
			retry := old
			retry.Session = "b"
			if stage == "relay" && !e.startSession(&old) {
				t.Fatal("missing old session")
			}
			e.CancelAttempt("old")
			switch stage {
			case "session":
				if e.startSession(&old) {
					t.Fatal("accepted cancelled session")
				}
			case "error":
				if e.takeRequest() != cancelledAttempt {
					t.Fatal("late error consumed retry")
				}
			case "relay":
				if _, ok := e.takeRelay("a"); ok {
					t.Fatal("late relay accepted")
				}
			}
			inbound := protocol.Signal{Session: "incoming", RelayEnabled: true}
			if !e.startSession(&inbound) {
				t.Fatal("incoming session rejected")
			}
			e.relayClosed(inbound.Session)
			if !e.startSession(&retry) || retry.Attempt != "retry" {
				t.Fatal("retry lost")
			}
			e.relayClosed("a")
			if !e.awaitingRelay("b") {
				t.Fatal("old close affected retry")
			}
		})
	}
}
