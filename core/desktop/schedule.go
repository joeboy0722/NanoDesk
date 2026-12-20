package desktop

import "time"

// Capture and encoding consume the same cycle as its bandwidth budget.
// An overrun therefore starts immediately, without replaying expired ticks.
func productionDeadline(start time.Time, bytes, kbps int) time.Time {
	return start.Add(max(time.Second/30, videoFrameDelay(bytes, kbps)))
}

// VideoPacer spreads a single large direct-path keyframe over subsequent
// frames. Charge sustained excess immediately once the 250 ms reserve fills.
type VideoPacer struct {
	debt time.Duration
	rate int
}

func (p *VideoPacer) Interval(size, kbps int) time.Duration {
	const frame = time.Second / 30
	if p.rate != kbps {
		p.rate = kbps
		p.debt = 0
	}
	cost := videoFrameDelay(size, kbps)
	if kbps <= 12000 {
		return max(frame, cost)
	}
	due := p.debt + cost
	excess := max(time.Duration(0), due-frame)
	p.debt = min(250*time.Millisecond, excess-excess/12)
	return max(frame, due-p.debt)
}
