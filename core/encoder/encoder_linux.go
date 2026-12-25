//go:build linux && !android && cgo

package encoder

/*
#cgo CXXFLAGS: -std=c++17 -Os -fno-rtti -fno-exceptions
#cgo LDFLAGS: -ldl -lstdc++
#include "h264_linux.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

// CheckMediaFoundationAvailable 在 Linux 明確回報非 Windows 平台
func CheckMediaFoundationAvailable() error {
	return fmt.Errorf("Windows Media Foundation: %w", errors.ErrUnsupported)
}

// H264Encoder 為 Linux 平台 H.264 編碼器（支援動態載入 OpenH264 軟體備援）。
type H264Encoder struct {
	mu            sync.Mutex
	width, height int
	handle        unsafe.Pointer
	out           []byte
	backend       string
	closed        bool
}

func NewH264Encoder(width, height, fps, bitrateKbps int) (*H264Encoder, error) {
	if width <= 0 || height <= 0 || width > 16384 || height > 16384 || int64(width)*int64(height) > 64*1024*1024 {
		return nil, fmt.Errorf("invalid encoder dimensions")
	}
	var backendBuf [256]C.char
	var errBuf [512]C.char
	handle := C.ND_LinuxH264Create(
		C.int(width), C.int(height), C.int(fps), C.int(bitrateKbps),
		&backendBuf[0], C.int(len(backendBuf)),
		&errBuf[0], C.int(len(errBuf)),
	)
	if handle == nil {
		return nil, fmt.Errorf("建立 Linux H.264 編碼器失敗: %s", C.GoString(&errBuf[0]))
	}
	backend := C.GoString(&backendBuf[0])
	fmt.Printf("✅ H.264 編碼後端: 【%s】 (%dx%d @ %dfps, %dkbps)\n", backend, width, height, fps, bitrateKbps)
	return &H264Encoder{
		width:   width,
		height:  height,
		handle:  handle,
		out:     make([]byte, max(width*height, 1024*1024)),
		backend: backend,
	}, nil
}

func (e *H264Encoder) BackendName() string {
	return e.backend
}

func (e *H264Encoder) Encode(pixels []byte) ([]byte, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == nil || len(pixels) < e.width*e.height*4 {
		return nil, false, fmt.Errorf("編碼器已關閉或畫面大小不符")
	}
	var key C.int
	n := int(C.ND_LinuxH264Encode(
		e.handle,
		(*C.uchar)(unsafe.Pointer(&pixels[0])),
		(*C.uchar)(unsafe.Pointer(&e.out[0])),
		C.int(len(e.out)),
		&key,
	))
	if n < 0 || n > len(e.out) {
		return nil, false, fmt.Errorf("Linux H.264 編碼錯誤: %d", n)
	}
	if n == 0 {
		return nil, false, nil
	}
	data := make([]byte, n)
	copy(data, e.out[:n])
	return data, key != 0, nil
}

func (e *H264Encoder) RequestKeyframe() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed && e.handle != nil {
		C.ND_LinuxH264ForceKeyframe(e.handle)
	}
}

func (e *H264Encoder) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed && e.handle != nil {
		C.ND_LinuxH264Destroy(e.handle)
		e.handle = nil
		e.closed = true
	}
}
