package clipboard

import (
	"errors"
	"strconv"
	"sync"
	"time"
)

const (
	defaultAckTimeout          = 5 * time.Second
	maxTransientCaptureRetries = 3
	maxProtocolRetries         = 2
	seenChangeWindowSize       = 32
)

// PlatformAdapter 封裝單一作業系統的剪貼簿讀寫與變更監聽能力
type PlatformAdapter interface {
	Capabilities() Capabilities
	Sequence() uint32
	Read(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error)
	Write(snap UnifiedSnapshot, expectedSeq uint32) (newSeq uint32, err error)
	Watch(stop <-chan struct{}, interval time.Duration, onChanged func(seq uint32))
}

// PlatformManager 為程序內單例，持有唯一 PlatformAdapter 與單一 Watch 來源，
// 並序列化 Host 實體剪貼簿寫入與權威版本仲裁。
type PlatformManager struct {
	adapter PlatformAdapter

	writeMu     sync.Mutex
	hostVersion uint32

	mu                  sync.Mutex
	sessions            map[string]*SyncCoordinator
	remoteInstalledSeq  uint32
	remoteSourceSession string
	stopCh              chan struct{}
	watchDone           chan struct{}
}

var (
	defaultMgrOnce sync.Once
	defaultMgr     *PlatformManager
)

// DefaultPlatformManager 回傳程序內共用的剪貼簿平台管理器單例
func DefaultPlatformManager() *PlatformManager {
	defaultMgrOnce.Do(func() {
		defaultMgr = NewPlatformManager(NewPlatformAdapter())
	})
	return defaultMgr
}

// NewPlatformManager 建立程序內共用的剪貼簿平台管理器
func NewPlatformManager(adapter PlatformAdapter) *PlatformManager {
	return &PlatformManager{
		adapter:     adapter,
		hostVersion: 1,
		sessions:    make(map[string]*SyncCoordinator),
	}
}

// Capabilities 回報底層平台能力
func (m *PlatformManager) Capabilities() Capabilities {
	return m.adapter.Capabilities()
}

// Sequence 回傳目前平台剪貼簿序號
func (m *PlatformManager) Sequence() uint32 {
	return m.adapter.Sequence()
}

// HostVersion 取得目前 Host 權威版本號
func (m *PlatformManager) HostVersion() uint32 {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	return m.hostVersion
}

// Start 啟動全程序唯一的剪貼簿變更監聽協程
func (m *PlatformManager) Start(interval time.Duration) {
	m.mu.Lock()
	if m.stopCh != nil {
		m.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	done := make(chan struct{})
	m.stopCh = stopCh
	m.watchDone = done
	m.mu.Unlock()

	go func() {
		defer close(done)
		m.adapter.Watch(stopCh, interval, func(seq uint32) {
			m.dispatchLocalChange(seq)
		})
	}()
}

// Stop 停止剪貼簿監聽協程並等待退出
func (m *PlatformManager) Stop() {
	m.mu.Lock()
	stopCh := m.stopCh
	done := m.watchDone
	m.stopCh = nil
	m.watchDone = nil
	m.mu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
	if done != nil {
		<-done
	}
}

// Register 註冊一個 Session 的 SyncCoordinator
func (m *PlatformManager) Register(c *SyncCoordinator) {
	if c == nil {
		return
	}
	m.mu.Lock()
	m.sessions[c.sessionID] = c
	m.mu.Unlock()
}

// Unregister 移除已斷線或關閉的 Session
func (m *PlatformManager) Unregister(sessionID string) {
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
}

// IsRemoteInstalled 回報指定本機序號是否為遠端寫入所產生，防止跨 Session 轉發
func (m *PlatformManager) IsRemoteInstalled(seq uint32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return seq != 0 && seq == m.remoteInstalledSeq
}

func (m *PlatformManager) dispatchLocalChange(seq uint32) {
	if seq == 0 {
		return
	}
	m.mu.Lock()
	if seq == m.remoteInstalledSeq {
		m.mu.Unlock()
		return
	}
	// 本機使用者主動產生新變更：清除舊遠端安裝標記並推進 Host 權威版本
	m.remoteInstalledSeq = 0
	m.remoteSourceSession = ""
	targets := make([]*SyncCoordinator, 0, len(m.sessions))
	for _, c := range m.sessions {
		targets = append(targets, c)
	}
	m.mu.Unlock()

	m.writeMu.Lock()
	m.hostVersion++
	hostVer := m.hostVersion
	m.writeMu.Unlock()

	for _, c := range targets {
		if c.isHost {
			c.onHostVersionAdvanced(hostVer)
		}
		c.OnLocalChanged(seq)
	}
}

// installRemote 在序列化鎖定下執行遠端快照寫入與 Host 版本仲裁
func (m *PlatformManager) installRemote(sessionID string, isHost bool, baseVersion uint32, snap UnifiedSnapshot, writeOverride func(UnifiedSnapshot, uint32) (uint32, error)) (newVer uint32, newSeq uint32, nackReason string, err error) {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	if isHost && baseVersion != m.hostVersion {
		return m.hostVersion, 0, NackConflict, errVersionConflict
	}

	expectedSeq := m.adapter.Sequence()
	if !snap.Empty() {
		var writtenSeq uint32
		var writeErr error
		if writeOverride != nil && snap.Files != nil {
			writtenSeq, writeErr = writeOverride(snap, expectedSeq)
		} else {
			writtenSeq, writeErr = m.adapter.Write(snap, expectedSeq)
		}
		if writeErr != nil {
			reason := NackError
			if errors.Is(writeErr, ErrTransient) {
				reason = NackRetry
			}
			return m.hostVersion, 0, reason, writeErr
		}
		newSeq = writtenSeq
		m.mu.Lock()
		m.remoteInstalledSeq = writtenSeq
		m.remoteSourceSession = sessionID
		m.mu.Unlock()
	}

	if isHost {
		m.hostVersion++
		return m.hostVersion, newSeq, "", nil
	}
	return baseVersion, newSeq, "", nil
}

// CoordinatorConfig 設定單一 Session 的 SyncCoordinator 行為與安全回呼
type CoordinatorConfig struct {
	SessionID     string
	IsHost        bool
	Manager       *PlatformManager
	MaxBytes      int64
	AckTimeout    time.Duration
	Allowed       func() bool
	ReadOverride  func(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error)
	WriteOverride func(snap UnifiedSnapshot, expectedSeq uint32) (uint32, error)
	OnPaste       func()
	Send          func(msg any) error
	OnError       func(err error)
}

type pendingPublication struct {
	changeNum uint64
	changeID  string
	localSeq  uint32
	retries   int
	timer     *time.Timer
}

// SyncCoordinator 管理單一 Session 的剪貼簿同步狀態、去重與衝突重試
type SyncCoordinator struct {
	sessionID     string
	isHost        bool
	manager       *PlatformManager
	maxBytes      int64
	ackTimeout    time.Duration
	allowed       func() bool
	readOverride  func(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error)
	writeOverride func(snap UnifiedSnapshot, expectedSeq uint32) (uint32, error)
	onPaste       func()
	send          func(any) error
	onError       func(error)

	mu                 sync.Mutex
	closed             bool
	autoEnabled        bool
	localSeq           uint32
	protocolVersion    uint32
	remoteConfirmedVer uint32
	nextChangeNum      uint64
	pendingPub         *pendingPublication
	hasQueuedLocal     bool
	queuedLocalSeq     uint32
	queuedPaste        bool
	retryTimer         *time.Timer

	// 冪等性滑動視窗：記錄最近處理的 changeID 並拒絕已淘汰之過期請求
	seenOrder     []uint64
	seenAcks      map[uint64]ClipAck
	evictedMaxID  uint64
}

// NewSyncCoordinator 建立並向 PlatformManager 註冊 Session 協調器
func NewSyncCoordinator(cfg CoordinatorConfig) *SyncCoordinator {
	timeout := cfg.AckTimeout
	if timeout <= 0 {
		timeout = defaultAckTimeout
	}
	c := &SyncCoordinator{
		sessionID:     cfg.SessionID,
		isHost:        cfg.IsHost,
		manager:       cfg.Manager,
		maxBytes:      cfg.MaxBytes,
		ackTimeout:    timeout,
		allowed:       cfg.Allowed,
		readOverride:  cfg.ReadOverride,
		writeOverride: cfg.WriteOverride,
		onPaste:       cfg.OnPaste,
		send:          cfg.Send,
		onError:       cfg.OnError,
		seenAcks:      make(map[uint64]ClipAck, seenChangeWindowSize),
	}
	if cfg.IsHost && cfg.Manager != nil {
		c.protocolVersion = cfg.Manager.HostVersion()
	}
	if cfg.Manager != nil {
		cfg.Manager.Register(c)
	}
	return c
}

// Close 關閉協調器並清理所有計時器、待發布狀態與滑動視窗
func (c *SyncCoordinator) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	if c.pendingPub != nil && c.pendingPub.timer != nil {
		c.pendingPub.timer.Stop()
	}
	c.pendingPub = nil
	if c.retryTimer != nil {
		c.retryTimer.Stop()
		c.retryTimer = nil
	}
	c.hasQueuedLocal = false
	c.queuedPaste = false
	c.seenOrder = nil
	c.seenAcks = nil
	c.mu.Unlock()

	if c.manager != nil {
		c.manager.Unregister(c.sessionID)
	}
}

// SetAutoEnabled 設定此 Session 是否啟用自動雙向同步
func (c *SyncCoordinator) SetAutoEnabled(enabled bool) {
	c.mu.Lock()
	c.autoEnabled = enabled
	c.mu.Unlock()
}

func (c *SyncCoordinator) isAllowed() bool {
	return c.allowed == nil || c.allowed()
}

func (c *SyncCoordinator) reportError(err error) {
	if err != nil && c.onError != nil {
		c.onError(err)
	}
}

func (c *SyncCoordinator) onHostVersionAdvanced(ver uint32) {
	c.mu.Lock()
	if !c.closed && ver > c.protocolVersion {
		c.protocolVersion = ver
	}
	c.mu.Unlock()
}

// OnReady 處理握手完成後對等端回覆的初始協議版本
func (c *SyncCoordinator) OnReady(version uint32) {
	c.mu.Lock()
	if !c.closed {
		c.protocolVersion = version
	}
	c.mu.Unlock()
}

// OnLocalChanged 接收來自 PlatformManager 的本機變更通知
func (c *SyncCoordinator) OnLocalChanged(seq uint32) {
	c.mu.Lock()
	if c.closed || !c.autoEnabled || seq == 0 || seq == c.localSeq {
		c.mu.Unlock()
		return
	}
	if !c.isAllowed() {
		c.mu.Unlock()
		return
	}
	if c.pendingPub != nil {
		// 等待 ACK 期間僅記錄最新待傳序號，不使用過期 base 立即發布
		c.hasQueuedLocal = true
		c.queuedLocalSeq = seq
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	c.publishSequence(seq, 0)
}

var (
	errClipNotAllowed  = errors.New("not authorized")
	errClipTimeout     = errors.New("clipboard ack timeout")
	errVersionConflict = errors.New("version conflict")
)

// TriggerManualPush 主動擷取目前本機剪貼簿並送出（可指定 paste=true）
func (c *SyncCoordinator) TriggerManualPush(paste bool) error {
	if !c.isAllowed() {
		return errClipNotAllowed
	}
	snap, outcome, seq, err := c.readSnapshot()
	if err != nil {
		return err
	}
	if outcome == ReadRestricted {
		return ErrRestricted
	}
	if (outcome == ReadEmpty || snap.Empty()) && !paste {
		return nil
	}
	c.sendSnapshot(snap, seq, paste, 0)
	return nil
}

func (c *SyncCoordinator) sendNack(reason, change, msg string) {
	_ = c.send(ClipNack{
		Type:    MsgClipNack,
		Reason:  reason,
		Version: c.currentVersion(),
		Change:  change,
		Message: msg,
	})
}

// HandlePull 處理遠端主動拉取請求（clip_pull），回傳最新 clip_push 或 clip_nack
func (c *SyncCoordinator) HandlePull(msg ClipPull) {
	if !c.isAllowed() {
		c.sendNack(NackError, msg.Change, errClipNotAllowed.Error())
		return
	}
	snap, outcome, seq, err := c.readSnapshot()
	if err != nil || outcome == ReadRestricted {
		reason, text := NackError, "restricted"
		if err != nil {
			text = err.Error()
			if errors.Is(err, ErrTransient) {
				reason = NackRetry
			}
		}
		c.sendNack(reason, msg.Change, text)
		return
	}
	if outcome == ReadEmpty || snap.Empty() {
		_ = c.send(ClipPush{Type: MsgClipPush, Base: c.currentVersion(), Change: msg.Change})
		return
	}
	c.sendSnapshot(snap, seq, false, 0)
}

func (c *SyncCoordinator) readSnapshot() (UnifiedSnapshot, ReadOutcome, uint32, error) {
	if c.readOverride != nil {
		return c.readOverride(c.maxBytes)
	}
	return c.manager.adapter.Read(c.maxBytes)
}

func (c *SyncCoordinator) publishSequence(targetSeq uint32, transientAttempt int) {
	c.mu.Lock()
	if c.closed || !c.autoEnabled || !c.isAllowed() || c.pendingPub != nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	snap, outcome, seq, err := c.readSnapshot()
	if err != nil {
		if errors.Is(err, ErrTransient) && transientAttempt < maxTransientCaptureRetries {
			c.scheduleRetry(targetSeq, transientAttempt+1)
			return
		}
		c.reportError(err)
		return
	}
	if outcome == ReadRestricted {
		return
	}
	if outcome == ReadEmpty || snap.Empty() {
		c.mu.Lock()
		c.localSeq = seq
		c.mu.Unlock()
		return
	}
	if c.manager.IsRemoteInstalled(seq) {
		return
	}

	c.sendSnapshot(snap, seq, false, 0)
}

func (c *SyncCoordinator) scheduleRetry(targetSeq uint32, attempt int) {
	delay := time.Duration(30*(1<<(attempt-1))) * time.Millisecond
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.retryTimer != nil {
		c.retryTimer.Stop()
	}
	c.retryTimer = time.AfterFunc(delay, func() {
		c.publishSequence(targetSeq, attempt)
	})
	c.mu.Unlock()
}

func (c *SyncCoordinator) sendSnapshot(snap UnifiedSnapshot, seq uint32, paste bool, protocolRetries int) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.pendingPub != nil {
		c.hasQueuedLocal = true
		c.queuedLocalSeq = seq
		if paste {
			c.queuedPaste = true
		}
		c.mu.Unlock()
		return
	}
	c.nextChangeNum++
	num := c.nextChangeNum
	id := strconv.FormatUint(num, 10)
	base := c.protocolVersion
	if c.isHost && c.manager != nil {
		if hv := c.manager.HostVersion(); hv > base {
			base = hv
			c.protocolVersion = hv
		}
	}
	c.localSeq = seq

	pub := &pendingPublication{
		changeNum: num,
		changeID:  id,
		localSeq:  seq,
		retries:   protocolRetries,
	}
	pub.timer = time.AfterFunc(c.ackTimeout, func() {
		c.handleAckTimeout(num)
	})
	c.pendingPub = pub
	c.mu.Unlock()

	if err := c.send(ClipPush{Type: MsgClipPush, Base: base, Change: id, Batch: snap.Batch, Files: snap.Files, Paste: paste}); err != nil {
		c.mu.Lock()
		if c.pendingPub != nil && c.pendingPub.changeNum == num {
			if c.pendingPub.timer != nil {
				c.pendingPub.timer.Stop()
			}
			c.pendingPub = nil
		}
		c.mu.Unlock()
		c.reportError(err)
	}
}

func (c *SyncCoordinator) handleAckTimeout(num uint64) {
	c.mu.Lock()
	if c.closed || c.pendingPub == nil || c.pendingPub.changeNum != num {
		c.mu.Unlock()
		return
	}
	c.pendingPub = nil
	c.mu.Unlock()
	c.reportError(errClipTimeout)
	c.flushQueuedLocal()
}

func (c *SyncCoordinator) flushQueuedLocal() {
	c.mu.Lock()
	if c.closed || !c.hasQueuedLocal || c.pendingPub != nil {
		c.mu.Unlock()
		return
	}
	seq, paste := c.queuedLocalSeq, c.queuedPaste
	c.hasQueuedLocal, c.queuedLocalSeq, c.queuedPaste = false, 0, false
	c.mu.Unlock()

	if paste {
		_ = c.TriggerManualPush(true)
		return
	}
	c.publishSequence(seq, 0)
}

// HandlePush 處理遠端送入的 clip_push，確保冪等性、權限、檔案驗證與 Host 版本仲裁
func (c *SyncCoordinator) HandlePush(msg ClipPush) {
	if !c.isAllowed() {
		c.sendNack(NackError, msg.Change, errClipNotAllowed.Error())
		return
	}
	num, err := ParseChangeID(msg.Change)
	if err != nil {
		c.sendNack(NackError, msg.Change, err.Error())
		return
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if num <= c.evictedMaxID {
		c.mu.Unlock()
		c.sendNack(NackError, msg.Change, "stale changeID")
		return
	}
	if prevAck, exists := c.seenAcks[num]; exists {
		c.mu.Unlock()
		_ = c.send(prevAck)
		return
	}
	c.mu.Unlock()

	if msg.Files != nil {
		if err := msg.Files.Validate(c.maxBytes); err != nil {
			c.sendNack(NackError, msg.Change, err.Error())
			return
		}
	}

	newVer, newSeq, nackReason, installErr := c.manager.installRemote(c.sessionID, c.isHost, msg.Base, UnifiedSnapshot{Batch: msg.Batch, Files: msg.Files}, c.writeOverride)
	if installErr != nil {
		if nackReason == NackConflict {
			c.onHostVersionAdvanced(newVer)
		}
		_ = c.send(ClipNack{Type: MsgClipNack, Reason: nackReason, Version: newVer, Change: msg.Change, Message: installErr.Error()})
		return
	}

	if msg.Paste && c.onPaste != nil {
		c.onPaste()
	}

	ack := ClipAck{Type: MsgClipAck, Version: newVer, Change: msg.Change}
	c.mu.Lock()
	if !c.closed {
		c.protocolVersion = newVer
		if newSeq != 0 {
			c.localSeq = newSeq
		}
		c.recordSeenAckLocked(num, ack)
	}
	c.mu.Unlock()

	_ = c.send(ack)
}

func (c *SyncCoordinator) recordSeenAckLocked(num uint64, ack ClipAck) {
	if _, exists := c.seenAcks[num]; exists {
		return
	}
	if len(c.seenOrder) >= seenChangeWindowSize {
		oldest := c.seenOrder[0]
		c.seenOrder = c.seenOrder[1:]
		delete(c.seenAcks, oldest)
		if oldest > c.evictedMaxID {
			c.evictedMaxID = oldest
		}
	}
	c.seenOrder = append(c.seenOrder, num)
	c.seenAcks[num] = ack
}

func (c *SyncCoordinator) currentVersion() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.protocolVersion
}

func (c *SyncCoordinator) takePendingLocked(change string) (*pendingPublication, bool) {
	num, err := ParseChangeID(change)
	if err != nil {
		c.reportError(err)
		return nil, false
	}
	c.mu.Lock()
	if c.closed || c.pendingPub == nil || c.pendingPub.changeNum != num {
		c.mu.Unlock()
		return nil, false
	}
	pub := c.pendingPub
	if pub.timer != nil {
		pub.timer.Stop()
	}
	c.pendingPub = nil
	return pub, true
}

// HandleAck 處理遠端回覆之 clip_ack，嚴格比對 changeID 忽略遲到 ACK
func (c *SyncCoordinator) HandleAck(msg ClipAck) {
	if _, ok := c.takePendingLocked(msg.Change); !ok {
		return
	}
	if !c.isHost || msg.Version > c.protocolVersion {
		c.protocolVersion = msg.Version
	}
	c.remoteConfirmedVer = msg.Version
	c.mu.Unlock()
	c.flushQueuedLocal()
}

// HandleNack 處理遠端回覆之 clip_nack：conflict 停止覆蓋並收斂；retry 則重新讀取後有限重試
func (c *SyncCoordinator) HandleNack(msg ClipNack) {
	pub, ok := c.takePendingLocked(msg.Change)
	if !ok {
		return
	}
	if msg.Version != 0 && (!c.isHost || msg.Version > c.protocolVersion) {
		c.protocolVersion = msg.Version
	}
	queued := c.hasQueuedLocal
	c.mu.Unlock()

	if msg.Reason == NackRetry && !queued && pub.retries < maxProtocolRetries && c.isAllowed() && c.manager.adapter.Sequence() == pub.localSeq {
		if snap, outcome, seq, readErr := c.readSnapshot(); readErr == nil && outcome == ReadOK && !snap.Empty() && !c.manager.IsRemoteInstalled(seq) {
			c.sendSnapshot(snap, seq, false, pub.retries+1)
			return
		}
	} else if msg.Reason != NackConflict && msg.Reason != NackRetry && msg.Message != "" {
		c.reportError(errors.New(msg.Message))
	}
	c.flushQueuedLocal()
}
