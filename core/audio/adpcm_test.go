package audio

import (
	"math"
	"testing"
)

func TestIMAStereoRoundTripAndSilence(t *testing.T) {
	if !IsSilent(make([]int16, FrameSamples*2)) {
		t.Fatal("zero buffer should be silent")
	}

	pcm := make([]int16, FrameSamples*2)
	for i := 0; i < FrameSamples; i++ {
		pcm[i*2] = int16(12000 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
		pcm[i*2+1] = int16(12000 * math.Sin(2*math.Pi*660*float64(i)/SampleRate))
	}
	if IsSilent(pcm) {
		t.Fatal("sine wave marked silent")
	}

	pkt := EncodeIMA(pcm)
	if len(pkt) != adpcmHdrBytes+FrameSamples-1 {
		t.Fatalf("unexpected encoded size: %d", len(pkt))
	}

	decoded, ok := DecodeIMA(pkt)
	if !ok || len(decoded) != len(pcm) {
		t.Fatalf("decode failed: ok=%v len=%d", ok, len(decoded))
	}

	var sigPower, errPower float64
	for i := range pcm {
		s := float64(pcm[i])
		e := s - float64(decoded[i])
		sigPower += s * s
		errPower += e * e
	}
	snr := 10 * math.Log10(sigPower/(errPower+1e-9))
	if snr < 18 {
		t.Fatalf("unexpectedly low SNR: %.2f dB", snr)
	}

	if _, ok := DecodeIMA(nil); ok {
		t.Fatal("accepted empty packet")
	}
	if _, ok := DecodeIMA([]byte{0, 0, 99, 0, 0, 0, 1, 0, 0}); ok {
		t.Fatal("accepted out-of-range index")
	}
}
