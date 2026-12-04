package ndlink

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	kindProbe         byte = 1
	kindProbeAck      byte = 2
	kindData          byte = 3
	kindDataAck       byte = 4
	kindVideo         byte = 5
	kindVideoNack     byte = 6
	kindVideoFeedback byte = 7
	kindClose         byte = 8
	kindAudio         byte = 9
	kindCandidates    byte = 10
)

var channelNames = [5]string{"control", "files", "filemeta", "automation", "automation-stop"}

type SignalPayload struct {
	Pub        []byte   `json:"pub"`
	Sig        []byte   `json:"sig"`
	Candidates []string `json:"candidates,omitempty"`
}

// SessionConfig 設定單一端對端加密連線。
type SessionConfig struct {
	SessionID             string
	LocalIdentity         ed25519.PrivateKey
	RemoteIdentity        ed25519.PublicKey
	DeferDirectCandidates bool
	Caller                bool
	RelayConn             net.PacketConn
	RelayPeer             net.Addr
	DirectConn            net.PacketConn // 若為 nil 且 AllowDirect 為 true，會自動開啟本地 UDP socket
	AllowDirect           bool
}

// Session 管理 X25519+AES-GCM 加密會話、直連／中繼路徑與 5 條可靠通道及影像軌道。
type Session struct {
	cfg        SessionConfig
	crypto     *cryptoState
	directConn net.PacketConn
	ownsDirect bool

	mu             sync.Mutex
	directPeers    []net.Addr
	activeDirect   net.Addr
	connected      bool
	connectedKind  string
	lastRecvAt     time.Time
	channels       [5]*DataChannel
	videoTx        videoSender
	videoRx        *videoReceiver
	videoCh        chan VideoFrame
	audioCh        chan []byte
	onVideo        func(VideoFrame)
	onVideoLoss    func()
	onAudio        func([]byte)
	onFeedback     func(fractionLost uint8, totalLost uint32, wantKeyframe bool)
	onStateChange  func(string)
	closed         atomic.Bool
	done           chan struct{}
	closeOnce      sync.Once
}

func NewSession(cfg SessionConfig) (*Session, error) {
	if cfg.SessionID == "" || len(cfg.LocalIdentity) != ed25519.PrivateKeySize || len(cfg.RemoteIdentity) != ed25519.PublicKeySize {
		return nil, errors.New("無效的端對端身分金鑰或會話識別碼")
	}
	cs, err := newCryptoState()
	if err != nil {
		return nil, err
	}
	s := &Session{
		cfg:     cfg,
		crypto:  cs,
		videoRx: newVideoReceiver(),
		videoCh: make(chan VideoFrame, 16),
		audioCh: make(chan []byte, 16),
		done:    make(chan struct{}),
	}
	if cfg.DirectConn != nil {
		s.directConn = cfg.DirectConn
	} else if cfg.AllowDirect {
		if udp, err := net.ListenPacket("udp4", ":0"); err == nil {
			if c, ok := udp.(*net.UDPConn); ok {
				_ = c.SetReadBuffer(4 * 1024 * 1024)
				_ = c.SetWriteBuffer(4 * 1024 * 1024)
			}
			s.directConn = udp
			s.ownsDirect = true
		}
	}
	onViolation := func() { go s.Close() }
	for i, name := range channelNames {
		highPrio := name != "files"
		s.channels[i] = newDataChannel(byte(i), name, highPrio, s.emitPacket, nil, onViolation)
	}
	return s, nil
}

func (s *Session) Channel(name string) *DataChannel {
	for i, n := range channelNames {
		if n == name {
			return s.channels[i]
		}
	}
	return nil
}

func (s *Session) OnVideo(fn func(VideoFrame)) {
	s.mu.Lock()
	s.onVideo = fn
	s.mu.Unlock()
}

func (s *Session) OnVideoLoss(fn func()) {
	s.mu.Lock()
	s.onVideoLoss = fn
	s.mu.Unlock()
}

func (s *Session) OnAudio(fn func([]byte)) {
	s.mu.Lock()
	s.onAudio = fn
	s.mu.Unlock()
}

func (s *Session) OnFeedback(fn func(fractionLost uint8, totalLost uint32, wantKeyframe bool)) {
	s.mu.Lock()
	s.onFeedback = fn
	s.mu.Unlock()
}

func (s *Session) OnStateChange(fn func(string)) {
	s.mu.Lock()
	s.onStateChange = fn
	s.mu.Unlock()
}

func (s *Session) localCandidates() []string {
	if s.directConn == nil {
		return nil
	}
	udpAddr, ok := s.directConn.LocalAddr().(*net.UDPAddr)
	if !ok || udpAddr.Port == 0 {
		return nil
	}
	if !udpAddr.IP.IsUnspecified() && udpAddr.IP != nil {
		return []string{udpAddr.String()}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if v4 := ipnet.IP.To4(); v4 != nil && !v4.IsLoopback() {
					out = append(out, net.JoinHostPort(v4.String(), itoa(udpAddr.Port)))
				}
			}
		}
	}
	// 同機測試時補上 127.0.0.1 候選位址以便本地直連。
	out = append(out, net.JoinHostPort("127.0.0.1", itoa(udpAddr.Port)))
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func offerSignDigest(sessionID string, callerPub []byte) []byte {
	h := sha256.New()
	h.Write([]byte("NanoDesk ndlink offer v1\x00"))
	h.Write([]byte(sessionID))
	h.Write([]byte{0})
	h.Write(callerPub)
	return h.Sum(nil)
}

func answerSignDigest(sessionID string, callerPub, calleePub []byte) []byte {
	h := sha256.New()
	h.Write([]byte("NanoDesk ndlink answer v1\x00"))
	h.Write([]byte(sessionID))
	h.Write([]byte{0})
	h.Write(callerPub)
	h.Write(calleePub)
	return h.Sum(nil)
}

func (s *Session) CreateOffer() ([]byte, error) {
	sig := ed25519.Sign(s.cfg.LocalIdentity, offerSignDigest(s.cfg.SessionID, s.crypto.pubBytes))
	return json.Marshal(SignalPayload{
		Pub:        s.crypto.pubBytes,
		Sig:        sig,
		Candidates: s.localCandidates(),
	})
}

func (s *Session) AcceptOffer(raw []byte) ([]byte, error) {
	var p SignalPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Pub) != 32 || len(p.Sig) != ed25519.SignatureSize {
		return nil, errors.New("無效的金鑰交換簽章格式")
	}
	if !ed25519.Verify(s.cfg.RemoteIdentity, offerSignDigest(s.cfg.SessionID, p.Pub), p.Sig) {
		return nil, errors.New("對端 Offer 身分簽章驗證失敗，疑似遭遇中間人攻擊")
	}
	if err := s.applyRemoteSignal(p); err != nil {
		return nil, err
	}
	s.startLoops()
	var cands []string
	if !s.cfg.DeferDirectCandidates {
		cands = s.localCandidates()
	}
	sig := ed25519.Sign(s.cfg.LocalIdentity, answerSignDigest(s.cfg.SessionID, p.Pub, s.crypto.pubBytes))
	return json.Marshal(SignalPayload{
		Pub:        s.crypto.pubBytes,
		Sig:        sig,
		Candidates: cands,
	})
}

func (s *Session) AcceptAnswer(raw []byte) error {
	var p SignalPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if len(p.Pub) != 32 || len(p.Sig) != ed25519.SignatureSize {
		return errors.New("無效的金鑰交換簽章格式")
	}
	if !ed25519.Verify(s.cfg.RemoteIdentity, answerSignDigest(s.cfg.SessionID, s.crypto.pubBytes, p.Pub), p.Sig) {
		return errors.New("對端 Answer 身分簽章驗證失敗，疑似遭遇中間人攻擊")
	}
	if err := s.applyRemoteSignal(p); err != nil {
		return err
	}
	s.startLoops()
	return nil
}

func (s *Session) applyRemoteSignal(p SignalPayload) error {
	if err := s.crypto.setRemoteKey(p.Pub, s.cfg.Caller); err != nil {
		return err
	}
	var addrs []net.Addr
	for _, c := range p.Candidates {
		if udp, err := net.ResolveUDPAddr("udp4", c); err == nil {
			addrs = append(addrs, udp)
		}
	}
	s.mu.Lock()
	s.directPeers = addrs
	s.lastRecvAt = time.Now()
	s.mu.Unlock()
	return nil
}

// PublishDirectCandidates 於授權成功後透過加密通道傳送本機直連候選位址，避免未授權前洩漏內網拓撲。
func (s *Session) PublishDirectCandidates() error {
	if s.closed.Load() || s.directConn == nil {
		return nil
	}
	cands := s.localCandidates()
	if len(cands) == 0 {
		return nil
	}
	raw, err := json.Marshal(cands)
	if err != nil {
		return err
	}
	return s.emitPacket(kindCandidates, raw, true)
}

func (s *Session) startLoops() {
	if s.cfg.RelayConn != nil {
		go s.readLoop(s.cfg.RelayConn, false)
	}
	if s.directConn != nil {
		go s.readLoop(s.directConn, true)
	}
	go s.videoDeliverLoop()
	go s.audioDeliverLoop()
	go s.tickLoop()
	s.sendProbes()
}

func (s *Session) sendProbes() {
	if s.closed.Load() {
		return
	}
	pkt, err := s.crypto.seal(kindProbe, []byte{1})
	if err != nil {
		return
	}
	if s.cfg.RelayConn != nil && s.cfg.RelayPeer != nil {
		_, _ = s.cfg.RelayConn.WriteTo(pkt, s.cfg.RelayPeer)
	}
	if s.directConn != nil {
		s.mu.Lock()
		peers := append([]net.Addr(nil), s.directPeers...)
		s.mu.Unlock()
		for _, addr := range peers {
			_, _ = s.directConn.WriteTo(pkt, addr)
		}
	}
}

func (s *Session) emitPacket(kind byte, payload []byte, _ bool) error {
	if s.closed.Load() {
		return net.ErrClosed
	}
	pkt, err := s.crypto.seal(kind, payload)
	if err != nil {
		return err
	}
	s.mu.Lock()
	directAddr := s.activeDirect
	s.mu.Unlock()

	if directAddr != nil && s.directConn != nil {
		_, err = s.directConn.WriteTo(pkt, directAddr)
		return err
	}
	if s.cfg.RelayConn != nil && s.cfg.RelayPeer != nil {
		_, err = s.cfg.RelayConn.WriteTo(pkt, s.cfg.RelayPeer)
		return err
	}
	return errors.New("無可用的傳輸路徑")
}

func (s *Session) WriteVideo(annexB []byte, ts uint32, keyframe bool) error {
	if s.closed.Load() {
		return net.ErrClosed
	}
	frags := s.videoTx.packetize(annexB, ts, keyframe)
	for _, f := range frags {
		if err := s.emitPacket(kindVideo, f, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) WriteAudio(payload []byte) error {
	if s.closed.Load() || len(payload) == 0 || len(payload) > 1100 {
		return nil
	}
	return s.emitPacket(kindAudio, payload, true)
}

func (s *Session) RequestKeyframe() {
	var buf [6]byte
	buf[5] = 1 // wantKeyframe = true
	_ = s.emitPacket(kindVideoFeedback, buf[:], true)
}

func (s *Session) readLoop(conn net.PacketConn, isDirect bool) {
	buf := make([]byte, maxWirePacket+256)
	for {
		n, src, err := conn.ReadFrom(buf)
		if err != nil {
			if s.closed.Load() {
				return
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		kind, plain, err := s.crypto.open(buf[:n])
		if err != nil {
			continue
		}
		s.onPacketAccepted(kind, plain, src, isDirect)
	}
}

func (s *Session) onPacketAccepted(kind byte, plain []byte, src net.Addr, isDirect bool) {
	now := time.Now()
	s.mu.Lock()
	s.lastRecvAt = now
	firstConnect := !s.connected
	promotedDirect := false
	if isDirect && src != nil && s.activeDirect == nil {
		s.activeDirect = src
		promotedDirect = true
	}
	var notifyStates []string
	if firstConnect {
		s.connected = true
		for _, ch := range s.channels {
			ch.markOpen()
		}
		notifyStates = append(notifyStates, "connected")
	}
	if promotedDirect {
		s.connectedKind = "直連"
		notifyStates = append(notifyStates, "直連")
	} else if firstConnect && s.connectedKind == "" {
		s.connectedKind = "中繼"
		notifyStates = append(notifyStates, "中繼")
	}
	cb := s.onStateChange
	s.mu.Unlock()

	if cb != nil {
		for _, st := range notifyStates {
			cb(st)
		}
	}

	switch kind {
	case kindProbe:
		if ack, err := s.crypto.seal(kindProbeAck, []byte{1}); err == nil {
			if isDirect && s.directConn != nil && src != nil {
				_, _ = s.directConn.WriteTo(ack, src)
			} else if s.cfg.RelayConn != nil && s.cfg.RelayPeer != nil {
				_, _ = s.cfg.RelayConn.WriteTo(ack, s.cfg.RelayPeer)
			}
		}
	case kindProbeAck:
		// 路徑已在上方標記完成。
	case kindData:
		if len(plain) >= reliableHdrSize {
			id := plain[0]
			if int(id) < len(s.channels) {
				seq := binary.BigEndian.Uint32(plain[1:5])
				flags := plain[5]
				s.channels[id].handleSegment(seq, flags, plain[reliableHdrSize:])
			}
		}
	case kindDataAck:
		if len(plain) >= reliableAckBytes {
			id := plain[0]
			if int(id) < len(s.channels) {
				cumAck := binary.BigEndian.Uint32(plain[1:5])
				bitmap := binary.BigEndian.Uint64(plain[5:13])
				s.channels[id].handleAck(cumAck, bitmap)
			}
		}
	case kindVideo:
		frames, nacks, needKey := s.videoRx.push(plain, now)
		if len(nacks) > 0 {
			s.sendVideoNack(nacks)
		}
		if needKey {
			s.RequestKeyframe()
			s.notifyVideoLoss()
		}
		s.enqueueVideo(frames)
	case kindVideoNack:
		count := len(plain) / 6
		if count > 0 {
			reqs := make([]fragNack, count)
			for i := 0; i < count; i++ {
				reqs[i] = fragNack{
					frameID: binary.BigEndian.Uint32(plain[i*6 : i*6+4]),
					fragIdx: binary.BigEndian.Uint16(plain[i*6+4 : i*6+6]),
				}
			}
			for _, raw := range s.videoTx.lookupFragNack(reqs) {
				_ = s.emitPacket(kindVideo, raw, true)
			}
		}
	case kindVideoFeedback:
		if len(plain) >= 6 {
			frac := plain[0]
			total := binary.BigEndian.Uint32(plain[1:5])
			wantKey := plain[5] != 0
			s.mu.Lock()
			fcb := s.onFeedback
			s.mu.Unlock()
			if fcb != nil {
				fcb(frac, total, wantKey)
			}
		}
	case kindAudio:
		if len(plain) > 0 {
			cp := make([]byte, len(plain))
			copy(cp, plain)
			select {
			case s.audioCh <- cp:
			case <-s.done:
			default:
				select {
				case <-s.audioCh:
				default:
				}
				select {
				case s.audioCh <- cp:
				default:
				}
			}
		}
	case kindCandidates:
		var cands []string
		if json.Unmarshal(plain, &cands) == nil && len(cands) > 0 && len(cands) <= 32 {
			var addrs []net.Addr
			for _, c := range cands {
				if udp, err := net.ResolveUDPAddr("udp4", c); err == nil {
					addrs = append(addrs, udp)
				}
			}
			if len(addrs) > 0 {
				s.mu.Lock()
				s.directPeers = addrs
				s.mu.Unlock()
				s.sendProbes()
			}
		}
	case kindClose:
		_ = s.Close()
	}
}

func (s *Session) sendVideoNack(reqs []fragNack) {
	if len(reqs) == 0 {
		return
	}
	buf := make([]byte, len(reqs)*6)
	for i, req := range reqs {
		binary.BigEndian.PutUint32(buf[i*6:i*6+4], req.frameID)
		binary.BigEndian.PutUint16(buf[i*6+4:i*6+6], req.fragIdx)
	}
	_ = s.emitPacket(kindVideoNack, buf, true)
}

func (s *Session) notifyVideoLoss() {
	s.mu.Lock()
	cb := s.onVideoLoss
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (s *Session) enqueueVideo(frames []VideoFrame) {
	if len(frames) == 0 {
		return
	}
	for _, f := range frames {
		select {
		case s.videoCh <- f:
		case <-s.done:
			return
		default:
			// 佇列滿時丟棄最舊影格並請求關鍵幀，絕不阻塞 readLoop 收包。
			select {
			case <-s.videoCh:
			default:
			}
			select {
			case s.videoCh <- f:
			case <-s.done:
				return
			default:
			}
			s.RequestKeyframe()
			s.notifyVideoLoss()
		}
	}
}

func (s *Session) videoDeliverLoop() {
	for {
		select {
		case <-s.done:
			return
		case f := <-s.videoCh:
			s.mu.Lock()
			vcb := s.onVideo
			s.mu.Unlock()
			if vcb != nil {
				vcb(f)
			}
		}
	}
}

func (s *Session) audioDeliverLoop() {
	for {
		select {
		case <-s.done:
			return
		case pkt := <-s.audioCh:
			s.mu.Lock()
			acb := s.onAudio
			s.mu.Unlock()
			if acb != nil {
				acb(pkt)
			}
		}
	}
}

func (s *Session) tickLoop() {
	fastTick := time.NewTicker(5 * time.Millisecond)
	probeTick := time.NewTicker(1500 * time.Millisecond)
	defer fastTick.Stop()
	defer probeTick.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-fastTick.C:
			for _, ch := range s.channels {
				ch.tickRetransmit(now)
			}
			frames, nacks, needKey, emitFb, frac, total := s.videoRx.tick(now)
			if len(nacks) > 0 {
				s.sendVideoNack(nacks)
			}
			if needKey {
				s.notifyVideoLoss()
			}
			s.enqueueVideo(frames)
			if needKey || emitFb {
				var fb [6]byte
				fb[0] = frac
				binary.BigEndian.PutUint32(fb[1:5], total)
				if needKey {
					fb[5] = 1
				}
				_ = s.emitPacket(kindVideoFeedback, fb[:], true)
			}
		case <-probeTick.C:
			s.sendProbes()
		}
	}
}

func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		if pkt, err := s.crypto.seal(kindClose, []byte{1}); err == nil {
			s.mu.Lock()
			directAddr := s.activeDirect
			s.mu.Unlock()
			if directAddr != nil && s.directConn != nil {
				_, _ = s.directConn.WriteTo(pkt, directAddr)
			} else if s.cfg.RelayConn != nil && s.cfg.RelayPeer != nil {
				_, _ = s.cfg.RelayConn.WriteTo(pkt, s.cfg.RelayPeer)
			}
		}
		s.closed.Store(true)
		close(s.done)
		for _, ch := range s.channels {
			_ = ch.Close()
		}
		if s.ownsDirect && s.directConn != nil {
			_ = s.directConn.Close()
		}
		s.mu.Lock()
		cb := s.onStateChange
		s.mu.Unlock()
		if cb != nil {
			cb("closed")
		}
	})
	return nil
}
