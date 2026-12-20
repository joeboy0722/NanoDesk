package main

import (
	"testing"
	"time"
)

func TestPendingTimeoutAndRetry(t *testing.T) {
	var p pendingConnection
	now := time.Now()
	p.begin("old", "1234567890", "server", now)
	p.password = "old password"
	if p.expired(now.Add(14*time.Second)) || !p.expired(now.Add(15*time.Second)) {
		t.Fatal("incorrect deadline")
	}
	p.clear()
	if p != (pendingConnection{}) || p.expired(now.Add(time.Minute)) {
		t.Fatal("stale pending state")
	}
	p.begin("retry", "1234567890", "server", now.Add(16*time.Second))
	if p.matches("old") || !p.matches("retry") || p.expired(now.Add(17*time.Second)) {
		t.Fatal("retry not isolated")
	}
}
