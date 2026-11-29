package clipboard

// SyncMetadata carries causal versions, not wall-clock timestamps. A host's
// Windows clipboard sequence is meaningful only within that host/session.
type SyncMetadata struct {
	Protocol int     `json:"clipboardProtocol,omitempty"`
	Version  *uint32 `json:"clipboardVersion,omitempty"`
	Base     *uint32 `json:"clipboardBase,omitempty"`
	Change   uint64  `json:"clipboardChange,omitempty"`
}

type SyncSender struct {
	Versioned     bool
	version       uint32
	next, pending uint64
	sequence      uint32
}

func (s *SyncSender) Configure(m SyncMetadata) {
	s.Versioned = m.Protocol >= 2 && m.Version != nil
	if s.Versioned {
		s.version = *m.Version
	}
}
func (s *SyncSender) Stamp(sequence uint32) SyncMetadata {
	if !s.Versioned {
		return SyncMetadata{}
	}
	s.next++
	s.pending = s.next
	s.sequence = sequence
	base := s.version
	return SyncMetadata{Base: &base, Change: s.pending}
}

// Observe only after installing a remote snapshot, or when processing an ack.
// Merely seeing a queued snapshot must not authorize overwriting that version.
func (s *SyncSender) Observe(m SyncMetadata, acknowledgement bool) (uint32, bool) {
	if !s.Versioned || m.Version == nil {
		return 0, false
	}
	s.version = *m.Version
	if acknowledgement && m.Change != 0 && m.Change == s.pending {
		s.pending = 0
		return s.sequence, true
	}
	return 0, false
}

// Consecutive uploads from one writer may have been queued before its earlier
// acknowledgement arrived. They can advance their own chain, but never cross
// a local copy or a different writer's replacement.
func AcceptSyncBase(base, current, origin uint32, sameWriter bool) bool {
	return base == current || sameWriter && base-origin <= current-origin
}
