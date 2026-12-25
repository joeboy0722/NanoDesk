//go:build !windows && (!linux || android || !cgo)

package encoder

import (
	"errors"
	"fmt"
)

// CheckMediaFoundationAvailable 在非 Windows 平台明確回報不支援
func CheckMediaFoundationAvailable() error {
	return fmt.Errorf("Windows Media Foundation: %w", errors.ErrUnsupported)
}

// H264Encoder 為非 Windows 平台之佔位型別，所有建立呼叫均明確回報不支援
type H264Encoder struct{}

// NewH264Encoder 在非 Windows 平台明確回報不支援，應由平台專屬編碼管線注入已編碼影格
func NewH264Encoder(width, height, fps, bitrateKbps int) (*H264Encoder, error) {
	return nil, fmt.Errorf("H264Encoder: %w", errors.ErrUnsupported)
}

func (e *H264Encoder) Encode(pixels []byte) ([]byte, bool, error) {
	return nil, false, errors.ErrUnsupported
}

func (e *H264Encoder) RequestKeyframe() {}

func (e *H264Encoder) Close() {}
