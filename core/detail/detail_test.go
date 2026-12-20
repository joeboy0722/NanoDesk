package detail

import (
	"bytes"
	"testing"
	"time"
)

func TestMotionInvalidatesOnlyChangedRows(t *testing.T) {
	const w, h = 73, 65
	src := bytes.Repeat([]byte{11, 24, 37, 255}, w*h)
	packet := []byte{1, 0, 0, 0, 5, 0, 0, 1, 5}
	now := time.Now()
	var s Sender
	var r Receiver
	round := func(delay time.Duration, budget int, want int) {
		t.Helper()
		wire := s.Wrap(packet, src, w, h, budget, now.Add(delay))
		video, meta := Split(wire[5:])
		if !bytes.Equal(video, packet[5:]) || !bytes.Equal(wire[:5], packet[:5]) {
			t.Fatal("video changed")
		}
		dst := make([]byte, 80*80*4)
		if got := r.Apply(meta, dst, 80, 80); got != want {
			t.Fatalf("covered=%d want=%d", got, want)
		}
		for y := 0; y < h; y++ {
			row := dst[y*80*4 : y*80*4+w*4]
			if want == 0 || (want < h && y < rows) {
				if !bytes.Equal(row, make([]byte, len(row))) {
					t.Fatal("stale row")
				}
			} else if !bytes.Equal(row, src[y*w*4:(y+1)*w*4]) {
				t.Fatal("inexact row")
			}
		}
	}
	round(0, 8000, 0)
	round(time.Second, 8000, h)
	round(2*time.Second, 0, h)
	src[0]++
	round(3*time.Second, 0, h-rows)
	round(4*time.Second, 8000, h)
	if r.Apply(nil, make([]byte, 80*80*4), 80, 80) != 0 || len(r.bands) != 0 {
		t.Fatal("legacy reset")
	}
}

func TestBadMetadata(t *testing.T) {
	var r Receiver
	for i := 0; i < 64; i++ {
		raw := make([]byte, i)
		copy(raw, magic)
		_, meta := Split(raw)
		if r.Apply(meta, nil, 0, 0) != 0 {
			t.Fatal("invalid correction")
		}
	}
}
