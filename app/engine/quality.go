package engine

import "time"

// Only negotiated direct peers opt in. Legacy viewers still receive Annex B.
func (p *Peer) VideoTarget(width, height int) int {
	mode := p.quality.Load()
	if mode == 0 || !p.directVideoPath.Load() {
		p.resolutionRate.Store(0)
		return 0
	}
	base := [...]int64{0, 20000, 5500, 10000, 24000, 32000}[mode]
	rate := max(int64(3500), min(int64(80000), int64(width)*int64(height)*base/(1920*1080)))
	// Keep rate changes in 500 kbps steps.
	rate = rate / 500 * 500
	p.resolutionRate.Store(rate)
	return int(rate)
}

func (p *Peer) EnhanceVideo(packet, pixels []byte, w, h, rate int) []byte {
	mode := p.quality.Load()
	if !p.directVideoPath.Load() || mode == 0 || mode == 2 || rate < 3500 {
		p.detailSender.Reset()
		return packet
	}
	// Spend only the spare portion of this frame's 30 Hz budget.
	budget := rate*1000/8/30 - len(packet)
	return p.detailSender.Wrap(packet, pixels, w, h, budget, time.Now())
}

func (e *Engine) VideoCounters(sid string) (uint64, uint64) {
	if p := e.get(sid); p != nil {
		return p.diagnosticSamples.Load(), p.diagnosticBytes.Load()
	}
	return 0, 0
}
