package clipboard

import (
	"bytes"
	"testing"
)

func TestPortableClipboardStringsIgnoreAllocationPadding(t *testing.T) {
	for _, sample := range []struct {
		name       string
		data, want []byte
	}{
		{"UnicodeText", []byte{'x', 0, 0, 0, 0xaa, 0xbb}, []byte{'x', 0, 0, 0}},
		{"UnicodeText", []byte{0, 1, 0, 0, 0xee}, []byte{0, 1, 0, 0}},
		{"Rich Text Format", []byte{'{', '}', 0, 0xff}, []byte{'{', '}', 0}},
		{"HTML Format", []byte{'<', '>', 0, 0xff}, []byte{'<', '>', 0}},
	} {
		if got := portableFormat(sample.name, sample.data); !bytes.Equal(got, sample.want) {
			t.Fatalf("%s padding retained: %v", sample.name, got)
		}
	}
	if portableFormat("DIB", []byte{1, 2, 3}) != nil || portableFormat("UnicodeText", []byte{'x', 0}) != nil {
		t.Fatal("invalid preview/text retained")
	}
}

func TestSyncSenderAcknowledgesOnlyNewestLocalCopy(t *testing.T) {
	var sender SyncSender
	version := uint32(100)
	sender.Configure(SyncMetadata{Protocol: 2, Version: &version})
	a := sender.Stamp(10)
	b := sender.Stamp(11)
	if a.Base == nil || *a.Base != 100 || b.Change <= a.Change {
		t.Fatal("missing causal metadata")
	}
	version = 101
	if _, ok := sender.Observe(SyncMetadata{Version: &version, Change: a.Change}, true); ok {
		t.Fatal("old ack released a newer local copy")
	}
	version = 102
	if seq, ok := sender.Observe(SyncMetadata{Version: &version, Change: b.Change}, true); !ok || seq != 11 {
		t.Fatal("latest ack lost local sequence")
	}
	if seq := sender.Stamp(12); seq.Base == nil || *seq.Base != 102 {
		t.Fatal("next upload used stale host version")
	}
}

func TestSyncBaseRejectsCrossingLocalAndOtherCopies(t *testing.T) {
	for _, test := range []struct {
		base, current, origin uint32
		same, allow           bool
	}{
		{100, 100, 100, false, true}, {100, 101, 101, false, false},
		{100, 103, 100, true, true}, {102, 103, 100, true, true},
		{99, 103, 100, true, false}, {104, 103, 100, true, false},
		{0xfffffffe, 1, 0xfffffffd, true, true}, {0xfffffffc, 1, 0xfffffffd, true, false},
	} {
		if got := AcceptSyncBase(test.base, test.current, test.origin, test.same); got != test.allow {
			t.Fatalf("base=%d current=%d own chain=%v accepted=%v", test.base, test.current, test.same, got)
		}
	}
	var sender SyncSender
	zero := uint32(0)
	sender.Configure(SyncMetadata{Protocol: 2, Version: &zero})
	if stamp := sender.Stamp(1); stamp.Base == nil || *stamp.Base != 0 {
		t.Fatal("zero clipboard version mistaken for missing version")
	}
}
