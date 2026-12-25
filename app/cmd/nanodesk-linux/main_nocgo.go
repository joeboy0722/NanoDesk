//go:build linux && !android && !cgo

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "❌ NanoDesk Linux CLI 需要啟用 CGO (CGO_ENABLED=1) 以連結 X11 與編碼後端")
	os.Exit(1)
}
