package ndlink

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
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

func genIdentity(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func handshakePair(t *testing.T, connA, connB net.PacketConn) (*Session, *Session) {
	t.Helper()
	pubA, privA := genIdentity(t)
	pubB, privB := genIdentity(t)
	a, err := NewSession(SessionConfig{
		SessionID:      "test-session-1",
		LocalIdentity:  privA,
		RemoteIdentity: pubB,
		Caller:         true,
		RelayConn:      connA,
		RelayPeer:      simAddr("b"),
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSession(SessionConfig{
		SessionID:      "test-session-1",
		LocalIdentity:  privB,
		RemoteIdentity: pubA,
		Caller:         false,
		RelayConn:      connB,
		RelayPeer:      simAddr("a"),
	})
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

func TestHandshakeRejectsMITMAndInvalidSignature(t *testing.T) {
	connA, connB := newSimPair(0, false)
	pubA, privA := genIdentity(t)
	pubB, privB := genIdentity(t)
	_, privMITM := genIdentity(t)

	a, err := NewSession(SessionConfig{SessionID: "s1", LocalIdentity: privA, RemoteIdentity: pubB, Caller: true, RelayConn: connA, RelayPeer: simAddr("b")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewSession(SessionConfig{SessionID: "s1", LocalIdentity: privB, RemoteIdentity: pubA, Caller: false, RelayConn: connB, RelayPeer: simAddr("a")})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	offerRaw, err := a.CreateOffer()
	if err != nil {
		t.Fatal(err)
	}
	// 竄改 Offer 公鑰（模擬信令伺服器發動 MITM）
	var tampered SignalPayload
	_ = json.Unmarshal(offerRaw, &tampered)
	tampered.Pub = make([]byte, 32)
	_, _ = rand.Read(tampered.Pub)
	badOffer, _ := json.Marshal(tampered)
	if _, err := b.AcceptOffer(badOffer); err == nil {
		t.Fatal("accepted offer with tampered public key")
	}
	// 使用錯誤私鑰簽章的 Offer 也必須被拒絕
	tampered.Sig = ed25519.Sign(privMITM, offerSignDigest("s1", tampered.Pub))
	badOffer2, _ := json.Marshal(tampered)
	if _, err := b.AcceptOffer(badOffer2); err == nil {
		t.Fatal("accepted offer signed by MITM key")
	}

	// 合法 Offer 應通過，接著測試竄改 Answer
	answerRaw, err := b.AcceptOffer(offerRaw)
	if err != nil {
		t.Fatal(err)
	}
	var ansTampered SignalPayload
	_ = json.Unmarshal(answerRaw, &ansTampered)
	ansTampered.Sig[0] ^= 0xff
	badAnswer, _ := json.Marshal(ansTampered)
	if err := a.AcceptAnswer(badAnswer); err == nil {
		t.Fatal("accepted answer with invalid signature")
	}
}

func TestReplayWindowIgnoresForgedHighSeq(t *testing.T) {
	connA, connB := newSimPair(0, false)
	a, b := handshakePair(t, connA, connB)

	// 注入偽造的高序號封包（含最大 seq 與隨機亂數密文）
	forged := make([]byte, wireHeaderSize+32+gcmTagSize)
	binary.BigEndian.PutUint64(forged[0:8], ^uint64(0))
	forged[8] = kindData
	_, _ = rand.Read(forged[wireHeaderSize:])
	_, _ = connA.WriteTo(forged, simAddr("b"))
	time.Sleep(30 * time.Millisecond)

	got := make(chan []byte, 1)
	b.Channel("control").OnMessage(func(m DataMessage) {
		got <- m.Data
	})
	if err := a.Channel("control").Send([]byte("still-alive")); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-got:
		if string(m) != "still-alive" {
			t.Fatalf("unexpected payload: %q", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("forged high-seq packet broke legitimate session")
	}
}

func TestDataChannelClosesOnOversizedAssembly(t *testing.T) {
	connA, connB := newSimPair(0, false)
	a, b := handshakePair(t, connA, connB)
	_ = a

	ch := b.Channel("control")
	chunk := make([]byte, 1024)
	// 連續送出 70 個無 End 旗標的片段（共 70 KiB > 64 KiB 上限）
	for seq := uint32(1); seq <= 70; seq++ {
		ch.handleSegment(seq, 0, chunk)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !b.closed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !b.closed.Load() {
		t.Fatal("session was not closed on oversized segment assembly")
	}
}

func TestDeferredDirectCandidates(t *testing.T) {
	connA, connB := newSimPair(0, false)
	pubA, privA := genIdentity(t)
	pubB, privB := genIdentity(t)
	a, err := NewSession(SessionConfig{SessionID: "s-defer", LocalIdentity: privA, RemoteIdentity: pubB, Caller: true, RelayConn: connA, RelayPeer: simAddr("b"), AllowDirect: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewSession(SessionConfig{SessionID: "s-defer", LocalIdentity: privB, RemoteIdentity: pubA, DeferDirectCandidates: true, Caller: false, RelayConn: connB, RelayPeer: simAddr("a"), AllowDirect: true})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	offerRaw, err := a.CreateOffer()
	if err != nil {
		t.Fatal(err)
	}
	answerRaw, err := b.AcceptOffer(offerRaw)
	if err != nil {
		t.Fatal(err)
	}
	var ans SignalPayload
	if err := json.Unmarshal(answerRaw, &ans); err != nil {
		t.Fatal(err)
	}
	if len(ans.Candidates) != 0 {
		t.Fatalf("expected deferred candidates to be omitted from answer, got %v", ans.Candidates)
	}
	if err := a.AcceptAnswer(answerRaw); err != nil {
		t.Fatal(err)
	}
	if err := b.PublishDirectCandidates(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		n := len(a.directPeers)
		a.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("caller did not receive encrypted direct candidates after PublishDirectCandidates")
}
