package native

import (
	"kvm/core/desktop"
	"kvm/core/detail"
	"kvm/core/encoder"
	"runtime"
	"testing"
	"time"
)

func textError(src, out []byte) (float64, float64) {
	var sum, thin, count int
	for i := 0; i < len(src); i += 4 {
		if src[i+1] > 230 {
			continue
		}
		count++
		for j := 0; j < 3; j++ {
			delta := int(out[i+j]) - int(src[i+j])
			sum += max(delta, -delta)
		}
		if int(out[i+1])-int(src[i+1]) > 32 {
			thin++
		}
	}
	return float64(sum) / float64(count*3), 100 * float64(thin) / float64(count)
}

func TestDesktopTextQuality(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const width, height = 1920, 1080
	const size = width * height * 4
	const rate = 20000
	var sender detail.Sender
	var pacer desktop.VideoPacer
	var receiver detail.Receiver
	var restored int
	var extra int

	src := make([]byte, size*2)
	if !testText(src, width, height*2) {
		t.Fatal("render text")
	}
	d := testDecoderCreate()
	if d == nil {
		t.Fatal("decoder")
	}
	defer testDecoderClose(d)
	enc, err := encoder.NewH264Encoder(width, height, 30, rate)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	var elapsed time.Duration
	var motionStart, staticStart time.Time
	var largestGap time.Duration
	var previous time.Time
	var decoded, bytes int
	for i := 0; i < 100; i++ {
		offset := min(i, 59) * 13 * width * 4
		pixels := src[offset : offset+size]
		start := time.Now()
		if i == 0 {
			motionStart = start
		}
		if i == 60 {
			staticStart = start
		}
		data, _, err := enc.Encode(pixels)
		if err != nil || len(data) == 0 {
			t.Fatalf("encode %d %v", i, err)
		}
		packet := append(make([]byte, 5), data...)
		wrapped := sender.Wrap(packet, pixels, width, height, rate*1000/8/30-len(packet), start)
		video, meta := detail.Split(wrapped[5:])
		extra += len(meta)
		result, w, h := testDecoderFeed(d, video)
		if result > 0 {
			covered := receiver.Apply(meta, decoderPixels(d, w*h*4), w, h)
			if covered == height && restored == 0 {
				restored = i
				t.Logf("restored after %v", time.Since(staticStart))
			}
		}
		if result < 0 || w != width || h < height {
			t.Fatalf("decode %d %dx%d result %d", i, w, h, result)
		}
		if i < 60 {
			if !previous.IsZero() {
				largestGap = max(largestGap, time.Since(previous))
			}
			previous = time.Now()
			bytes += len(wrapped)
			if result > 0 {
				decoded++
			}
		}
		deadline := start.Add(pacer.Interval(len(data), rate))
		time.Sleep(time.Until(deadline))
		if i == 59 {
			elapsed = time.Since(motionStart)
			t.Logf("largest gap %v", largestGap)
		}
		if i == 59 || i == 99 {
			out := testPixels(d, size)
			mae, thin := textError(pixels, out)
			if i == 99 && (mae != 0 || restored == 0) {
				t.Errorf("static error %.2f", mae)
			}
			t.Logf("frame=%d RGB MAE=%.2f lighter strokes=%.2f%%", i, mae, thin)
		}
	}
	t.Logf("motion decoded=%d/60 paced FPS=%.2f bytes=%d", decoded, float64(decoded)/elapsed.Seconds(), bytes)
	t.Logf("first exact frame=%d detail bytes=%d", restored, extra)
	if decoded < 58 {
		t.Fatal("motion decode loss")
	}
}
