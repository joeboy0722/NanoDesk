package engine

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"github.com/gorilla/websocket"
	"kvm/core/identity"
	"kvm/core/protocol"
	"kvm/core/relay"
	"kvm/core/streamtrace"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

func trustedTLS(s identity.Settings) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if s.EmbeddedCA != "" || (!s.ServerLocked && s.CAFile != "") {
		b := []byte(s.EmbeddedCA)
		if len(b) == 0 {
			var err error
			b, err = os.ReadFile(s.CAFile)
			if err != nil {
				return nil, err
			}
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("CA 憑證無效")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

// openRelaySocket 建立並回傳支援熱切換的加密中繼連線。
func openRelaySocket(path *protocol.RelayPath, caller bool, config identity.Settings, onFailure func()) (*relay.SwitchConn, net.Addr, error) {
	left := &net.UDPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 10001}
	right := &net.UDPAddr{IP: net.IPv4(198, 18, 0, 2), Port: 10002}
	local, remote := right, left
	if caller {
		local, remote = left, right
	}
	var conn *relay.ClientConn
	var err error
	if config.RelayTLSOnly || path.TLS {
		conn, err = dialTLSRelay(path, remote, config)
	} else {
		conn, err = relay.DialUDP("udp", path.Address, remote, path.Credentials)
	}

	if err != nil {
		return nil, nil, fmt.Errorf("中繼路徑建立失敗: %w", err)
	}
	streamtrace.Emit(streamtrace.Event{Stage: "relay.configuration", Value: path.BandwidthMbps, Result: boolInt(config.RelayTLSOnly || path.TLS)})
	conn.SetPacingMbps(path.BandwidthMbps)
	stable := relay.NewSwitchConn(conn, local, onFailure)
	return stable, remote, nil
}

func dialTLSRelay(path *protocol.RelayPath, remote net.Addr, config identity.Settings) (*relay.ClientConn, error) {
	address, err := url.Parse(config.Server)
	if err != nil {
		return nil, err
	}
	address.Scheme, address.Path, address.RawQuery = "wss", "/relay", ""
	tlsConfig, err := trustedTLS(config)
	if err != nil {
		return nil, err
	}
	headers := http.Header{}
	headers.Set("X-NanoDesk-Channel", hex.EncodeToString(path.Credentials.Channel[:]))
	headers.Set("X-NanoDesk-Key", hex.EncodeToString(path.Credentials.ReceiveKey[:]))
	dialer := websocket.Dialer{TLSClientConfig: tlsConfig, HandshakeTimeout: 5 * time.Second}
	socket, response, err := dialer.Dial(address.String(), headers)
	if err != nil {
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		return nil, err
	}
	return relay.ConnectPacket(relay.NewWebSocketPacketConn(socket), socket.RemoteAddr(), remote, path.Credentials)
}

func (e *Engine) probeRelayCandidates(sid string, candidates []relay.Candidate, generation uint64) {
	if len(candidates) > 128 {
		e.signal(protocol.Signal{Type: "close", Session: sid})
		return
	}
	var wg sync.WaitGroup
	results := make(chan string, len(candidates))
	slots := make(chan struct{}, 8)
	for _, candidate := range candidates {
		if candidate.Probe == nil {
			continue
		}
		select {
		case <-e.ctx.Done():
			return
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func(candidate relay.Candidate) {
			defer wg.Done()
			defer func() { <-slots }()
			if err := relay.ProbeUDP(candidate.Address, *candidate.Probe); err == nil {
				results <- candidate.BindAddress
			}
		}(candidate)
	}
	wg.Wait()
	close(results)
	var reachable []string
	for address := range results {
		reachable = append(reachable, address)
	}
	tls := len(reachable) == 0
	if tls {
		for _, candidate := range candidates {
			reachable = append(reachable, candidate.BindAddress)
		}
	}
	e.signal(protocol.Signal{Type: "relay_allocate", Session: sid, RelayReachable: reachable, RelayTLS: tls, RelayGeneration: generation})
}

func (e *Engine) recoverRelay(sid string) {
	p := e.get(sid)
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed || p.relayRecovering || p.relaySocket == nil {
		p.mu.Unlock()
		return
	}
	p.relayRecovering = true
	generation := p.relayGeneration
	p.mu.Unlock()
	e.emit(Event{Kind: "peer_status", Session: sid, Text: "中繼路徑恢復中"})
	e.signal(protocol.Signal{Type: "relay_recover", Session: sid, RelayGeneration: generation})
	e.armRelayRecovery(p)
}

func (e *Engine) armRelayRecovery(p *Peer) {
	p.mu.Lock()
	p.relayRecoveryTicket++
	ticket := p.relayRecoveryTicket
	p.mu.Unlock()
	time.AfterFunc(15*time.Second, func() {
		p.mu.Lock()
		expired := !p.closed && p.relayRecovering && p.relayRecoveryTicket == ticket
		p.mu.Unlock()
		if expired {
			e.emit(Event{Kind: "peer_status", Session: p.sid, Text: "中繼恢復逾時"})
			p.Close()
		}
	})
}

func (p *Peer) replaceRelay(path *protocol.RelayPath) error {
	p.mu.Lock()
	if p.closed || p.relaySocket == nil || path.Credentials.Generation <= p.relayGeneration {
		p.mu.Unlock()
		return nil
	}
	stable, caller := p.relaySocket, p.caller
	p.mu.Unlock()
	remote := &net.UDPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 10001}
	if caller {
		remote = &net.UDPAddr{IP: net.IPv4(198, 18, 0, 2), Port: 10002}
	}
	config := p.engine.Settings()
	var conn *relay.ClientConn
	var err error
	if path.TLS || config.RelayTLSOnly {
		conn, err = dialTLSRelay(path, remote, config)
	} else {
		conn, err = relay.DialUDP("udp", path.Address, remote, path.Credentials)
	}
	if err != nil {
		return err
	}
	streamtrace.Emit(streamtrace.Event{Stage: "relay.configuration", Value: path.BandwidthMbps, Result: boolInt(config.RelayTLSOnly || path.TLS)})
	conn.SetPacingMbps(path.BandwidthMbps)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || path.Credentials.Generation <= p.relayGeneration {
		conn.Close()
		return nil
	}
	if err := stable.Replace(conn); err != nil {
		return err
	}
	p.traceRelayTLS.Store(config.RelayTLSOnly || path.TLS)
	p.relayGeneration = path.Credentials.Generation
	p.relayBudgetMbps.Store(path.BandwidthMbps)
	p.relayRecovering = false
	p.relayRecoveryTicket++
	p.engine.emit(Event{Kind: "peer_status", Session: p.sid, Text: "中繼路徑已恢復"})
	return nil
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
