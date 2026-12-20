// Package detail carries lossless horizontal bands alongside a normal H.264
// frame. Each frame identifies all current bands so motion and packet loss
// cannot leave an old correction on top of new text.
package detail

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
	"io"
	"time"
)

const (
	rows       = 32
	magic      = "NDT1"
	header     = 12
	maxPayload = 96 << 10
)

var order = binary.BigEndian
var table = crc32.MakeTable(crc32.Castagnoli)

type band struct {
	sum            uint32
	since, retryAt time.Time
	pixels         []byte
}

type Sender struct {
	bands      []band
	next       int
	buffer     bytes.Buffer
	compressor *flate.Writer
}

func (s *Sender) Reset() { s.bands = nil; s.next = 0 }

func valid(w, h int) bool {
	return w > 0 && h > 0 && w <= 8192 && h <= 8192 && w*h <= 4096*2160
}

// Wrap retains the desktop transport's five-byte key/timestamp header.
func (s *Sender) Wrap(packet, pixels []byte, w, h, budget int, now time.Time) []byte {
	if !valid(w, h) || len(pixels) != w*h*4 || len(packet) <= 5 {
		return packet
	}
	n := (h + rows - 1) / rows
	if len(s.bands) != n {
		s.bands = make([]band, n)
		s.next = 0
	}
	stride := w * rows * 4
	meta := make([]byte, header+4*n)
	copy(meta, magic)
	order.PutUint16(meta[8:], uint16(w))
	order.PutUint16(meta[10:], uint16(h))
	for i := range s.bands {
		b := &s.bands[i]
		sum := crc32.Checksum(pixels[i*stride:min(len(pixels), (i+1)*stride)], table)
		if b.since.IsZero() || b.sum != sum {
			*b = band{sum: sum, since: now}
		}
		order.PutUint32(meta[header+4*i:], sum)
	}
	// Limit compression work and bandwidth even for photographic content.
	limit := min(maxPayload, budget)
	attempts := 0
	for scanned := 0; scanned < n && attempts < 4 && limit >= 2048; scanned++ {
		i := s.next
		s.next = (i + 1) % n
		b := &s.bands[i]
		if now.Sub(b.since) < 200*time.Millisecond || now.Before(b.retryAt) {
			continue
		}
		attempts++
		s.buffer.Reset()
		if s.compressor == nil {
			s.compressor, _ = flate.NewWriter(&s.buffer, flate.BestSpeed)
		} else {
			s.compressor.Reset(&s.buffer)
		}
		s.compressor.Write(pixels[i*stride : min(len(pixels), (i+1)*stride)])
		s.compressor.Close()
		size := s.buffer.Len()
		if size+6+header+4*n > limit {
			// Retry soon when the video temporarily took the budget.
			b.retryAt = now.Add(250 * time.Millisecond)
			if size > maxPayload {
				b.retryAt = now.Add(8 * time.Second)
			}
			continue
		}
		if len(meta)+6+size > limit {
			s.next = i
			break
		}
		meta = order.AppendUint16(meta, uint16(i))
		meta = order.AppendUint32(meta, uint32(size))
		meta = append(meta, s.buffer.Bytes()...)
		b.retryAt = now.Add(8 * time.Second)
	}
	order.PutUint32(meta[4:], uint32(len(meta)))
	out := make([]byte, 0, len(packet)+len(meta))
	out = append(out, packet[:5]...)
	out = append(out, meta...)
	return append(out, packet[5:]...)
}

func Split(data []byte) (video, meta []byte) {
	if len(data) < header || string(data[:4]) != magic {
		return data, nil
	}
	size := int(order.Uint32(data[4:]))
	if size < header || size > maxPayload || size >= len(data) {
		return nil, nil
	}
	return data[size:], data[:size]
}

type Receiver struct {
	bands         []band
	width, height int
}

// Apply writes only to the display copy, never the codec's reference pictures.
func (r *Receiver) Apply(meta, dst []byte, width, height int) int {
	if len(meta) < header {
		*r = Receiver{}
		return 0
	}
	w, h := int(order.Uint16(meta[8:])), int(order.Uint16(meta[10:]))
	n := (h + rows - 1) / rows
	if !valid(w, h) || width < w || height < h || width-w >= 16 || height-h >= 16 || width*height*4 > len(dst) || len(meta) < header+4*n {
		return 0
	}
	if w != r.width || h != r.height {
		*r = Receiver{width: w, height: h, bands: make([]band, n)}
	}
	for i := range r.bands {
		sum := order.Uint32(meta[header+4*i:])
		if r.bands[i].sum != sum {
			r.bands[i] = band{sum: sum}
		}
	}
	data := meta[header+4*n:]
	for k := 0; k < 4 && len(data) >= 6; k++ {
		i, size := int(order.Uint16(data)), int(order.Uint32(data[2:]))
		data = data[6:]
		if i >= n || size > len(data) {
			return 0
		}
		raw := make([]byte, min(rows, h-i*rows)*w*4)
		reader := flate.NewReader(bytes.NewReader(data[:size]))
		_, err := io.ReadFull(reader, raw)
		reader.Close()
		if err == nil && crc32.Checksum(raw, table) == r.bands[i].sum {
			r.bands[i].pixels = raw
		}
		data = data[size:]
	}
	covered := 0
	for i, b := range r.bands {
		for off := 0; off < len(b.pixels); off += w * 4 {
			start := (i*rows + off/(w*4)) * width * 4
			copy(dst[start:], b.pixels[off:off+w*4])
			covered++
		}
	}
	return covered
}
