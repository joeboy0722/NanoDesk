package engine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"kvm/app/ndlink"
)

func TestClipboardFilesBidirectional(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	e := &Engine{ctx: ctx, peers: make(map[string]*Peer)}
	pubL, privL, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubR, privR, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	makePeer := func(id string, caller bool) *Peer {
		local, remote := privR, pubL
		if caller {
			local, remote = privL, pubR
		}
		link, err := ndlink.NewSession(ndlink.SessionConfig{
			SessionID:      "clip-test",
			LocalIdentity:  local,
			RemoteIdentity: remote,
			Caller:         caller,
			AllowDirect:    true,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = link.Close() })
		p := &Peer{sid: id, engine: e, link: link, caller: caller}
		e.peers[id] = p
		return p
	}
	left, right := makePeer("left", true), makePeer("right", false)
	opened := make(chan struct{}, 4)
	attach := func(p *Peer, channel *ndlink.DataChannel) {
		p.mu.Lock()
		p.file = channel
		p.mu.Unlock()
		p.setupFileChannel(channel)
		channel.OnMessage(func(m ndlink.DataMessage) { p.handleClipboardFile(m.Data) })
		channel.OnOpen(func() { opened <- struct{}{} })
	}
	for _, p := range []*Peer{left, right} {
		attach(p, p.link.Channel("files"))
		meta := p.link.Channel("filemeta")
		p.setFileMeta(meta)
		meta.OnOpen(func() { opened <- struct{}{} })
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	offer, err := left.link.CreateOffer()
	check(err)
	answer, err := right.link.AcceptOffer(offer)
	check(err)
	check(left.link.AcceptAnswer(answer))
	for range 4 {
		select {
		case <-opened:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	payload := bytes.Repeat([]byte("clipboard"), 2500)
	for _, direction := range [][2]*Peer{{left, right}, {right, left}} {
		source, destination := direction[0], direction[1]
		path := filepath.Join(t.TempDir(), "資料.txt")
		check(os.WriteFile(path, payload, 0600))
		var allowed atomic.Bool
		allowed.Store(true)
		manifest, err := e.OfferClipboardFiles(source.sid, []string{path}, int64(len(payload)), allowed.Load)
		check(err)
		for repeat := 0; repeat < 2; repeat++ {
			got := make([]byte, len(payload))
			for offset := 0; offset < len(got); {
				n, err := e.ReadClipboardFile(destination.sid, manifest.ID, 0, int64(offset), got[offset:], func() bool { return true })
				check(err)
				offset += n
			}
			if !bytes.Equal(got, payload) {
				t.Fatal("clipboard transfer changed file contents")
			}
		}
		allowed.Store(false)
		if _, err := e.ReadClipboardFile(destination.sid, manifest.ID, 0, 0, make([]byte, 1), func() bool { return true }); err == nil {
			t.Fatal("revoked clipboard file read succeeded")
		}
		allowed.Store(true)
		folder := filepath.Join(t.TempDir(), "資料夾")
		check(os.MkdirAll(filepath.Join(folder, "空資料夾"), 0700))
		check(os.MkdirAll(filepath.Join(folder, "子資料夾"), 0700))
		check(os.WriteFile(filepath.Join(folder, "子資料夾", "內容.txt"), payload, 0600))
		manifest, err = e.OfferClipboardFiles(source.sid, []string{folder}, int64(len(payload)), allowed.Load)
		check(err)
		if len(manifest.Items) != 4 {
			t.Fatalf("folder manifest missing entries: %+v", manifest.Items)
		}
		for index, item := range manifest.Items {
			if item.Directory {
				continue
			}
			got := make([]byte, len(payload))
			offset := 0
			for offset < len(got) {
				n, err := e.ReadClipboardFile(destination.sid, manifest.ID, index, int64(offset), got[offset:], func() bool { return true })
				check(err)
				if n == 0 {
					t.Fatal("folder transfer stopped early")
				}
				offset += n
			}
			if !bytes.Equal(got, payload) {
				t.Fatal("nested clipboard file changed during transport")
			}
		}
	}
}
