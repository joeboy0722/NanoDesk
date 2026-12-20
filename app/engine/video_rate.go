package engine

import (
	"sync"
	"sync/atomic"
	"time"
)

// Configured relay capacity is only a ceiling. Receiver loss feedback lowers
// the shared encoder budget quickly and restores it cautiously after recovery.
type videoRateController struct {
	mu                    sync.Mutex
	target                atomic.Int64
	changed, healthySince time.Time
}

func (v *videoRateController) limit(ceiling int) int {
	if target := int(v.target.Load()); target > 0 {
		return min(target, ceiling)
	}
	return ceiling
}

func (v *videoRateController) observe(now time.Time, ceiling int, fractionLost uint8) {
	v.mu.Lock()
	defer v.mu.Unlock()
	current := v.limit(ceiling)
	if fractionLost >= 13 { // RTCP uses 1/256 units: approximately 5% loss.
		v.healthySince = time.Time{}
		if !v.changed.IsZero() && now.Sub(v.changed) < time.Second {
			return
		}
		next := current * 7 / 10
		if fractionLost >= 51 {
			next = current / 2
		}
		v.target.Store(int64(max(min(500, ceiling), next)))
		v.changed = now
		return
	}
	if fractionLost > 2 {
		v.healthySince = time.Time{}
		return
	}
	if v.healthySince.IsZero() {
		v.healthySince = now
		return
	}
	interval, step := 10*time.Second, max(100, current/10)
	if ceiling > 12000 {
		interval, step = 2*time.Second, max(1000, current/3)
	}
	if current < ceiling && now.Sub(v.healthySince) >= interval && now.Sub(v.changed) >= interval {
		v.target.Store(int64(min(ceiling, current+step)))
		v.changed = now
		v.healthySince = now
	}
}
