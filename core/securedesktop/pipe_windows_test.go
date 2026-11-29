package securedesktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"testing"
	"time"
)

func testPipe(t *testing.T) (*pipe, *pipe) {
	t.Helper()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	session, err := sessionID()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := startupSID()
	if err != nil {
		t.Fatal(err)
	}
	channel := "test-" + hex.EncodeToString(nonce[:])
	// The transport test explicitly grants this test user's SID. Production
	// endpoints use only System/Administrators, and are tested separately below.
	server, err := pipeWithSecurity(session, channel, "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;"+sid+")")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	connected := make(chan error, 1)
	go func() { connected <- server.accept(context.Background().Done()) }()
	name, _ := windows.UTF16PtrFromString(pipeName(session, channel))
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		t.Fatal(err)
	}
	client := &pipe{handle: h}
	t.Cleanup(func() { client.Close() })
	if err = <-connected; err != nil {
		t.Fatal(err)
	}
	return server, client
}
func TestOverlappedPipeTransfersBoundedFrames(t *testing.T) {
	server, client := testPipe(t)
	pixels := make([]byte, 1024*1024)
	for i := range pixels {
		pixels[i] = byte(i % 251)
	}
	done := make(chan error, 1)
	go func() {
		var r request
		if err := readJSON(server, &r); err != nil {
			done <- err
			return
		}
		if err := writeJSON(server, response{Version: 1, Width: 512, Height: 512, Bytes: len(pixels)}); err != nil {
			done <- err
			return
		}
		done <- writeAll(server, pixels)
	}()
	if err := writeJSON(client, request{Version: 1, Op: "frame"}); err != nil {
		t.Fatal(err)
	}
	var r response
	if err := readJSON(client, &r); err != nil {
		t.Fatal(err)
	}
	if err := validateFrame(r); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, r.Bytes)
	if _, err := io.ReadFull(client, got); err != nil {
		t.Fatal(err)
	}
	for i := range got {
		if got[i] != pixels[i] {
			t.Fatal("pipe frame corrupted")
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestPipeRejectsForgedServerAndOtherSessions(t *testing.T) {
	server, client := testPipe(t)
	session, err := sessionID()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := imageDigest(exe)
	if err != nil {
		t.Fatal(err)
	}
	if verifyPeer(server.handle, false, session+1, digest) == nil {
		t.Fatal("cross-session broker client accepted")
	}
	if !isSystem() && verifyPeer(client.handle, true, session, digest) == nil {
		t.Fatal("non-SYSTEM pipe server accepted")
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	elevated := token.IsElevated()
	token.Close()
	if !elevated && verifyPeer(server.handle, false, session, digest) == nil {
		t.Fatal("unelevated broker client accepted")
	}
}
func TestPipeAcceptCancellation(t *testing.T) {
	session, err := sessionID()
	if err != nil {
		t.Fatal(err)
	}
	server, err := newPipe(session, "cancel-test")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	if server.accept(ctx.Done()) == nil {
		t.Fatal("cancelled pipe accepted")
	}
	if time.Since(started) > time.Second {
		t.Fatal("pipe accept cancellation stalled")
	}
}

func TestProductionPipeDeniesUnelevatedUser(t *testing.T) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	elevated := token.IsElevated()
	token.Close()
	if elevated || isSystem() {
		t.Skip("checks the medium-integrity caller restriction")
	}
	session, err := sessionID()
	if err != nil {
		t.Fatal(err)
	}
	server, err := newPipe(session, "acl-test")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	name, _ := windows.UTF16PtrFromString(pipeName(session, "acl-test"))
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err == nil {
		windows.CloseHandle(h)
		t.Fatal("production pipe accepted an unelevated user")
	}
	if err != windows.ERROR_ACCESS_DENIED {
		t.Fatalf("expected access denied, got %v", err)
	}
}
