//go:build !windows

package config

import (
	"errors"
	"fmt"
)

func protect(data []byte, decrypt bool) ([]byte, error) {
	return nil, fmt.Errorf("config protect: %w", errors.ErrUnsupported)
}
