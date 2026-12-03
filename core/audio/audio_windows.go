package audio

/*
#cgo CXXFLAGS: -std=c++17 -Os -fno-rtti -fno-exceptions -DUNICODE -D_UNICODE
#cgo LDFLAGS: -static -static-libgcc -static-libstdc++ -lole32 -luuid
#include "audio_windows.h"
*/
import "C"

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"
)

var errAudioDevice = errors.New("找不到可用的音訊裝置或裝置已中斷")

// Capturer 透過 WASAPI Loopback 擷取系統輸出音訊（24kHz 立體聲 PCM）。
// 所有方法皆會在專屬 OS 執行緒上執行 COM 呼叫，避免多執行緒 COM apartment 衝突。
type Capturer struct {
	mu     sync.Mutex
	closed bool
	req    chan capReq
	done   chan struct{}
}

type capReq struct {
	buf []int16
	res chan int
}

func NewCapturer() (*Capturer, error) {
	c := &Capturer{
		req:  make(chan capReq),
		done: make(chan struct{}),
	}
	initRes := make(chan error, 1)
	go c.loop(initRes)
	if err := <-initRes; err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Capturer) loop(initRes chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.done)

	ctx := C.ND_AudioCapCreate()
	if ctx == nil {
		initRes <- errAudioDevice
		return
	}
	initRes <- nil
	defer func() {
		if ctx != nil {
			C.ND_AudioCapClose(ctx)
		}
	}()

	for r := range c.req {
		if ctx == nil {
			r.res <- -1
			continue
		}
		n := int(C.ND_AudioCapRead(ctx, (*C.int16_t)(unsafe.Pointer(&r.buf[0])), C.int(len(r.buf)/2)))
		if n < 0 {
			C.ND_AudioCapClose(ctx)
			ctx = C.ND_AudioCapCreate()
		}
		r.res <- n
	}
}

// ReadFrames 讀取一包 24kHz 立體聲 PCM（len(buf) 需為 frames*2）；回傳 0 表示目前尚無完整封包。
func (c *Capturer) ReadFrames(buf []int16) (int, error) {
	if len(buf) < 2 {
		return 0, nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return 0, errAudioDevice
	}
	res := make(chan int, 1)
	c.req <- capReq{buf: buf, res: res}
	c.mu.Unlock()

	n := <-res
	if n < 0 {
		return 0, errAudioDevice
	}
	return n, nil
}

func (c *Capturer) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.req)
	c.mu.Unlock()
	<-c.done
}

// Player 透過 WASAPI 播放 24kHz 立體聲 PCM。
type Player struct {
	mu     sync.Mutex
	closed bool
	req    chan playReq
	done   chan struct{}
}

type playReq struct {
	pcm []int16
	res chan int
}

func NewPlayer() (*Player, error) {
	p := &Player{
		req:  make(chan playReq),
		done: make(chan struct{}),
	}
	initRes := make(chan error, 1)
	go p.loop(initRes)
	if err := <-initRes; err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Player) loop(initRes chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(p.done)

	ctx := C.ND_AudioPlayCreate()
	if ctx == nil {
		initRes <- errAudioDevice
		return
	}
	initRes <- nil
	defer func() {
		if ctx != nil {
			C.ND_AudioPlayClose(ctx)
		}
	}()

	for r := range p.req {
		if ctx == nil {
			r.res <- -1
			continue
		}
		n := int(C.ND_AudioPlayWrite(ctx, (*C.int16_t)(unsafe.Pointer(&r.pcm[0])), C.int(len(r.pcm)/2)))
		if n < 0 {
			C.ND_AudioPlayClose(ctx)
			ctx = C.ND_AudioPlayCreate()
		}
		r.res <- n
	}
}

func (p *Player) Write(pcm []int16) error {
	if len(pcm) < 2 {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errAudioDevice
	}
	res := make(chan int, 1)
	p.req <- playReq{pcm: pcm, res: res}
	p.mu.Unlock()

	if <-res < 0 {
		return errAudioDevice
	}
	return nil
}

func (p *Player) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.req)
	p.mu.Unlock()
	<-p.done
}
