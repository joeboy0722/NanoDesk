//go:build !windows

package desktop

import (
	"errors"
	"fmt"
	"kvm/core/capture"
)

func newStreamHub() (*StreamHub, error) {
	return nil, fmt.Errorf("default desktop host: %w", errors.ErrUnsupported)
}

func newDefaultCapturer() (capture.Capturer, error) {
	return nil, fmt.Errorf("default capturer: %w", errors.ErrUnsupported)
}
