//go:build linux && !android && !cgo

package clipboard

func RegisterLinuxClipboard() bool { return false }
