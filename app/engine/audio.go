package engine

import (
	"fmt"
	"kvm/core/audio"
	"time"
)

// SetAudioEnabled 由控制端呼叫，開啟或關閉指定遠端分頁的系統音訊接收與播放。
func (e *Engine) SetAudioEnabled(sid string, enabled bool) error {
	p := e.get(sid)
	if p == nil {
		return fmt.Errorf("連線已結束")
	}
	p.audioMu.Lock()
	if enabled {
		if p.audioPlayer == nil {
			pl, err := audio.NewPlayer()
			if err != nil {
				p.audioMu.Unlock()
				p.audioRecvEnabled.Store(false)
				return err
			}
			p.audioPlayer = pl
		}
		p.audioRecvEnabled.Store(true)
	} else {
		p.audioRecvEnabled.Store(false)
		if p.audioPlayer != nil {
			p.audioPlayer.Close()
			p.audioPlayer = nil
		}
	}
	p.audioMu.Unlock()

	msg := `{"type":"audio_enable","enabled":false}`
	if enabled {
		msg = `{"type":"audio_enable","enabled":true}`
	}
	return p.send([]byte(msg))
}

func (p *Peer) handleAudioPacket(pkt []byte) {
	if !p.audioRecvEnabled.Load() {
		return
	}
	pcm, ok := audio.DecodeIMA(pkt)
	if !ok {
		return
	}
	p.audioMu.Lock()
	pl := p.audioPlayer
	p.audioMu.Unlock()
	if pl != nil {
		_ = pl.Write(pcm)
	}
}

func (p *Peer) closeAudio() {
	p.audioEnabled.Store(false)
	p.audioRecvEnabled.Store(false)
	p.audioMu.Lock()
	pl := p.audioPlayer
	p.audioPlayer = nil
	p.audioMu.Unlock()
	if pl != nil {
		pl.Close()
	}
}

// syncAudioCapture 在被控端按需啟動或停止共享的 WASAPI Loopback 音訊擷取迴圈。
func (e *Engine) syncAudioCapture() {
	e.mu.Lock()
	need := false
	for _, p := range e.peers {
		p.mu.Lock()
		active := !p.caller && !p.closed && p.audioEnabled.Load()
		p.mu.Unlock()
		if active {
			need = true
			break
		}
	}
	e.mu.Unlock()

	e.audioMu.Lock()
	running := e.audioStop != nil
	if need && !running {
		stop := make(chan struct{})
		done := make(chan struct{})
		e.audioStop = stop
		e.audioDone = done
		e.audioMu.Unlock()
		go e.runAudioCapture(stop, done)
		return
	}
	if !need && running {
		stop := e.audioStop
		done := e.audioDone
		e.audioStop = nil
		e.audioDone = nil
		e.audioMu.Unlock()
		close(stop)
		<-done
		return
	}
	e.audioMu.Unlock()
}

func (e *Engine) runAudioCapture(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	var capDev *audio.Capturer
	defer func() {
		if capDev != nil {
			capDev.Close()
		}
	}()

	buf := make([]int16, audio.FrameSamples*audio.Channels)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			if capDev == nil {
				c, err := audio.NewCapturer()
				if err != nil {
					continue
				}
				capDev = c
			}
			for {
				select {
				case <-stop:
					return
				case <-e.ctx.Done():
					return
				default:
				}
				n, err := capDev.ReadFrames(buf)
				if err != nil {
					capDev.Close()
					capDev = nil
					break
				}
				if n < audio.FrameSamples {
					break
				}
				if audio.IsSilent(buf) {
					continue
				}
				pkt := audio.EncodeIMA(buf)
				if len(pkt) == 0 {
					continue
				}
				e.mu.Lock()
				var targets []*Peer
				for _, p := range e.peers {
					p.mu.Lock()
					ok := !p.caller && !p.closed && p.audioEnabled.Load() && p.link != nil
					p.mu.Unlock()
					if ok {
						targets = append(targets, p)
					}
				}
				e.mu.Unlock()
				for _, p := range targets {
					_ = p.link.WriteAudio(pkt)
				}
			}
		}
	}
}
