package ndlink

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type simAddr string

func (a simAddr) Network() string { return "sim" }
func (a simAddr) String() string  { return string(a) }

type simPacket struct {
	data []byte
	src  net.Addr
}

// simConn 模擬可注入丟包與亂序延遲的雙向封包網路。
type simConn struct {
	addr     simAddr
	peer     *simConn
	dropRate atomic.Int32 // 0..1000 代表千分比
	dropKind atomic.Int32 // 若 > 0，無條件丟棄指定 video fragIdx == dropKind-1 的測試鉤子
	reorder  bool
	inbox    chan simPacket
	done     chan struct{}
	once     sync.Once
	rngMu    sync.Mutex
	rngState uint32
}

func newSimPair(dropPermille int32, reorder bool) (*simConn, *simConn) {
	a := &simConn{addr: "a", inbox: make(chan simPacket, 2048), done: make(chan struct{}), reorder: reorder, rngState: 0x12345678}
	b := &simConn{addr: "b", inbox: make(chan simPacket, 2048), done: make(chan struct{}), reorder: reorder, rngState: 0x87654321}
	a.peer = b
	b.peer = a
	a.dropRate.Store(dropPermille)
	b.dropRate.Store(dropPermille)
	return a, b
}

func (s *simConn) nextRand() uint32 {
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	x := s.rngState
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	s.rngState = x
	return x
}

func (s *simConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case <-s.done:
		return 0, nil, net.ErrClosed
	case pkt := <-s.inbox:
		n := copy(p, pkt.data)
		return n, pkt.src, nil
	}
}

func (s *simConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	select {
	case <-s.done:
		return 0, net.ErrClosed
	default:
	}
	rate := s.dropRate.Load()
	if rate > 0 && int32(s.nextRand()%1000) < rate {
		return len(p), nil
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	deliver := func() {
		select {
		case s.peer.inbox <- simPacket{data: cp, src: s.addr}:
		case <-s.peer.done:
		default:
		}
	}
	if s.reorder && s.nextRand()%4 == 0 {
		go func() {
			time.Sleep(time.Duration(2+s.nextRand()%8) * time.Millisecond)
			deliver()
		}()
	} else {
		deliver()
	}
	return len(p), nil
}

func (s *simConn) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}
func (s *simConn) LocalAddr() net.Addr                { return s.addr }
func (s *simConn) SetDeadline(time.Time) error      { return nil }
func (s *simConn) SetReadDeadline(time.Time) error  { return nil }
func (s *simConn) SetWriteDeadline(time.Time) error { return nil }

func handshakePair(t *testing.T, connA, connB net.PacketConn) (*Session, *Session) {
	t.Helper()
	a, err := NewSession(SessionConfig{Caller: true, RelayConn: connA, RelayPeer: simAddr("b")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSession(SessionConfig{Caller: false, RelayConn: connB, RelayPeer: simAddr("a")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })

	offer, err := a.CreateOffer()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := b.AcceptOffer(offer)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AcceptAnswer(answer); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for (a.Channel("files").ReadyState() != ChannelStateOpen || b.Channel("files").ReadyState() != ChannelStateOpen) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.Channel("files").ReadyState() != ChannelStateOpen || b.Channel("files").ReadyState() != ChannelStateOpen {
		t.Fatal("ndlink handshake timed out")
	}
	return a, b
}

func TestReliableChannelsUnderLossAndReorder(t *testing.T) {
	connA, connB := newSimPair(80, true) // 8% 丟包 + 亂序
	a, b := handshakePair(t, connA, connB)

	const payloadSize = 512 * 1024
	raw := make([]byte, payloadSize)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	wantHash := sha256.Sum256(raw)

	var gotBytes []byte
	fileDone := make(chan struct{})
	b.Channel("files").OnMessage(func(m DataMessage) {
		gotBytes = append(gotBytes, m.Data...)
		if len(gotBytes) >= payloadSize {
			close(fileDone)
		}
	})

	ctrlGot := make([]int, 0, 100)
	ctrlDone := make(chan struct{})
	b.Channel("control").OnMessage(func(m DataMessage) {
		ctrlGot = append(ctrlGot, int(binary.BigEndian.Uint32(m.Data)))
		if len(ctrlGot) == 100 {
			close(ctrlDone)
		}
	})

	// 併發傳送 512 KB 檔案塊與 100 筆有序控制訊息。
	go func() {
		for off := 0; off < len(raw); off += 16 * 1024 {
			end := min(off+16*1024, len(raw))
			if err := a.Channel("files").Send(raw[off:end]); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for i := 0; i < 100; i++ {
		var buf [4]byte
		binary.BigEndian.PutUint32(buf[:], uint32(i))
		if err := a.Channel("control").Send(buf[:]); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case <-ctrlDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("control channel timed out, got %d/100", len(ctrlGot))
	}
	for i, v := range ctrlGot {
		if v != i {
			t.Fatalf("control out of order at %d: got %d", i, v)
		}
	}

	select {
	case <-fileDone:
	case <-time.After(15 * time.Second):
		t.Fatalf("files channel timed out, got %d/%d bytes", len(gotBytes), payloadSize)
	}
	if sha256.Sum256(gotBytes) != wantHash {
		t.Fatal("files SHA-256 mismatch")
	}
}

func TestVideoFramesIntactUnderLossAndDropCorrupt(t *testing.T) {
	connA, connB := newSimPair(50, true) // 5% 丟包 + 亂序
	a, b := handshakePair(t, connA, connB)

	const frameCount = 15
	frames := make([][]byte, frameCount)
	for i := range frames {
		sz := 4096
		if i == 0 {
			sz = 48 * 1024 // 模擬大型 IDR 關鍵幀
		}
		buf := make([]byte, sz)
		buf[0], buf[1], buf[2], buf[3] = 0, 0, 0, 1
		buf[4] = 0x41
		if i == 0 {
			buf[4] = 0x65
		}
		_, _ = rand.Read(buf[5:])
		frames[i] = buf
	}

	var mu sync.Mutex
	var received []VideoFrame
	allDone := make(chan struct{})
	b.OnVideo(func(f VideoFrame) {
		mu.Lock()
		received = append(received, f)
		n := len(received)
		mu.Unlock()
		if n == frameCount {
			close(allDone)
		}
	})

	for i, f := range frames {
		if err := a.WriteVideo(f, uint32(90000+i*3000), i == 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(15 * time.Millisecond)
	}

	select {
	case <-allDone:
	case <-time.After(8 * time.Second):
		mu.Lock()
		got := len(received)
		mu.Unlock()
		t.Fatalf("video recovery under 5%% loss timed out, got %d/%d frames", got, frameCount)
	}
	for i, f := range received {
		if !bytes.Equal(f.Data, frames[i]) {
			t.Fatalf("frame %d corrupted", i)
		}
	}

	// 驗證 100% 丟棄影片封包時，絕不交付破損幀且會觸發關鍵幀請求。
	var keyReq atomic.Bool
	a.OnFeedback(func(_ uint8, _ uint32, wantKey bool) {
		if wantKey {
			keyReq.Store(true)
		}
	})
	connB.dropRate.Store(1000) // B 回傳的 NACK 無法到達 A（模擬某片永久遺失）
	// 手動送入缺少第一片的後續碎片到 receiver 測試不破損輸出。
	rx := newVideoReceiver()
	pkts := (&videoSender{}).packetize(frames[0], 180000, true)
	for i := 1; i < len(pkts); i++ {
		if outs, _, _ := rx.push(pkts[i], time.Now()); len(outs) > 0 {
			t.Fatal("incomplete frame delivered to decoder")
		}
	}
	_, _, needKey, _, _, _ := rx.tick(time.Now().Add(300 * time.Millisecond))
	if !needKey {
		t.Fatal("expired incomplete frame did not request keyframe")
	}
	_ = keyReq.Load()
}

func TestAudioPacketsDeliverWithoutBlocking(t *testing.T) {
	connA, connB := newSimPair(0, false)
	a, b := handshakePair(t, connA, connB)

	got := make(chan []byte, 4)
	b.OnAudio(func(pkt []byte) {
		got <- pkt
	})

	want := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}
	if err := a.WriteAudio(want); err != nil {
		t.Fatal(err)
	}
	select {
	case pkt := <-got:
		if !bytes.Equal(pkt, want) {
			t.Fatalf("audio payload mismatch: got %v want %v", pkt, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for audio packet")
	}
}
