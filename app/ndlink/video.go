package ndlink

import (
	"encoding/binary"
	"sync"
	"time"
)

const (
	videoHeaderSize   = 17 // 4B frameID + 4B ts + 2B fragIdx + 2B fragTotal + 4B seq + 1B flags
	videoMaxFrag      = 1080
	videoCacheSize    = 2048
	videoFlagKeyframe = 1 << 0
	videoMaxNackRetry = 3
)

type VideoFrame struct {
	Data      []byte
	Timestamp uint32
	Keyframe  bool
}

type cachedVideoPacket struct {
	seq     uint32
	frameID uint32
	fragIdx uint16
	raw     []byte
	retries int
}

type videoSender struct {
	mu          sync.Mutex
	nextFrameID uint32
	nextSeq     uint32
	cache       [videoCacheSize]cachedVideoPacket
	byKey       map[uint64]int
}

func fragKey(frameID uint32, fragIdx uint16) uint64 {
	return (uint64(frameID) << 16) | uint64(fragIdx)
}

func (s *videoSender) packetize(annexB []byte, ts uint32, keyframe bool) [][]byte {
	if len(annexB) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey == nil {
		s.byKey = make(map[uint64]int, videoCacheSize)
	}

	s.nextFrameID++
	frameID := s.nextFrameID
	total := (len(annexB) + videoMaxFrag - 1) / videoMaxFrag
	if total > 65535 {
		return nil
	}
	var flags byte
	if keyframe {
		flags |= videoFlagKeyframe
	}
	out := make([][]byte, 0, total)
	for idx := 0; idx < total; idx++ {
		start := idx * videoMaxFrag
		end := min(start+videoMaxFrag, len(annexB))
		s.nextSeq++
		seq := s.nextSeq

		pkt := make([]byte, videoHeaderSize+(end-start))
		binary.BigEndian.PutUint32(pkt[0:4], frameID)
		binary.BigEndian.PutUint32(pkt[4:8], ts)
		binary.BigEndian.PutUint16(pkt[8:10], uint16(idx))
		binary.BigEndian.PutUint16(pkt[10:12], uint16(total))
		binary.BigEndian.PutUint32(pkt[12:16], seq)
		pkt[16] = flags
		copy(pkt[videoHeaderSize:], annexB[start:end])

		slotIdx := int(seq % videoCacheSize)
		if old := &s.cache[slotIdx]; old.raw != nil {
			delete(s.byKey, fragKey(old.frameID, old.fragIdx))
		}
		s.cache[slotIdx] = cachedVideoPacket{seq: seq, frameID: frameID, fragIdx: uint16(idx), raw: pkt, retries: 0}
		s.byKey[fragKey(frameID, uint16(idx))] = slotIdx
		out = append(out, pkt)
	}
	return out
}

type fragNack struct {
	frameID uint32
	fragIdx uint16
}

func (s *videoSender) lookupFragNack(reqs []fragNack) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey == nil {
		return nil
	}
	var out [][]byte
	for _, req := range reqs {
		slotIdx, ok := s.byKey[fragKey(req.frameID, req.fragIdx)]
		if !ok {
			continue
		}
		slot := &s.cache[slotIdx]
		if slot.raw != nil && slot.frameID == req.frameID && slot.fragIdx == req.fragIdx && slot.retries < videoMaxNackRetry {
			slot.retries++
			out = append(out, slot.raw)
		}
	}
	return out
}

type rxVideoFrame struct {
	frameID   uint32
	ts        uint32
	keyframe  bool
	complete  bool
	fragTotal uint16
	maxFrag   uint16
	received  int
	totalLen  int
	frags     [][]byte
	nackAt    []time.Time
	nackCount []int
	firstAt   time.Time
	lastAt    time.Time
}

type videoReceiver struct {
	mu               sync.Mutex
	lastDeliveredID  uint32
	frames           map[uint32]*rxVideoFrame
	seenSeq          bool
	highestSeq       uint32
	baseSeq          uint32
	receivedInPeriod uint32
	totalLost        uint32
	lastFeedbackAt   time.Time
}

func newVideoReceiver() *videoReceiver {
	return &videoReceiver{
		frames:         make(map[uint32]*rxVideoFrame),
		lastFeedbackAt: time.Now(),
	}
}

// push 接收一個影像分片；唯有集齊該幀所有分片才會依序回傳完整無損的 VideoFrame。
func (r *videoReceiver) push(pkt []byte, now time.Time) (frames []VideoFrame, nacks []fragNack, needKeyframe bool) {
	if len(pkt) < videoHeaderSize {
		return nil, nil, false
	}
	frameID := binary.BigEndian.Uint32(pkt[0:4])
	ts := binary.BigEndian.Uint32(pkt[4:8])
	fragIdx := binary.BigEndian.Uint16(pkt[8:10])
	fragTotal := binary.BigEndian.Uint16(pkt[10:12])
	seq := binary.BigEndian.Uint32(pkt[12:16])
	flags := pkt[16]
	payload := pkt[videoHeaderSize:]

	if fragTotal == 0 || fragIdx >= fragTotal {
		return nil, nil, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.seenSeq {
		r.seenSeq = true
		r.highestSeq = seq
		r.baseSeq = seq - 1
	} else if seq > r.highestSeq {
		r.highestSeq = seq
	}
	r.receivedInPeriod++

	if frameID <= r.lastDeliveredID {
		return nil, nil, false
	}

	f, ok := r.frames[frameID]
	if !ok {
		f = &rxVideoFrame{
			frameID:   frameID,
			ts:        ts,
			keyframe:  flags&videoFlagKeyframe != 0,
			fragTotal: fragTotal,
			frags:     make([][]byte, fragTotal),
			nackAt:    make([]time.Time, fragTotal),
			nackCount: make([]int, fragTotal),
			firstAt:   now,
			lastAt:    now,
		}
		r.frames[frameID] = f
	}
	if f.fragTotal != fragTotal {
		return nil, nil, false
	}
	f.lastAt = now
	if fragIdx > f.maxFrag {
		f.maxFrag = fragIdx
	}
	if f.frags[fragIdx] == nil {
		cp := make([]byte, len(payload))
		copy(cp, payload)
		f.frags[fragIdx] = cp
		f.received++
		f.totalLen += len(cp)
	}

	if f.received == int(f.fragTotal) {
		f.complete = true
		frames, dropped := r.drainReadyLocked(now)
		return frames, nil, dropped
	}

	// 收到較新分片時，對較舊未完成幀與目前幀中已出現順序缺口（i < maxFrag）的缺片請求 NACK。
	for id, old := range r.frames {
		if id < frameID && !old.complete {
			for i := uint16(0); i < old.fragTotal; i++ {
				if old.frags[i] == nil && old.nackCount[i] < videoMaxNackRetry && (old.nackAt[i].IsZero() || now.Sub(old.nackAt[i]) >= 20*time.Millisecond) {
					old.nackCount[i]++
					old.nackAt[i] = now
					nacks = append(nacks, fragNack{frameID: id, fragIdx: i})
					if len(nacks) >= 64 {
						break
					}
				}
			}
		}
		if len(nacks) >= 64 {
			break
		}
	}
	if len(nacks) < 64 {
		for i := uint16(0); i < f.maxFrag; i++ {
			if f.frags[i] == nil && f.nackCount[i] < videoMaxNackRetry && (f.nackAt[i].IsZero() || now.Sub(f.nackAt[i]) >= 20*time.Millisecond) {
				f.nackCount[i]++
				f.nackAt[i] = now
				nacks = append(nacks, fragNack{frameID: frameID, fragIdx: i})
				if len(nacks) >= 64 {
					break
				}
			}
		}
	}

	// 若未齊的幀積壓過多，丟棄過舊幀並請求關鍵幀。
	if len(r.frames) > 8 {
		var oldest uint32
		for id := range r.frames {
			if oldest == 0 || id < oldest {
				oldest = id
			}
		}
		if oldest > 0 && oldest < frameID {
			delete(r.frames, oldest)
			r.lastDeliveredID = oldest
			needKeyframe = true
		}
	}
	frames, dropped := r.drainReadyLocked(now)
	return frames, nacks, needKeyframe || dropped
}

func (r *videoReceiver) drainReadyLocked(now time.Time) ([]VideoFrame, bool) {
	// 找出最小（最舊）且仍在進展保護期內的未完成幀 ID；關鍵幀給予較長保護以免被 P-frame 超車。
	var minIncomplete uint32
	for id, f := range r.frames {
		if !f.complete {
			var inGrace bool
			if f.keyframe {
				inGrace = now.Sub(f.lastAt) < 150*time.Millisecond && now.Sub(f.firstAt) < 1200*time.Millisecond
			} else {
				inGrace = now.Sub(f.lastAt) < 40*time.Millisecond && now.Sub(f.firstAt) < 250*time.Millisecond
			}
			if inGrace {
				if minIncomplete == 0 || id < minIncomplete {
					minIncomplete = id
				}
			}
		}
	}
	// 收集所有可交付的完整幀 ID（< minIncomplete，或沒有受保護的未完成幀時全部完整幀）。
	var readyIDs []uint32
	for id, f := range r.frames {
		if f.complete && (minIncomplete == 0 || id < minIncomplete) {
			readyIDs = append(readyIDs, id)
		}
	}
	if len(readyIDs) == 0 {
		return nil, false
	}
	// 簡單插入排序按 frameID 升序排列。
	for i := 1; i < len(readyIDs); i++ {
		for j := i; j > 0 && readyIDs[j-1] > readyIDs[j]; j-- {
			readyIDs[j-1], readyIDs[j] = readyIDs[j], readyIDs[j-1]
		}
	}
	dropped := false
	out := make([]VideoFrame, 0, len(readyIDs))
	for _, id := range readyIDs {
		f := r.frames[id]
		if r.lastDeliveredID > 0 && id > r.lastDeliveredID+1 && !f.keyframe {
			dropped = true
		}
		full := make([]byte, 0, f.totalLen)
		for _, part := range f.frags {
			full = append(full, part...)
		}
		out = append(out, VideoFrame{
			Data:      full,
			Timestamp: f.ts,
			Keyframe:  f.keyframe,
		})
		r.lastDeliveredID = id
		delete(r.frames, id)
	}
	// 清除比已交付最新幀還舊的過期不完整幀。
	for id := range r.frames {
		if id <= r.lastDeliveredID {
			delete(r.frames, id)
			dropped = true
		}
	}
	return out, dropped
}

func (r *videoReceiver) tick(now time.Time) (frames []VideoFrame, nacks []fragNack, needKeyframe bool, emitFeedback bool, fractionLost uint8, totalLost uint32) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, f := range r.frames {
		if f.complete {
			continue
		}
		maxAge := 600 * time.Millisecond
		if f.keyframe {
			maxAge = 1200 * time.Millisecond
		}
		// 只有真正停滯超過 250ms 或總耗時超過上限才放棄該幀，避免腰斬正在中繼 pacer 傳輸中的大關鍵幀。
		if now.Sub(f.lastAt) > 250*time.Millisecond || now.Sub(f.firstAt) > maxAge {
			delete(r.frames, id)
			if id > r.lastDeliveredID {
				r.lastDeliveredID = id
			}
			needKeyframe = true
			continue
		}
		// 僅在該幀停滯 >= 25ms 沒有新分片到達時才補發缺片 NACK，杜絕 pacer 正常傳輸期間的假 NACK 風暴。
		if now.Sub(f.lastAt) >= 25*time.Millisecond {
			for i := uint16(0); i < f.fragTotal; i++ {
				if f.frags[i] == nil && f.nackCount[i] < videoMaxNackRetry && (f.nackAt[i].IsZero() || now.Sub(f.nackAt[i]) >= 25*time.Millisecond) {
					f.nackCount[i]++
					f.nackAt[i] = now
					nacks = append(nacks, fragNack{frameID: id, fragIdx: i})
					if len(nacks) >= 64 {
						break
					}
				}
			}
		}
	}
	var dropped bool
	frames, dropped = r.drainReadyLocked(now)
	needKeyframe = needKeyframe || dropped

	if now.Sub(r.lastFeedbackAt) >= 500*time.Millisecond {
		r.lastFeedbackAt = now
		if r.seenSeq {
			expected := r.highestSeq - r.baseSeq
			if expected > 0 {
				var lost uint32
				if expected > r.receivedInPeriod {
					lost = expected - r.receivedInPeriod
				}
				r.totalLost += lost
				fractionLost = uint8((uint64(lost) * 255) / uint64(expected))
			}
			r.baseSeq = r.highestSeq
			r.receivedInPeriod = 0
		}
		emitFeedback = true
		totalLost = r.totalLost
	}
	return
}
