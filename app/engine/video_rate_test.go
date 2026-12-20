package engine

import (
	"testing"
	"time"
)

func TestVideoBudgetTracksSelectedPath(t *testing.T) {
	p := &Peer{}
	p.relayBudgetMbps.Store(5)
	p.directVideoPath.Store(true)
	if got := p.VideoBitrateKbps(); got != 12000 {
		t.Fatalf("reserved fallback capped direct path: %d", got)
	}
	p.directVideoPath.Store(false)
	if got := p.VideoBitrateKbps(); got != 3500 {
		t.Fatalf("relay transition exceeded budget: %d", got)
	}
	p.directVideoPath.Store(true)
	p.videoRate.observe(time.Now(), p.configuredVideoBitrateKbps(), 64)
	if got := p.VideoBitrateKbps(); got != 6000 {
		t.Fatalf("direct path ignored loss feedback: %d", got)
	}
}

func TestConfiguredVideoBudgetReservesRelayHeadroom(t *testing.T) {
	for _, tt := range []struct {
		mbps int64
		want int
	}{
		{0, 12000}, {1, 700}, {4, 2800}, {5, 3500},
		{10, 7000}, {20, 12000}, {1000, 12000},
	} {
		p := &Peer{}
		p.relayBudgetMbps.Store(tt.mbps)
		if got := p.VideoBitrateKbps(); got != tt.want {
			t.Errorf("relay=%d: got %d, want %d", tt.mbps, got, tt.want)
		}
	}
}

func TestVideoBudgetTracksLossAndRecoversCautiously(t *testing.T) {
	var control videoRateController
	now := time.Now()
	if got := control.limit(3500); got != 3500 {
		t.Fatalf("initial rate=%d", got)
	}
	control.observe(now, 3500, 64)
	if got := control.limit(3500); got != 1750 {
		t.Fatalf("severe loss did not halve rate: %d", got)
	}
	control.observe(now.Add(500*time.Millisecond), 3500, 64)
	if got := control.limit(3500); got != 1750 {
		t.Fatalf("duplicate report cut twice: %d", got)
	}
	control.observe(now.Add(time.Second), 3500, 64)
	control.observe(now.Add(2*time.Second), 3500, 64)
	if got := control.limit(3500); got != 500 {
		t.Fatalf("low-bandwidth floor=%d", got)
	}
	control.observe(now.Add(3*time.Second), 3500, 0)
	control.observe(now.Add(12*time.Second), 3500, 0)
	if got := control.limit(3500); got != 500 {
		t.Fatalf("rate rose before sustained recovery: %d", got)
	}
	control.observe(now.Add(13*time.Second), 3500, 0)
	if got := control.limit(3500); got != 600 {
		t.Fatalf("recovery rate=%d", got)
	}
	if got := control.limit(400); got != 400 {
		t.Fatalf("exceeded new route ceiling: %d", got)
	}
}

func TestVideoBudgetModerateLossReducesRateWithoutOscillation(t *testing.T) {
	var control videoRateController
	now := time.Now()
	control.observe(now, 3500, 20)
	if got := control.limit(3500); got != 2450 {
		t.Fatalf("moderate loss rate=%d", got)
	}
	control.observe(now.Add(time.Second), 3500, 0)
	control.observe(now.Add(9*time.Second), 3500, 5)
	control.observe(now.Add(12*time.Second), 3500, 0)
	if got := control.limit(3500); got != 2450 {
		t.Fatalf("unstable path recovered too early: %d", got)
	}
}

func TestNegotiatedQualityAndRecovery(t *testing.T) {
	p := &Peer{}
	p.directVideoPath.Store(true)
	if p.VideoTarget(1920, 1080) != 0 {
		t.Fatal("legacy path changed")
	}
	for i, want := range []int{20000, 5500, 10000, 24000, 32000} {
		p.quality.Store(int32(i + 1))
		if got := p.VideoTarget(1920, 1080); got != want || p.VideoBitrateKbps() != want {
			t.Fatalf("mode %d: %d", i+1, got)
		}
	}
	p.quality.Store(1)
	if p.VideoTarget(3840, 2160) != 80000 {
		t.Fatal("4K budget")
	}
	ceiling := p.VideoTarget(1920, 1080)
	now := time.Now()
	p.videoRate.observe(now, ceiling, 64)
	p.videoRate.observe(now.Add(time.Second), ceiling, 0)
	p.videoRate.observe(now.Add(3*time.Second), ceiling, 0)
	if got := p.VideoBitrateKbps(); got != 13333 {
		t.Fatalf("direct recovery=%d", got)
	}
	p.directVideoPath.Store(false)
	p.relayBudgetMbps.Store(5)
	if p.VideoTarget(1920, 1080) != 0 || p.VideoBitrateKbps() != 3500 {
		t.Fatal("quality exceeded relay budget")
	}
}
