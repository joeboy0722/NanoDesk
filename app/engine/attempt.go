package engine

import "kvm/core/protocol"

// The server replies to connect requests in WebSocket order, before relay
// negotiation. Keep cancelled slots until their session or error arrives.
const cancelledAttempt = "<cancelled>"

func (e *Engine) nextRequestLocked() string {
	if len(e.requests) == 0 {
		return cancelledAttempt
	}
	id := e.requests[0]
	e.requests = e.requests[1:]
	return id
}

func (e *Engine) takeRequest() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.nextRequestLocked()
}

func (e *Engine) startSession(m *protocol.Signal) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if m.Caller {
		m.Attempt = e.nextRequestLocked()
		if m.Attempt == cancelledAttempt {
			return false
		}
	}
	if m.RelayEnabled {
		e.pendingRelay[m.Session] = *m
	}
	return true
}

func (e *Engine) awaitingRelay(sid string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.pendingRelay[sid]
	return ok
}

func (e *Engine) takeRelay(sid string) (protocol.Signal, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, ok := e.pendingRelay[sid]
	delete(e.pendingRelay, sid)
	return m, ok
}

func (e *Engine) relayClosed(sid string) {
	if m, ok := e.takeRelay(sid); ok && m.Caller {
		e.emit(Event{Kind: "connect_error", Attempt: m.Attempt, Session: m.Target, Text: "對方已中斷連線，請重新連線"})
	}
}

func (e *Engine) CancelAttempt(id string) {
	if id == "" {
		return
	}
	e.mu.Lock()
	for i, request := range e.requests {
		if request == id {
			e.requests[i] = cancelledAttempt
		}
	}
	var session string
	for sid, m := range e.pendingRelay {
		if m.Attempt == id {
			session = sid
			delete(e.pendingRelay, sid)
			break
		}
	}
	e.mu.Unlock()
	if session != "" {
		e.signal(protocol.Signal{Type: "close", Session: session})
	}
}
