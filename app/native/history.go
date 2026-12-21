package native

/*
#include "native.h"
*/
import "C"

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"kvm/core/identity"
	"unsafe"
)

func Wallpaper() ([]byte, error) {
	const w, h = 480, 270
	pixels := make([]byte, w*h*4)
	if C.ND_Wallpaper((*C.uchar)(unsafe.Pointer(&pixels[0])), w, h) == 0 {
		return nil, fmt.Errorf("無法取得桌布")
	}
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, &image.RGBA{Pix: pixels, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, &jpeg.Options{Quality: 75}); err != nil {
		return nil, err
	}
	if out.Len() > identity.MaxWallpaperBytes {
		return nil, fmt.Errorf("桌布縮圖過大")
	}
	return out.Bytes(), nil
}

func wallpaperPixels(data []byte) ([]byte, int, int, error) {
	if len(data) == 0 {
		return nil, 0, 0, nil
	}
	if len(data) > identity.MaxWallpaperBytes {
		return nil, 0, 0, fmt.Errorf("桌布縮圖過大")
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > 480 || c.Height > 270 {
		return nil, 0, 0, fmt.Errorf("桌布縮圖無效")
	}
	im, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	pixels := make([]byte, c.Width*c.Height*4)
	for y := 0; y < c.Height; y++ {
		for x := 0; x < c.Width; x++ {
			r, g, b, _ := im.At(x, y).RGBA()
			i := (y*c.Width + x) * 4
			pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = byte(b>>8), byte(g>>8), byte(r>>8), 255
		}
	}
	return pixels, c.Width, c.Height, nil
}

func ValidWallpaper(data []byte) bool { _, _, _, err := wallpaperPixels(data); return err == nil }

func History(computers []identity.SavedComputer) {
	C.ND_HistoryBegin()
	for _, c := range computers {
		func() {
			server, fs := str(c.Server)
			defer fs()
			id, fi := str(c.ID)
			defer fi()
			name, fn := str(c.Name)
			defer fn()
			password, fp := str(c.Password)
			defer fp()
			pixels, w, h, err := wallpaperPixels(c.Wallpaper)
			var p *C.uchar
			if err == nil && len(pixels) > 0 {
				p = (*C.uchar)(unsafe.Pointer(&pixels[0]))
			}
			C.ND_HistoryAdd(server, id, name, password, p, C.int(w), C.int(h), boolean(c.AllowAI))
		}()
	}
	C.ND_HistoryEnd()
}
