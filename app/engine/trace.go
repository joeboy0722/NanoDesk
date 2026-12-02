package engine

import "kvm/core/streamtrace"

func (p *Peer) traceObject() uint64 {
	if !streamtrace.Enabled() {
		return 0
	}
	if v := p.traceID.Load(); v != 0 {
		return v
	}
	p.traceID.CompareAndSwap(0, streamtrace.ID())
	return p.traceID.Load()
}
