package clipboard

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakePlatformAdapter struct {
	mu           sync.Mutex
	seq          uint32
	snap         UnifiedSnapshot
	outcome      ReadOutcome
	readErr      error
	writeErr     error
	failReadCnt  int
	failWriteCnt int
	writeCalls   int
	notifyCh     chan uint32
}

func newFakeAdapter() *fakePlatformAdapter {
	return &fakePlatformAdapter{
		seq:      1,
		outcome:  ReadOK,
		notifyCh: make(chan uint32, 32),
	}
}

func (f *fakePlatformAdapter) Capabilities() Capabilities {
	return Capabilities{Text: true, ImagePNG: true, Files: true, AutoWatch: true}
}

func (f *fakePlatformAdapter) Sequence() uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seq
}

func (f *fakePlatformAdapter) setLocalText(txt string) uint32 {
	f.mu.Lock()
	f.seq++
	seq := f.seq
	if txt == "" {
		f.snap = UnifiedSnapshot{}
		f.outcome = ReadEmpty
	} else {
		batch := FormatBatch{"UnicodeText": []byte(txt)}
		f.snap = UnifiedSnapshot{ContentHash: ComputeContentHash(batch, nil), Batch: batch}
		f.outcome = ReadOK
	}
	f.mu.Unlock()
	f.notifyCh <- seq
	return seq
}

func (f *fakePlatformAdapter) Read(_ int64) (UnifiedSnapshot, ReadOutcome, uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failReadCnt > 0 {
		f.failReadCnt--
		return UnifiedSnapshot{}, ReadEmpty, 0, ErrTransient
	}
	if f.readErr != nil {
		return UnifiedSnapshot{}, f.outcome, f.seq, f.readErr
	}
	return f.snap, f.outcome, f.seq, nil
}

func (f *fakePlatformAdapter) Write(snap UnifiedSnapshot, expectedSeq uint32) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failWriteCnt > 0 {
		f.failWriteCnt--
		return 0, ErrTransient
	}
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	if expectedSeq != f.seq {
		return 0, fmt.Errorf("%w: seq mismatch", ErrTransient)
	}
	f.seq++
	f.snap = snap
	f.outcome = ReadOK
	f.writeCalls++
	return f.seq, nil
}

func (f *fakePlatformAdapter) Watch(stop <-chan struct{}, _ time.Duration, onChanged func(seq uint32)) {
	for {
		select {
		case <-stop:
			return
		case seq := <-f.notifyCh:
			onChanged(seq)
		}
	}
}

func TestSyncCoordinatorQueuedLocalChangeWaitsForAck(t *testing.T) {
	adapter := newFakeAdapter()
	mgr := NewPlatformManager(adapter)

	var mu sync.Mutex
	var sent []ClipPush
	coord := NewSyncCoordinator(CoordinatorConfig{
		SessionID:  "s1",
		IsHost:     false,
		Manager:    mgr,
		MaxBytes:   1 << 20,
		AckTimeout: 2 * time.Second,
		Send: func(msg any) error {
			if p, ok := msg.(ClipPush); ok {
				mu.Lock()
				sent = append(sent, p)
				mu.Unlock()
			}
			return nil
		},
	})
	defer coord.Close()
	coord.SetAutoEnabled(true)
	coord.OnReady(10)

	seq1 := adapter.setLocalText("first")
	coord.OnLocalChanged(seq1)

	// 等待 ACK 期間發生第二次複製：不應以過期 base=10 立即送出第二筆
	seq2 := adapter.setLocalText("second")
	coord.OnLocalChanged(seq2)

	mu.Lock()
	if len(sent) != 1 || sent[0].Base != 10 || string(sent[0].Batch["UnicodeText"]) != "first" {
		t.Fatalf("unexpected sent pushes before ack: %+v", sent)
	}
	firstChange := sent[0].Change
	mu.Unlock()

	// 收到第一筆 ACK (version=11) 後，應自動以最新 base=11 送出最新快照 "second"
	coord.HandleAck(ClipAck{Type: MsgClipAck, Version: 11, Change: firstChange})

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 {
		t.Fatalf("expected 2 pushes after ack, got %d", len(sent))
	}
	if sent[1].Base != 11 || string(sent[1].Batch["UnicodeText"]) != "second" {
		t.Fatalf("queued push did not use updated base/content: %+v", sent[1])
	}
}

func TestSyncCoordinatorIdempotencyAndEvictedChangeID(t *testing.T) {
	adapter := newFakeAdapter()
	mgr := NewPlatformManager(adapter)

	var pasteCount atomic.Int32
	var mu sync.Mutex
	var replies []any
	coord := NewSyncCoordinator(CoordinatorConfig{
		SessionID: "host-s1",
		IsHost:    true,
		Manager:   mgr,
		MaxBytes:  1 << 20,
		OnPaste: func() {
			pasteCount.Add(1)
		},
		Send: func(msg any) error {
			mu.Lock()
			replies = append(replies, msg)
			mu.Unlock()
			return nil
		},
	})
	defer coord.Close()

	// 送出第 1 筆並重複送第 1 筆：應冪等回傳 ACK，僅執行 1 次 paste
	for i := 0; i < 2; i++ {
		coord.HandlePush(ClipPush{
			Type:   MsgClipPush,
			Base:   mgr.HostVersion(),
			Change: "1",
			Batch:  FormatBatch{"UnicodeText": []byte("hello")},
			Paste:  true,
		})
	}
	if pasteCount.Load() != 1 {
		t.Fatalf("expected pasteCount=1 on duplicate changeID, got %d", pasteCount.Load())
	}

	// 填滿超過 seenChangeWindowSize (32) 筆，使 changeID="1" 被淘汰
	for id := 2; id <= seenChangeWindowSize+2; id++ {
		coord.HandlePush(ClipPush{
			Type:   MsgClipPush,
			Base:   mgr.HostVersion(),
			Change: fmt.Sprintf("%d", id),
			Batch:  FormatBatch{"UnicodeText": []byte(fmt.Sprintf("item-%d", id))},
			Paste:  false,
		})
	}

	// 再次收到已淘汰的過期 changeID="1"：必須拒絕且不可執行 paste
	mu.Lock()
	before := len(replies)
	mu.Unlock()

	coord.HandlePush(ClipPush{
		Type:   MsgClipPush,
		Base:   mgr.HostVersion(),
		Change: "1",
		Batch:  FormatBatch{"UnicodeText": []byte("hello")},
		Paste:  true,
	})
	if pasteCount.Load() != 1 {
		t.Fatalf("evicted changeID must not trigger paste, got %d", pasteCount.Load())
	}
	mu.Lock()
	last := replies[len(replies)-1]
	mu.Unlock()
	nack, ok := last.(ClipNack)
	if !ok || nack.Reason != NackError || len(replies) <= before {
		t.Fatalf("expected NackError for evicted changeID, got %#v", last)
	}
}

func TestHostArbitrationConflictAndMultiSessionIsolation(t *testing.T) {
	adapter := newFakeAdapter()
	mgr := NewPlatformManager(adapter)
	mgr.Start(10 * time.Millisecond)
	defer mgr.Stop()

	var muA, muB sync.Mutex
	var sentA, sentB []any

	hostA := NewSyncCoordinator(CoordinatorConfig{
		SessionID: "A",
		IsHost:    true,
		Manager:   mgr,
		MaxBytes:  1 << 20,
		Send: func(msg any) error {
			muA.Lock()
			sentA = append(sentA, msg)
			muA.Unlock()
			return nil
		},
	})
	hostB := NewSyncCoordinator(CoordinatorConfig{
		SessionID: "B",
		IsHost:    true,
		Manager:   mgr,
		MaxBytes:  1 << 20,
		Send: func(msg any) error {
			muB.Lock()
			sentB = append(sentB, msg)
			muB.Unlock()
			return nil
		},
	})
	defer hostA.Close()
	defer hostB.Close()
	hostA.SetAutoEnabled(true)
	hostB.SetAutoEnabled(true)

	// Session A 寫入遠端內容（Host 版本由 1 -> 2），不得轉發給 Session B
	hostA.HandlePush(ClipPush{
		Type:   MsgClipPush,
		Base:   1,
		Change: "1",
		Batch:  FormatBatch{"UnicodeText": []byte("from-A")},
	})
	time.Sleep(40 * time.Millisecond)

	muB.Lock()
	for _, m := range sentB {
		if _, isPush := m.(ClipPush); isPush {
			t.Fatalf("Session A remote write must not forward to Session B: %+v", sentB)
		}
	}
	muB.Unlock()

	// Session B 用過期 base=1 同時推送（雙端衝突）：Host 必須拒絕並回報 conflict + 最新版本 2
	hostB.HandlePush(ClipPush{
		Type:   MsgClipPush,
		Base:   1,
		Change: "1",
		Batch:  FormatBatch{"UnicodeText": []byte("stale-B")},
	})
	muB.Lock()
	if len(sentB) == 0 {
		t.Fatalf("expected conflict nack to Session B")
	}
	nack, ok := sentB[len(sentB)-1].(ClipNack)
	muB.Unlock()
	if !ok || nack.Reason != NackConflict || nack.Version != 2 {
		t.Fatalf("expected conflict v2, got %#v", sentB)
	}
}

func TestTransientRetryAndRestrictedAndAckTimeout(t *testing.T) {
	adapter := newFakeAdapter()
	adapter.failReadCnt = 2
	mgr := NewPlatformManager(adapter)

	var errCount atomic.Int32
	var sent []any
	var mu sync.Mutex
	coord := NewSyncCoordinator(CoordinatorConfig{
		SessionID:  "ctrl",
		IsHost:     false,
		Manager:    mgr,
		MaxBytes:   1 << 20,
		AckTimeout: 40 * time.Millisecond,
		Send: func(msg any) error {
			mu.Lock()
			sent = append(sent, msg)
			mu.Unlock()
			return nil
		},
		OnError: func(error) { errCount.Add(1) },
	})
	defer coord.Close()
	coord.SetAutoEnabled(true)

	// 2 次暫態 Read 失敗後第 3 次成功送出
	seq := adapter.setLocalText("retry-ok")
	coord.OnLocalChanged(seq)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(sent) != 1 {
		t.Fatalf("expected 1 push after transient retries, got %d", len(sent))
	}
	mu.Unlock()

	// 超過 AckTimeout 未收到 ACK：應清除 pendingPub 並上報錯誤，後續遲到 ACK 忽略
	time.Sleep(70 * time.Millisecond)
	if errCount.Load() == 0 {
		t.Fatalf("expected ack timeout error")
	}
	coord.mu.Lock()
	confirmed, hasPending := coord.remoteConfirmedVer, coord.pendingPub != nil
	coord.mu.Unlock()
	if hasPending || confirmed != 0 {
		t.Fatalf("unexpected state after timeout: hasPending=%v confirmed=%d", hasPending, confirmed)
	}
	coord.HandleAck(ClipAck{Type: MsgClipAck, Version: 99, Change: "1"})
	coord.mu.Lock()
	confirmed = coord.remoteConfirmedVer
	coord.mu.Unlock()
	if confirmed != 0 {
		t.Fatalf("late ack should be ignored, got confirmed=%d", confirmed)
	}

	// ReadRestricted 不得觸發任何發送或錯誤
	adapter.mu.Lock()
	adapter.outcome = ReadRestricted
	adapter.readErr = nil
	adapter.mu.Unlock()
	seq2 := adapter.setLocalText("")
	adapter.mu.Lock()
	adapter.outcome = ReadRestricted
	adapter.mu.Unlock()
	coord.OnLocalChanged(seq2)
	if err := coord.TriggerManualPush(false); !errors.Is(err, ErrRestricted) {
		t.Fatalf("expected ErrRestricted on manual push, got %v", err)
	}
}

func TestHostContinuousCopiesKeepMonotonicVersionOnDelayedAck(t *testing.T) {
	adapter := newFakeAdapter()
	mgr := NewPlatformManager(adapter)
	mgr.Start(10 * time.Millisecond)
	defer mgr.Stop()

	var mu sync.Mutex
	var pushes []ClipPush
	coord := NewSyncCoordinator(CoordinatorConfig{
		SessionID: "host-rapid",
		IsHost:    true,
		Manager:   mgr,
		MaxBytes:  1 << 20,
		Send: func(msg any) error {
			if p, ok := msg.(ClipPush); ok {
				mu.Lock()
				pushes = append(pushes, p)
				mu.Unlock()
			}
			return nil
		},
	})
	coord.SetAutoEnabled(true)
	defer coord.Close()

	// 連續兩次不同內容複製，第二次發生在第一次 ACK 尚未抵達前
	adapter.setLocalText("first")
	time.Sleep(30 * time.Millisecond)
	adapter.setLocalText("second")
	time.Sleep(30 * time.Millisecond)

	mu.Lock()
	if len(pushes) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 push while ACK pending, got %d", len(pushes))
	}
	firstPush := pushes[0]
	mu.Unlock()

	// 回覆第一筆的舊版 ACK：Host protocolVersion 不得被倒退覆寫
	coord.HandleAck(ClipAck{Type: MsgClipAck, Version: firstPush.Base, Change: firstPush.Change})
	time.Sleep(30 * time.Millisecond)

	mu.Lock()
	if len(pushes) != 2 {
		mu.Unlock()
		t.Fatalf("expected queued second push after ACK, got %d", len(pushes))
	}
	secondPush := pushes[1]
	mu.Unlock()

	if secondPush.Base != mgr.HostVersion() {
		t.Fatalf("expected second push Base=%d to match HostVersion=%d", secondPush.Base, mgr.HostVersion())
	}

	// 後續遠端使用最新 HostVersion 推送時不得發生版本衝突
	var replies []any
	coord.send = func(msg any) error {
		mu.Lock()
		replies = append(replies, msg)
		mu.Unlock()
		return nil
	}
	coord.HandlePush(ClipPush{
		Type:   MsgClipPush,
		Base:   mgr.HostVersion(),
		Change: "1",
		Batch:  FormatBatch{"UnicodeText": []byte("remote-after-rapid")},
	})
	mu.Lock()
	defer mu.Unlock()
	if len(replies) == 0 {
		t.Fatalf("expected ack/nack reply")
	}
	if ack, ok := replies[0].(ClipAck); !ok || ack.Version != mgr.HostVersion() {
		t.Fatalf("expected ClipAck v%d, got %#v", mgr.HostVersion(), replies[0])
	}
}
