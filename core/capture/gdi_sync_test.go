package capture

import (
	"runtime"
	"testing"
	"unsafe"
)

// Exercise real GDI without reading or modifying the interactive desktop.
func TestGDIBatchedPixelsAreCompleteBeforeReturn(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	makeDIB := func() *gdiMonitorContext {
		dc, _, _ := procCreateCompatibleDC.Call(0)
		if dc == 0 {
			t.Fatal("CreateCompatibleDC")
		}
		t.Cleanup(func() { procDeleteDC.Call(dc) })
		h := bitmapInfoHeader{BiSize: uint32(unsafe.Sizeof(bitmapInfoHeader{})), BiWidth: 64, BiHeight: -64, BiPlanes: 1, BiBitCount: 32}
		var bits unsafe.Pointer
		bitmap, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&h)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bitmap == 0 || bits == nil {
			t.Fatal("CreateDIBSection")
		}
		old, _, _ := procSelectObject.Call(dc, bitmap)
		if old == 0 || old == ^uintptr(0) {
			procDeleteObject.Call(bitmap)
			t.Fatal("SelectObject")
		}
		t.Cleanup(func() { procSelectObject.Call(dc, old); procDeleteObject.Call(bitmap) })
		return &gdiMonitorContext{m: Monitor{Width: 64, Height: 64}, memDC: dc, buf: unsafe.Slice((*byte)(bits), 64*64*4)}
	}
	src, dst := makeDIB(), makeDIB()
	for frame := 0; frame < 256; frame++ {
		value := byte(frame)
		for i := 0; i < len(src.buf); i += 4 {
			src.buf[i], src.buf[i+1], src.buf[i+2] = value, value^0x55, value^0xaa
		}
		if err := copyGDIBits(dst, src.memDC); err != nil {
			t.Fatal(err)
		}
		// Read immediately, before another GDI call could implicitly flush.
		for i := 0; i < len(dst.buf); i += 4 {
			if dst.buf[i] != value || dst.buf[i+1] != value^0x55 || dst.buf[i+2] != value^0xaa {
				t.Fatalf("frame %d pixel %d still contains earlier pixels", frame, i/4)
			}
		}
	}
}
