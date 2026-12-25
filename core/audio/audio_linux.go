//go:build linux && !android && cgo

package audio

/*
#cgo LDFLAGS: -ldl
#include "pulse_linux.h"
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

// RegisterLinuxPulseAudio 註冊 Linux PulseAudio/PipeWire 音訊擷取與播放實作。
// 動態載入 libpulse-simple.so.0，無須在 Headless 環境連結或預裝音效函式庫。
func RegisterLinuxPulseAudio() {
	var capMu sync.Mutex
	var capHandle unsafe.Pointer
	ensureCap := func() (unsafe.Pointer, error) {
		capMu.Lock()
		defer capMu.Unlock()
		if capHandle != nil {
			return capHandle, nil
		}
		var errBuf [256]C.char
		h := C.ND_PulseOpenCapture(C.int(SampleRate), C.int(Channels), &errBuf[0], C.int(len(errBuf)))
		if h == nil {
			return nil, fmt.Errorf("Linux 音訊擷取開啟失敗: %s", C.GoString(&errBuf[0]))
		}
		capHandle = h
		return h, nil
	}

	SetPlatformCapturer(
		func(buf []int16) (int, error) {
			if len(buf) < Channels {
				return 0, fmt.Errorf("audio buffer too small")
			}
			h, err := ensureCap()
			if err != nil {
				return 0, err
			}
			frames := len(buf) / Channels
			n := int(C.ND_PulseRead(h, (*C.int16_t)(unsafe.Pointer(&buf[0])), C.int(frames)))
			if n < 0 {
				return 0, fmt.Errorf("PulseAudio 讀取失敗: %d", n)
			}
			return n, nil
		},
		func() {
			capMu.Lock()
			if capHandle != nil {
				C.ND_PulseClose(capHandle)
				capHandle = nil
			}
			capMu.Unlock()
		},
	)

	var playMu sync.Mutex
	var playHandle unsafe.Pointer
	ensurePlay := func() (unsafe.Pointer, error) {
		playMu.Lock()
		defer playMu.Unlock()
		if playHandle != nil {
			return playHandle, nil
		}
		var errBuf [256]C.char
		h := C.ND_PulseOpenPlay(C.int(SampleRate), C.int(Channels), &errBuf[0], C.int(len(errBuf)))
		if h == nil {
			return nil, fmt.Errorf("Linux 音訊播放開啟失敗: %s", C.GoString(&errBuf[0]))
		}
		playHandle = h
		return h, nil
	}

	SetPlatformPlayer(
		func(pcm []int16) error {
			if len(pcm) < Channels {
				return nil
			}
			h, err := ensurePlay()
			if err != nil {
				return err
			}
			frames := len(pcm) / Channels
			if rc := int(C.ND_PulseWrite(h, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(frames))); rc < 0 {
				return fmt.Errorf("PulseAudio 寫入失敗: %d", rc)
			}
			return nil
		},
		func() {
			playMu.Lock()
			if playHandle != nil {
				C.ND_PulseClose(playHandle)
				playHandle = nil
			}
			playMu.Unlock()
		},
	)
}
