package native

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"kvm/core/identity"
	"os"
	"runtime"
	"testing"
	"time"
)

func sampleHistoryWallpaper() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 480, 270))
	for y := 0; y < 270; y++ {
		for x := 0; x < 480; x++ {
			im.SetRGBA(x, y, color.RGBA{uint8(28 + x/5), uint8(65 + y/3), uint8(130 + x/6), 255})
		}
	}
	var out bytes.Buffer
	_ = jpeg.Encode(&out, im, &jpeg.Options{Quality: 75})
	return out.Bytes()
}

func TestHistoryWallpaperValidation(t *testing.T) {
	data := sampleHistoryWallpaper()
	if !ValidWallpaper(data) {
		t.Fatal("valid wallpaper rejected")
	}
	for _, bad := range [][]byte{[]byte("invalid jpeg"), make([]byte, identity.MaxWallpaperBytes+1)} {
		if ValidWallpaper(bad) {
			t.Fatal("invalid wallpaper accepted")
		}
	}
	im := image.NewRGBA(image.Rect(0, 0, 481, 10))
	var out bytes.Buffer
	_ = jpeg.Encode(&out, im, nil)
	if ValidWallpaper(out.Bytes()) {
		t.Fatal("oversized dimensions accepted")
	}
	_, w, h, err := wallpaperPixels(data)
	if err != nil || w != 480 || h != 270 {
		t.Fatal("wrong wallpaper dimensions", w, h, err)
	}
}

func TestNativeWallpaperThumbnail(t *testing.T) {
	data, err := Wallpaper()
	if err != nil {
		t.Fatal(err)
	}
	if !ValidWallpaper(data) {
		t.Fatal("native wallpaper did not produce a valid bounded JPEG")
	}
}

// This preview uses synthetic records, no stored identity, no network and no
// injected desktop input. It permits manual/Computer Use visual verification.
func TestHistoryPreview(t *testing.T) {
	if os.Getenv("NANODESK_TEST_HISTORY_PREVIEW") != "1" {
		t.Skip("opt-in native history preview")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !Init() || !testShowWindow() {
		t.Fatal("native UI init failed")
	}
	MainText(0, "1234567890")
	MainText(1, "預覽 · 測試資料，未建立連線")
	data := sampleHistoryWallpaper()
	History([]identity.SavedComputer{
		{ID: "2000000001", Name: "工作室電腦", Password: "synthetic-test-only", Wallpaper: data},
		{ID: "2000000002", Name: "客廳電腦", Wallpaper: data},
		{ID: "2000000003", Name: "沒有桌布的電腦"},
		{ID: "2000000004", Name: "名稱很長的電腦 · 排版與捲動驗證", Wallpaper: data},
	})
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		event, result := Poll()
		if result < 0 {
			return
		}
		if result > 0 && event.Kind == 44 {
			t.Log("synthetic quick-connect event received")
		}
		if result > 0 && event.Kind == 43 {
			t.Log("synthetic edit event received")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
