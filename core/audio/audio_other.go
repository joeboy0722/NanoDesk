//go:build !windows

package audio

import (
	"errors"
	"fmt"
	"sync"
)

var (
	platformMu          sync.RWMutex
	platformReadFrames  func([]int16) (int, error)
	platformCapClose    func()
	platformWriteFrames func([]int16) error
	platformPlayClose   func()
)

// SetPlatformCapturer 註冊非 Windows 平台之音訊擷取實作；傳入 nil 代表明確不支援。
func SetPlatformCapturer(readFn func([]int16) (int, error), closeFn func()) {
	platformMu.Lock()
	platformReadFrames = readFn
	platformCapClose = closeFn
	platformMu.Unlock()
}

// SetPlatformPlayer 註冊非 Windows 平台之音訊播放實作；傳入 nil 代表明確不支援。
func SetPlatformPlayer(writeFn func([]int16) error, closeFn func()) {
	platformMu.Lock()
	platformWriteFrames = writeFn
	platformPlayClose = closeFn
	platformMu.Unlock()
}

type Capturer struct {
	readFn  func([]int16) (int, error)
	closeFn func()
}

func NewCapturer() (*Capturer, error) {
	platformMu.RLock()
	r, c := platformReadFrames, platformCapClose
	platformMu.RUnlock()
	if r == nil {
		return nil, fmt.Errorf("audio capturer: %w", errors.ErrUnsupported)
	}
	return &Capturer{readFn: r, closeFn: c}, nil
}

func (c *Capturer) ReadFrames(buf []int16) (int, error) {
	if c.readFn == nil {
		return 0, errors.ErrUnsupported
	}
	return c.readFn(buf)
}

func (c *Capturer) Close() {
	if c.closeFn != nil {
		c.closeFn()
	}
}

type Player struct {
	writeFn func([]int16) error
	closeFn func()
}

func NewPlayer() (*Player, error) {
	platformMu.RLock()
	w, c := platformWriteFrames, platformPlayClose
	platformMu.RUnlock()
	if w == nil {
		return nil, fmt.Errorf("audio player: %w", errors.ErrUnsupported)
	}
	return &Player{writeFn: w, closeFn: c}, nil
}

func (p *Player) Write(pcm []int16) error {
	if p.writeFn == nil {
		return errors.ErrUnsupported
	}
	return p.writeFn(pcm)
}

func (p *Player) Close() {
	if p.closeFn != nil {
		p.closeFn()
	}
}
