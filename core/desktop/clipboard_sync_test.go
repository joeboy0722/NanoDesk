package desktop

import (
	"encoding/json"
	"fmt"
	"kvm/core/auth"
	"kvm/core/clipboard"
	"sync/atomic"
	"testing"
)

type causalClipboardTransport struct {
	clipboardTestTransport
	sequence       *atomic.Uint32
	installed      int
	raceCopy, fail bool
}

func (d *causalClipboardTransport) CaptureNativeClipboard(_ int64, _ func() bool) (clipboard.Snapshot, uint32, error) {
	return clipboard.Snapshot{Batch: clipboard.FormatBatch{"UnicodeText": {'h', 0, 0, 0}}}, d.sequence.Load(), nil
}
func (d *causalClipboardTransport) InstallNativeClipboard(_ clipboard.Snapshot, expected uint32, allowed func() bool) (uint32, error) {
	if d.raceCopy {
		d.sequence.Add(1)
		d.raceCopy = false
		return 0, fmt.Errorf("local copy raced install")
	}
	if d.fail || !allowed() || expected != d.sequence.Load() {
		return 0, fmt.Errorf("clipboard busy or changed")
	}
	d.installed++
	return d.sequence.Add(1), nil
}
func TestClipboardDelayedUploadsCannotOverwriteHostCopy(t *testing.T) {
	h := testHub(t)
	var sequence atomic.Uint32
	sequence.Store(100)
	h.clipboardSequenceNow = sequence.Load
	c := testClient(t, h, auth.RoleStandard)
	device := &causalClipboardTransport{sequence: &sequence}
	c.conn = device
	h.NativeClipboard(c, "clipboard_batch_hello", []byte(`{"clipboardProtocol":2}`))
	<-c.jsonChan
	send := func(base uint32, change uint64) {
		t.Helper()
		data, err := json.Marshal(clipboard.Snapshot{SyncMetadata: clipboard.SyncMetadata{Base: &base, Change: change}, Batch: clipboard.FormatBatch{"UnicodeText": {'v', 0, 0, 0}}})
		if err != nil {
			t.Fatal(err)
		}
		h.NativeClipboard(c, "clipboard_batch", data)
	}
	message := func(want string) {
		t.Helper()
		select {
		case msg := <-c.jsonChan:
			var got struct{ Type string }
			json.Unmarshal(msg.data, &got)
			if got.Type != want {
				t.Fatalf("message=%s want=%s", got.Type, want)
			}
		default:
			t.Fatalf("missing %s", want)
		}
	}
	sequence.Store(101) // The host copied after the viewer captured its old data.
	send(100, 1)
	message("clipboard_conflict")
	if device.installed != 0 || sequence.Load() != 101 {
		t.Fatal("delayed viewer upload replaced host clipboard")
	}
	h.publishSharedClipboard()
	message("clipboard_batch")
	send(101, 2)
	message("clipboard_ack")
	send(101, 3)
	message("clipboard_ack") // Queued before the preceding ack arrived.
	if sequence.Load() != 103 || device.installed != 2 {
		t.Fatal("rapid consecutive viewer copies lost")
	}
	send(103, 2)
	if device.installed != 2 {
		t.Fatal("replayed old upload accepted")
	}
	sequence.Store(104)
	send(101, 4)
	message("clipboard_conflict")
	if sequence.Load() != 104 || device.installed != 2 {
		t.Fatal("own-writer shortcut crossed a new host copy")
	}
	device.raceCopy = true
	send(104, 5)
	message("clipboard_conflict")
	if sequence.Load() != 105 || device.installed != 2 {
		t.Fatal("copy during guarded install was overwritten")
	}
	device.fail = true
	send(105, 6)
	message("clipboard_retry")
	device.fail = false
	send(105, 7)
	message("clipboard_ack")
	if device.installed != 3 {
		t.Fatal("transient install failure did not recover")
	}
}
