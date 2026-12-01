package securedesktop

import "kvm/core/capture"

// Secure desktops use the compatibility path first; an error falls back to
// the other backend. Keep ordinary desktops on DXGI for their normal workload.
func createDesktopCapture[D capture.Capturer, G capture.Capturer](secure bool, dxgi func() D, gdi func() G) (capture.Capturer, string, error) {
	create := func(useGDI bool) capture.Capturer {
		if useGDI {
			return gdi()
		}
		return dxgi()
	}
	var last error
	for _, useGDI := range []bool{secure, !secure} {
		c := create(useGDI)
		if err := c.Init(); err == nil {
			backend := "dxgi"
			if useGDI {
				backend = "gdi"
			}
			return c, backend, nil
		} else {
			last = err
			c.Close()
		}
	}
	return nil, "", last
}

// Coarse diagnostics only, never persist pixels or content-derived hashes.
func blackPermille(pixels []byte) int {
	count, black := 0, 0
	step := max(1, len(pixels)/4/1024)
	for i := 0; i+3 < len(pixels); i += step * 4 {
		count++
		if pixels[i] <= 8 && pixels[i+1] <= 8 && pixels[i+2] <= 8 {
			black++
		}
	}
	if count == 0 {
		return 0
	}
	return black * 1000 / count
}
