package desktop

import (
	"encoding/json"
	"kvm/core/auth"
	"kvm/core/clipboard"
	"sync"
	"testing"
	"time"
)

type testClipAdapter struct {
	mu       sync.Mutex
	seq      uint32
	snap     clipboard.UnifiedSnapshot
	notifyCh chan uint32
}

func newTestClipAdapter() *testClipAdapter {
	return &testClipAdapter{seq: 1, notifyCh: make(chan uint32, 16)}
}

func (a *testClipAdapter) Capabilities() clipboard.Capabilities {
	return clipboard.Capabilities{Text: true, ImagePNG: true, Files: true, AutoWatch: true}
}

func (a *testClipAdapter) Sequence() uint32 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seq
}

func (a *testClipAdapter) setLocal(txt string) uint32 {
	a.mu.Lock()
	a.seq++
	seq := a.seq
	b := clipboard.FormatBatch{"UnicodeText": []byte(txt)}
	a.snap = clipboard.UnifiedSnapshot{ContentHash: clipboard.ComputeContentHash(b, nil), Batch: b}
	a.mu.Unlock()
	a.notifyCh <- seq
	return seq
}

func (a *testClipAdapter) Read(_ int64) (clipboard.UnifiedSnapshot, clipboard.ReadOutcome, uint32, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.snap.Empty() {
		return clipboard.UnifiedSnapshot{}, clipboard.ReadEmpty, a.seq, nil
	}
	return a.snap, clipboard.ReadOK, a.seq, nil
}

func (a *testClipAdapter) Write(snap clipboard.UnifiedSnapshot, _ uint32) (uint32, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seq++
	a.snap = snap
	return a.seq, nil
}

func (a *testClipAdapter) Watch(stop <-chan struct{}, _ time.Duration, onChanged func(seq uint32)) {
	for {
		select {
		case <-stop:
			return
		case seq := <-a.notifyCh:
			onChanged(seq)
		}
	}
}

func TestClipProtocolHostArbitrationAndIdempotency(t *testing.T) {
	adapter := newTestClipAdapter()
	mgr := clipboard.NewPlatformManager(adapter)
	h := testHub(t)
	h.clipMgr = mgr
	mgr.Start(10 * time.Millisecond)
	defer mgr.Stop()

	c := testClient(t, h, auth.RoleStandard)
	h.HandleClipCommand(c, clipboard.MsgClipHello, []byte(`{"type":"clip_hello","protocol":3}`))

	msg := <-c.jsonChan
	var ready clipboard.ClipReady
	if err := json.Unmarshal(msg.data, &ready); err != nil || ready.Type != clipboard.MsgClipReady || ready.Version != 1 {
		t.Fatalf("unexpected clip_ready: %s err=%v", msg.data, err)
	}

	// Host 發生本機複製，權威版本由 1 -> 2，並將最新快照推播給控制端
	adapter.setLocal("host-copy")
	time.Sleep(30 * time.Millisecond)
	if mgr.HostVersion() != 2 {
		t.Fatalf("expected HostVersion=2 after local copy, got %d", mgr.HostVersion())
	}
	hostPushRaw := <-c.jsonChan
	var hostPush clipboard.ClipPush
	_ = json.Unmarshal(hostPushRaw.data, &hostPush)
	if hostPush.Type != clipboard.MsgClipPush {
		t.Fatalf("expected host clip_push, got %s", hostPushRaw.data)
	}

	// 控制端用過期 base=1 推送：應遭 Host 拒絕並回報 clip_nack(conflict, version=2)
	pushOld, _ := json.Marshal(clipboard.ClipPush{
		Type:   clipboard.MsgClipPush,
		Base:   1,
		Change: "1",
		Batch:  clipboard.FormatBatch{"UnicodeText": []byte("stale-viewer")},
	})
	h.HandleClipCommand(c, clipboard.MsgClipPush, pushOld)
	nackRaw := <-c.jsonChan
	var nack clipboard.ClipNack
	_ = json.Unmarshal(nackRaw.data, &nack)
	if nack.Type != clipboard.MsgClipNack || nack.Reason != clipboard.NackConflict || nack.Version != 2 {
		t.Fatalf("expected clip_nack conflict v2, got %+v", nack)
	}

	// 控制端改用正確 base=2 推送：應成功並回傳 clip_ack(version=3)，重複送同 change="2" 應冪等回傳相同 ACK
	pushOK, _ := json.Marshal(clipboard.ClipPush{
		Type:   clipboard.MsgClipPush,
		Base:   2,
		Change: "2",
		Batch:  clipboard.FormatBatch{"UnicodeText": []byte("valid-viewer")},
	})
	for i := 0; i < 2; i++ {
		h.HandleClipCommand(c, clipboard.MsgClipPush, pushOK)
		ackRaw := <-c.jsonChan
		var ack clipboard.ClipAck
		_ = json.Unmarshal(ackRaw.data, &ack)
		if ack.Type != clipboard.MsgClipAck || ack.Version != 3 || ack.Change != "2" {
			t.Fatalf("expected clip_ack v3 change=2, got %+v", ack)
		}
	}
	if mgr.HostVersion() != 3 {
		t.Fatalf("expected idempotent HostVersion=3, got %d", mgr.HostVersion())
	}
}

func TestHostClipboardAuthFlowAndMasterOverride(t *testing.T) {
	adapter := newTestClipAdapter()
	mgr := clipboard.NewPlatformManager(adapter)
	mgr.Start(10 * time.Millisecond)
	defer mgr.Stop()

	h := testHub(t)
	h.clipMgr = mgr
	c := testClient(t, h, auth.RoleStandard)
	c.clipboardEnabled = false

	// 握手與啟用雙向同步
	hello, _ := json.Marshal(clipboard.ClipHello{Type: clipboard.MsgClipHello, Protocol: clipboard.UnifiedProtocolVersion})
	h.HandleClipCommand(c, clipboard.MsgClipHello, hello)
	<-c.jsonChan // ClipReady

	autoOn, _ := json.Marshal(clipboard.ClipAuto{Type: clipboard.MsgClipAuto, Enabled: true})
	h.HandleClipCommand(c, clipboard.MsgClipAuto, autoOn)

	if !h.clipboardDeliveryAllowed(c) {
		t.Fatalf("expected clipboardDeliveryAllowed=true after ClipAuto enabled")
	}

	// 關閉同步時應拒絕遠端推送並回報 not authorized
	autoOff, _ := json.Marshal(clipboard.ClipAuto{Type: clipboard.MsgClipAuto, Enabled: false})
	h.HandleClipCommand(c, clipboard.MsgClipAuto, autoOff)
	pushDenied, _ := json.Marshal(clipboard.ClipPush{
		Type:   clipboard.MsgClipPush,
		Base:   mgr.HostVersion(),
		Change: "1",
		Batch:  clipboard.FormatBatch{"UnicodeText": []byte("denied")},
	})
	h.HandleClipCommand(c, clipboard.MsgClipPush, pushDenied)
	nackRaw := <-c.jsonChan
	var nack clipboard.ClipNack
	_ = json.Unmarshal(nackRaw.data, &nack)
	if nack.Type != clipboard.MsgClipNack || nack.Message != "not authorized" {
		t.Fatalf("expected not authorized nack when disabled, got %+v", nack)
	}
}
