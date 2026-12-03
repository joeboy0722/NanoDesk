package audio

import "encoding/binary"

const (
	SampleRate    = 24000
	Channels      = 2
	FrameSamples  = 480 // 每包 20ms（480 個立體聲取樣 = 960 個 int16）
	adpcmHdrBytes = 8   // [2B L_pred][1B L_idx][2B R_pred][1B R_idx][2B frameCount]
)

var imaIndexTable = [16]int{
	-1, -1, -1, -1, 2, 4, 6, 8,
	-1, -1, -1, -1, 2, 4, 6, 8,
}

var imaStepTable = [89]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17,
	19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
	50, 55, 60, 66, 73, 80, 88, 97, 107, 118,
	130, 143, 157, 173, 190, 209, 230, 253, 279, 307,
	337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066,
	2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358,
	5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899,
	15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767,
}

// IsSilent 判斷整段立體聲 PCM 是否幾乎靜音，以節省無聲時的中繼頻寬。
func IsSilent(pcm []int16) bool {
	for _, s := range pcm {
		if s > 16 || s < -16 {
			return false
		}
	}
	return true
}

type imaState struct {
	pred  int
	index int
}

func (st *imaState) encodeSample(sample int) byte {
	step := imaStepTable[st.index]
	diff := sample - st.pred
	var nibble int
	if diff < 0 {
		nibble = 8
		diff = -diff
	}
	delta := step >> 3
	if diff >= step {
		nibble |= 4
		diff -= step
		delta += step
	}
	step >>= 1
	if diff >= step {
		nibble |= 2
		diff -= step
		delta += step
	}
	step >>= 1
	if diff >= step {
		nibble |= 1
		delta += step
	}
	if nibble&8 != 0 {
		st.pred -= delta
	} else {
		st.pred += delta
	}
	if st.pred > 32767 {
		st.pred = 32767
	} else if st.pred < -32768 {
		st.pred = -32768
	}
	st.index += imaIndexTable[nibble]
	if st.index < 0 {
		st.index = 0
	} else if st.index > 88 {
		st.index = 88
	}
	return byte(nibble)
}

func (st *imaState) decodeSample(nibble byte) int16 {
	step := imaStepTable[st.index]
	delta := step >> 3
	if nibble&4 != 0 {
		delta += step
	}
	if nibble&2 != 0 {
		delta += step >> 1
	}
	if nibble&1 != 0 {
		delta += step >> 2
	}
	if nibble&8 != 0 {
		st.pred -= delta
	} else {
		st.pred += delta
	}
	if st.pred > 32767 {
		st.pred = 32767
	} else if st.pred < -32768 {
		st.pred = -32768
	}
	st.index += imaIndexTable[nibble&0x0F]
	if st.index < 0 {
		st.index = 0
	} else if st.index > 88 {
		st.index = 88
	}
	return int16(st.pred)
}

// EncodeIMA 將交錯立體聲 PCM（L, R, L, R...）壓縮為自帶狀態的 IMA-ADPCM 封包。
func EncodeIMA(pcm []int16) []byte {
	frames := len(pcm) / 2
	if frames <= 0 {
		return nil
	}
	if frames > 65535 {
		frames = 65535
	}
	out := make([]byte, adpcmHdrBytes+frames-1)
	l := imaState{pred: int(pcm[0])}
	r := imaState{pred: int(pcm[1])}
	binary.LittleEndian.PutUint16(out[0:2], uint16(int16(l.pred)))
	out[2] = byte(l.index)
	binary.LittleEndian.PutUint16(out[3:5], uint16(int16(r.pred)))
	out[5] = byte(r.index)
	binary.LittleEndian.PutUint16(out[6:8], uint16(frames))

	for i := 1; i < frames; i++ {
		ln := l.encodeSample(int(pcm[i*2]))
		rn := r.encodeSample(int(pcm[i*2+1]))
		out[adpcmHdrBytes+i-1] = (ln & 0x0F) | ((rn & 0x0F) << 4)
	}
	return out
}

// DecodeIMA 解壓縮立體聲 IMA-ADPCM 封包回傳交錯 PCM（L, R, L, R...）。
func DecodeIMA(pkt []byte) ([]int16, bool) {
	if len(pkt) < adpcmHdrBytes {
		return nil, false
	}
	lIdx := int(pkt[2])
	rIdx := int(pkt[5])
	if lIdx > 88 || rIdx > 88 {
		return nil, false
	}
	frames := int(binary.LittleEndian.Uint16(pkt[6:8]))
	if frames == 0 || adpcmHdrBytes+frames-1 > len(pkt) {
		return nil, false
	}
	l := imaState{pred: int(int16(binary.LittleEndian.Uint16(pkt[0:2]))), index: lIdx}
	r := imaState{pred: int(int16(binary.LittleEndian.Uint16(pkt[3:5]))), index: rIdx}

	pcm := make([]int16, frames*2)
	pcm[0] = int16(l.pred)
	pcm[1] = int16(r.pred)
	for i := 1; i < frames; i++ {
		b := pkt[adpcmHdrBytes+i-1]
		pcm[i*2] = l.decodeSample(b & 0x0F)
		pcm[i*2+1] = r.decodeSample((b >> 4) & 0x0F)
	}
	return pcm, true
}
