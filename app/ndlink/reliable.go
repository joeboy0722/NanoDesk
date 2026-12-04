package ndlink

import (
	"encoding/binary"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

type ChannelState int

const (
	ChannelStateConnecting ChannelState = iota
	ChannelStateOpen
	ChannelStateClosed
)

func (s ChannelState) String() string {
	switch s {
	case ChannelStateConnecting:
		return "connecting"
	case ChannelStateOpen:
		return "open"
	default:
		return "closed"
	}
}

type DataMessage struct {
	Data []byte
}

const (
	reliableMaxFrag         = 1040
	reliableHdrSize         = 6 // 1B channelID + 4B seq + 1B flags
	reliableWindow          = 256
	reliableFlagEnd         = 1 << 0
	reliableMinRTO          = 100 * time.Millisecond
	reliableMaxRTO          = 1200 * time.Millisecond
	reliableAckBytes        = 13              // 1B channelID + 4B cumAck + 8B sackBitmap
	reliableMaxMessageBytes = 64 * 1024       // 單一組裝訊息上限 64 KiB
	reliableMaxDeliverMsgs  = 256             // 待交付佇列筆數上限
	reliableMaxDeliverBytes = 8 * 1024 * 1024 // 待交付佇列總位元組上限 8 MiB
)

type reliableSegment struct {
	seq      uint32
	flags    byte
	payload  []byte
	sentAt   time.Time
	rto      time.Duration
	retries  int
	inFlight bool
}

// DataChannel 提供與 WebRTC DataChannel 相容的可靠有序雙向訊息通道。
type DataChannel struct {
	id       byte
	label    string
	highPrio bool
	emit        func(kind byte, payload []byte, highPrio bool) error
	wakeAck     func(id byte)
	onViolation func()

	mu            sync.Mutex
	state         ChannelState
	onOpen        func()
	onMessage     func(DataMessage)
	onLow         func()
	lowThreshold  uint64
	bufferedBytes uint64

	nextSendSeq uint32
	pending     []*reliableSegment
	unacked     map[uint32]*reliableSegment
	sendOrder   []uint32

	nextRecvSeq uint32
	recvBuf     map[uint32]*reliableSegment
	assembling  []byte
	ackDirty    bool
	lastAckAt   time.Time

	deliverMu    sync.Mutex
	deliverCond  *sync.Cond
	deliverQ     [][]byte
	deliverBytes int
	closed       atomic.Bool
	done         chan struct{}
}

func newDataChannel(id byte, label string, highPrio bool, emit func(byte, []byte, bool) error, wakeAck func(byte), onViolation func()) *DataChannel {
	d := &DataChannel{
		id:          id,
		label:       label,
		highPrio:    highPrio,
		emit:        emit,
		wakeAck:     wakeAck,
		onViolation: onViolation,
		state:       ChannelStateConnecting,
		nextSendSeq: 1,
		nextRecvSeq: 1,
		unacked:     make(map[uint32]*reliableSegment),
		recvBuf:     make(map[uint32]*reliableSegment),
		done:        make(chan struct{}),
	}
	d.deliverCond = sync.NewCond(&d.deliverMu)
	go d.deliverLoop()
	return d
}

func (d *DataChannel) Label() string { return d.label }

func (d *DataChannel) ReadyState() ChannelState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

func (d *DataChannel) BufferedAmount() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.bufferedBytes
}

func (d *DataChannel) SetBufferedAmountLowThreshold(threshold uint64) {
	d.mu.Lock()
	d.lowThreshold = threshold
	d.mu.Unlock()
}

func (d *DataChannel) OnBufferedAmountLow(fn func()) {
	d.mu.Lock()
	d.onLow = fn
	d.mu.Unlock()
}

func (d *DataChannel) OnOpen(fn func()) {
	d.mu.Lock()
	d.onOpen = fn
	open := d.state == ChannelStateOpen
	d.mu.Unlock()
	if open && fn != nil {
		go fn()
	}
}

func (d *DataChannel) OnMessage(fn func(DataMessage)) {
	d.mu.Lock()
	d.onMessage = fn
	d.mu.Unlock()
}

func (d *DataChannel) markOpen() {
	d.mu.Lock()
	if d.state != ChannelStateConnecting {
		d.mu.Unlock()
		return
	}
	d.state = ChannelStateOpen
	fn := d.onOpen
	d.mu.Unlock()
	if fn != nil {
		go fn()
	}
}

func (d *DataChannel) Close() error {
	if !d.closed.CompareAndSwap(false, true) {
		return nil
	}
	d.mu.Lock()
	d.state = ChannelStateClosed
	d.pending = nil
	d.unacked = make(map[uint32]*reliableSegment)
	d.sendOrder = nil
	d.bufferedBytes = 0
	d.mu.Unlock()

	close(d.done)
	d.deliverCond.L.Lock()
	d.deliverQ = nil
	d.deliverBytes = 0
	d.deliverCond.Broadcast()
	d.deliverCond.L.Unlock()
	return nil
}

func (d *DataChannel) Send(data []byte) error {
	d.mu.Lock()
	if d.state != ChannelStateOpen {
		d.mu.Unlock()
		return errors.New("資料通道未開啟")
	}
	var segs []*reliableSegment
	if len(data) == 0 {
		seq := d.nextSendSeq
		d.nextSendSeq++
		segs = []*reliableSegment{{seq: seq, flags: reliableFlagEnd, rto: reliableMinRTO}}
	} else {
		for off := 0; off < len(data); off += reliableMaxFrag {
			end := min(off+reliableMaxFrag, len(data))
			chunk := make([]byte, end-off)
			copy(chunk, data[off:end])
			var flags byte
			if end == len(data) {
				flags |= reliableFlagEnd
			}
			seq := d.nextSendSeq
			d.nextSendSeq++
			segs = append(segs, &reliableSegment{
				seq:     seq,
				flags:   flags,
				payload: chunk,
				rto:     reliableMinRTO,
			})
			d.bufferedBytes += uint64(len(chunk))
		}
	}
	d.pending = append(d.pending, segs...)
	toSend := d.popSendWindowLocked(time.Now())
	d.mu.Unlock()

	for _, seg := range toSend {
		d.transmitSegment(seg)
	}
	return nil
}

func (d *DataChannel) popSendWindowLocked(now time.Time) []*reliableSegment {
	var out []*reliableSegment
	for len(d.pending) > 0 && len(d.unacked) < reliableWindow {
		seg := d.pending[0]
		d.pending = d.pending[1:]
		seg.inFlight = true
		seg.sentAt = now
		d.unacked[seg.seq] = seg
		d.sendOrder = append(d.sendOrder, seg.seq)
		out = append(out, seg)
	}
	return out
}

func (d *DataChannel) transmitSegment(seg *reliableSegment) {
	pkt := make([]byte, reliableHdrSize+len(seg.payload))
	pkt[0] = d.id
	binary.BigEndian.PutUint32(pkt[1:5], seg.seq)
	pkt[5] = seg.flags
	copy(pkt[6:], seg.payload)
	_ = d.emit(kindData, pkt, d.highPrio)
}

func (d *DataChannel) handleSegment(seq uint32, flags byte, payload []byte) {
	d.mu.Lock()
	if d.state == ChannelStateClosed {
		d.mu.Unlock()
		return
	}
	if seq >= d.nextRecvSeq {
		if _, dup := d.recvBuf[seq]; !dup && seq-d.nextRecvSeq < reliableWindow*2 {
			cp := make([]byte, len(payload))
			copy(cp, payload)
			d.recvBuf[seq] = &reliableSegment{seq: seq, flags: flags, payload: cp}
		}
	}
	var readyMsgs [][]byte
	var addedBytes int
	for {
		seg, ok := d.recvBuf[d.nextRecvSeq]
		if !ok {
			break
		}
		delete(d.recvBuf, d.nextRecvSeq)
		d.nextRecvSeq++
		if len(d.assembling)+len(seg.payload) > reliableMaxMessageBytes {
			// 單一訊息超過組裝上限，立即清空緩衝並切斷連線防範 OOM
			d.assembling = nil
			d.mu.Unlock()
			_ = d.Close()
			if d.onViolation != nil {
				d.onViolation()
			}
			return
		}
		d.assembling = append(d.assembling, seg.payload...)
		if seg.flags&reliableFlagEnd != 0 {
			msg := make([]byte, len(d.assembling))
			copy(msg, d.assembling)
			d.assembling = d.assembling[:0]
			readyMsgs = append(readyMsgs, msg)
			addedBytes += len(msg)
		}
	}
	d.ackDirty = true
	d.mu.Unlock()

	if len(readyMsgs) > 0 {
		d.deliverCond.L.Lock()
		if len(d.deliverQ)+len(readyMsgs) > reliableMaxDeliverMsgs || d.deliverBytes+addedBytes > reliableMaxDeliverBytes {
			// 待交付佇列超限，切斷連線防範記憶體耗盡
			d.deliverCond.L.Unlock()
			_ = d.Close()
			if d.onViolation != nil {
				d.onViolation()
			}
			return
		}
		d.deliverQ = append(d.deliverQ, readyMsgs...)
		d.deliverBytes += addedBytes
		d.deliverCond.Signal()
		d.deliverCond.L.Unlock()
	}
	if d.wakeAck != nil {
		d.wakeAck(d.id)
	}
}

func (d *DataChannel) buildAckLocked() ([]byte, bool) {
	if !d.ackDirty {
		return nil, false
	}
	d.ackDirty = false
	d.lastAckAt = time.Now()
	cumAck := d.nextRecvSeq - 1
	var bitmap uint64
	for offset := uint32(1); offset <= 64; offset++ {
		if _, ok := d.recvBuf[d.nextRecvSeq+offset]; ok {
			bitmap |= uint64(1) << (offset - 1)
		}
	}
	pkt := make([]byte, reliableAckBytes)
	pkt[0] = d.id
	binary.BigEndian.PutUint32(pkt[1:5], cumAck)
	binary.BigEndian.PutUint64(pkt[5:13], bitmap)
	return pkt, true
}

func (d *DataChannel) handleAck(cumAck uint32, bitmap uint64) {
	now := time.Now()
	d.mu.Lock()
	if d.state == ChannelStateClosed {
		d.mu.Unlock()
		return
	}
	prevBytes := d.bufferedBytes
	var ackedBytes uint64

	// 累積確認所有 <= cumAck 的封包。
	var remainingOrder []uint32
	for _, seq := range d.sendOrder {
		seg, ok := d.unacked[seq]
		if !ok {
			continue
		}
		if seq <= cumAck {
			ackedBytes += uint64(len(seg.payload))
			delete(d.unacked, seq)
			continue
		}
		diff := seq - (cumAck + 1)
		if diff >= 1 && diff <= 64 && (bitmap&(uint64(1)<<(diff-1))) != 0 {
			ackedBytes += uint64(len(seg.payload))
			delete(d.unacked, seq)
			continue
		}
		remainingOrder = append(remainingOrder, seq)
	}
	d.sendOrder = remainingOrder

	if ackedBytes >= d.bufferedBytes {
		d.bufferedBytes = 0
	} else {
		d.bufferedBytes -= ackedBytes
	}
	notifyLow := d.onLow != nil && prevBytes > d.lowThreshold && d.bufferedBytes <= d.lowThreshold
	lowFn := d.onLow

	// 若有更高序號已 SACK 且缺口封包已過 30ms，立即重傳缺口以加速恢復。
	var fastRetx []*reliableSegment
	if bitmap != 0 {
		if seg, ok := d.unacked[cumAck+1]; ok && now.Sub(seg.sentAt) >= 30*time.Millisecond {
			seg.sentAt = now
			seg.retries++
			fastRetx = append(fastRetx, seg)
		}
	}
	toSend := d.popSendWindowLocked(now)
	d.mu.Unlock()

	for _, seg := range fastRetx {
		d.transmitSegment(seg)
	}
	for _, seg := range toSend {
		d.transmitSegment(seg)
	}
	if notifyLow && lowFn != nil {
		go lowFn()
	}
}

func (d *DataChannel) tickRetransmit(now time.Time) {
	d.mu.Lock()
	if d.state != ChannelStateOpen {
		d.mu.Unlock()
		return
	}
	var retx []*reliableSegment
	for _, seq := range d.sendOrder {
		seg, ok := d.unacked[seq]
		if !ok {
			continue
		}
		if now.Sub(seg.sentAt) >= seg.rto {
			seg.sentAt = now
			seg.retries++
			seg.rto = min(seg.rto*2, reliableMaxRTO)
			retx = append(retx, seg)
			if len(retx) >= 16 {
				break
			}
		}
	}
	ackPkt, hasAck := d.buildAckLocked()
	d.mu.Unlock()

	if hasAck {
		_ = d.emit(kindDataAck, ackPkt, true)
	}
	for _, seg := range retx {
		d.transmitSegment(seg)
	}
}

func (d *DataChannel) deliverLoop() {
	for {
		d.deliverCond.L.Lock()
		for len(d.deliverQ) == 0 && !d.closed.Load() {
			d.deliverCond.Wait()
		}
		if d.closed.Load() && len(d.deliverQ) == 0 {
			d.deliverCond.L.Unlock()
			return
		}
		msg := d.deliverQ[0]
		d.deliverQ = d.deliverQ[1:]
		d.deliverBytes -= len(msg)
		d.deliverCond.L.Unlock()

		d.mu.Lock()
		fn := d.onMessage
		d.mu.Unlock()
		if fn != nil {
			fn(DataMessage{Data: msg})
		}
	}
}
