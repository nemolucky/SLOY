package processing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/config"
)

const (
	extendedAlphaWebP = "UklGRloAAABXRUJQVlA4WAoAAAAQAAAAAgAAAQAAQUxQSAcAAAAAUFBQUFBQAFZQOCAsAAAAkAEAnQEqAwACAAFAJiWgAnS6AAOYAP75Tz//ewX/uwX/uwX+zH8UApHAeAA="
	opaqueWebP        = "UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoDAAIAAUAmJaACdLoAA5gA/vlPP/97Bf+7Bf+7Bf7MfxQCkcB4AA=="
	alphaWebP         = "UklGRh4AAABXRUJQVlA4TBEAAAAvAkAAEAfQgiYVuVCBiOh/AAA="
	animatedWebP      = "UklGRsQAAABXRUJQVlA4WAoAAAACAAAAAgAAAQAAQU5JTQYAAAAAAAAAAABBTk1GRgAAAAAAAAAAAAIAAAEAAGQAAAJWUDggLgAAADABAJ0BKgMAAgABQCYloAADcAD++U8///3sF//uwX/+7Bf7Mf/xQ81vYMqAAABBTk1GSgAAAAAAAAAAAAIAAAEAAGQAAABWUDggMgAAADQBAJ0BKgMAAgAAACYloAADcAD+8ut///mwP/bz/wR6Af//0uD//pcH//S4P/SkAAAA"
)

func processForTest(p *Processor, ctx context.Context, input io.Reader) (Result, error) {
	var result Result
	err := p.ProcessAndUse(ctx, input, func(processed Result) error {
		result = processed
		return nil
	})
	return result, err
}

func limitsForTest() config.ImagesConfig {
	return config.ImagesConfig{
		MaxSizeBytes: 4096, MaxOutputSizeBytes: 4096, MaxWidth: 16, MaxHeight: 16, MaxPixels: 256,
		JPEGQuality: 85, MaxConcurrentProcessing: 1,
	}
}

func fixtureWebP(tb testing.TB, encoded string) []byte {
	tb.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func fixtureImage(tb testing.TB, width, height int, alpha uint8, jpg bool) []byte {
	tb.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetNRGBA(x, y, color.NRGBA{R: 175, G: 12, B: 80, A: alpha})
		}
	}
	var buffer bytes.Buffer
	var err error
	if jpg {
		err = jpeg.Encode(&buffer, img, nil)
	} else {
		err = png.Encode(&buffer, img)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return buffer.Bytes()
}

func mustProcessor(tb testing.TB, limits config.ImagesConfig) *Processor {
	tb.Helper()
	processor, err := New(limits)
	if err != nil {
		tb.Fatal(err)
	}
	return processor
}

func TestProcessFormats(t *testing.T) {
	p := mustProcessor(t, limitsForTest())
	for _, tc := range []struct {
		name  string
		data  []byte
		mime  string
		alpha uint32
	}{
		{"JPEG", fixtureImage(t, 3, 2, 255, true), "image/jpeg", 65535},
		{"opaque PNG", fixtureImage(t, 3, 2, 255, false), "image/jpeg", 65535},
		{"transparent PNG", fixtureImage(t, 3, 2, 80, false), "image/png", 80 * 257},
		{"opaque WebP", fixtureWebP(t, opaqueWebP), "image/jpeg", 65535},
		{"transparent WebP", fixtureWebP(t, alphaWebP), "image/png", 80 * 257},
		{"extended WebP with alpha", fixtureWebP(t, extendedAlphaWebP), "image/png", 80 * 257},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := processForTest(p, t.Context(), bytes.NewReader(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			if result.ContentType != tc.mime || result.SizeBytes != int64(len(result.Data)) || result.SizeBytes == 0 || result.Width != 3 || result.Height != 2 {
				t.Fatalf("unexpected result metadata: %s, %d bytes, %dx%d", result.ContentType, result.SizeBytes, result.Width, result.Height)
			}
			decode := jpeg.Decode
			if tc.mime == "image/png" {
				decode = png.Decode
			}
			decoded, err := decode(bytes.NewReader(result.Data))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, _, alpha := decoded.At(0, 0).RGBA(); alpha != tc.alpha {
				t.Fatalf("alpha = %d, want %d", alpha, tc.alpha)
			}
		})
	}
}

func addPNGChunk(data []byte, insertAt int, kind string, payload []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
	chunk = append(chunk, kind...)
	chunk = append(chunk, payload...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	result := append([]byte{}, data[:insertAt]...)
	result = append(result, chunk...)
	return append(result, data[insertAt:]...)
}

func TestProcessRejectsInvalidFormats(t *testing.T) {
	p := mustProcessor(t, limitsForTest())
	pngData := fixtureImage(t, 3, 2, 255, false)
	jpg := fixtureImage(t, 3, 2, 255, true)
	webp := fixtureWebP(t, opaqueWebP)
	// Remove the VP8X animation flag while retaining actual animation chunks.
	animated := fixtureWebP(t, animatedWebP)
	unflagged := bytes.Clone(animated)
	unflagged[20] &^= 2
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"APNG", addPNGChunk(pngData, 33, "acTL", []byte{0, 0, 0, 2, 0, 0, 0, 0}), ErrUnsupportedFormat},
		{"APNG frame data after IDAT", addPNGChunk(pngData, len(pngData)-12, "fdAT", []byte{0, 0, 0, 1}), ErrUnsupportedFormat},
		{"animated WebP", animated, ErrUnsupportedFormat},
		{"unflagged animated WebP", unflagged, ErrUnsupportedFormat},
		{"GIF", []byte("GIF89a"), ErrUnsupportedFormat},
		{"SVG", []byte("<svg/>"), ErrUnsupportedFormat},
		{"text", []byte("sample text"), ErrUnsupportedFormat},
		{"empty", nil, ErrInvalidImage},
		{"truncated PNG", pngData[:len(pngData)-13], ErrInvalidImage},
		{"truncated JPEG", jpg[:len(jpg)-8], ErrInvalidImage},
		{"truncated WebP", webp[:len(webp)-2], ErrInvalidImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := processForTest(p, t.Context(), bytes.NewReader(tc.data))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestWebPRejectsMismatchedCanvas(t *testing.T) {
	input := fixtureWebP(t, opaqueWebP)
	extended := append(bytes.Clone(input[:12]), []byte("VP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")...)
	extended = append(extended, input[12:]...)
	binary.LittleEndian.PutUint32(extended[4:8], uint32(len(extended)-8))
	_, err := processForTest(mustProcessor(t, limitsForTest()), t.Context(), bytes.NewReader(extended))
	if !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("expected mismatched frame rejection, got %v", err)
	}
}

func TestProcessLimits(t *testing.T) {
	src := fixtureImage(t, 3, 2, 255, false)
	normal := mustProcessor(t, limitsForTest())
	encoded, err := processForTest(normal, t.Context(), bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		input, output int64
		width, height int
		pixels        int64
		want          error
	}{
		{"at all limits", int64(len(src)), encoded.SizeBytes, 3, 2, 6, nil},
		{"input limit", int64(len(src)) - 1, 4096, 3, 2, 6, ErrLimitExceeded},
		{"output limit", 4096, encoded.SizeBytes - 1, 3, 2, 6, ErrLimitExceeded},
		{"width limit", 4096, 4096, 2, 2, 6, ErrLimitExceeded},
		{"height limit", 4096, 4096, 3, 1, 6, ErrLimitExceeded},
		{"pixel limit", 4096, 4096, 3, 2, 5, ErrLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := limitsForTest()
			limits.MaxSizeBytes, limits.MaxOutputSizeBytes = tc.input, tc.output
			limits.MaxWidth, limits.MaxHeight, limits.MaxPixels = tc.width, tc.height, tc.pixels
			_, err := processForTest(mustProcessor(t, limits), t.Context(), bytes.NewReader(src))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestProcessRemovesMetadata(t *testing.T) {
	jpg := fixtureImage(t, 3, 2, 255, true)
	addSegment := func(data []byte, marker byte, payload []byte) []byte {
		out := append(bytes.Clone(data[:2]), 0xff, marker)
		out = binary.BigEndian.AppendUint16(out, uint16(len(payload)+2))
		out = append(out, payload...)
		return append(out, data[2:]...)
	}
	// Little-endian TIFF with an orientation value of 6 (90 degrees clockwise).
	exif := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	jpg = addSegment(jpg, 0xe1, exif)
	jpg = addSegment(jpg, 0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00private-metadata"))
	jpg = addSegment(jpg, 0xfe, []byte("camera-comment"))
	p := mustProcessor(t, limitsForTest())
	result, err := processForTest(p, t.Context(), bytes.NewReader(jpg))
	if err != nil {
		t.Fatal(err)
	}
	if result.Width != 3 || result.Height != 2 {
		t.Fatal("EXIF orientation unexpectedly changed pixel dimensions")
	}
	for _, marker := range []string{"Exif", "private-metadata", "camera-comment"} {
		if bytes.Contains(result.Data, []byte(marker)) {
			t.Fatalf("retained %q metadata", marker)
		}
	}
	pngData := addPNGChunk(fixtureImage(t, 3, 2, 80, false), 33, "tEXt", []byte("Comment\x00private-metadata"))
	result, err = processForTest(p, t.Context(), bytes.NewReader(pngData))
	if err != nil {
		t.Fatal(err)
	}
	if result.ContentType != "image/png" || bytes.Contains(result.Data, []byte("private-metadata")) {
		t.Fatal("failed to strip PNG metadata")
	}
}

type blockedReader struct {
	started chan<- struct{}
	release <-chan struct{}
}

func (r blockedReader) Read([]byte) (int, error) {
	r.started <- struct{}{}
	<-r.release
	return 0, io.ErrUnexpectedEOF
}

func TestProcessingSlots(t *testing.T) {
	p := mustProcessor(t, limitsForTest())
	started, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	first := make(chan error, 1)
	go func() {
		_, err := processForTest(p, t.Context(), blockedReader{started: started, release: release})
		first <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first operation did not read")
	}
	waitingCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiting := make(chan error, 1)
	go func() {
		_, err := processForTest(p, waitingCtx, strings.NewReader("not an image"))
		waiting <- err
	}()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for len(p.waiters) == 0 {
		select {
		case <-deadline.C:
			t.Fatal("second operation did not queue")
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := processForTest(p, t.Context(), strings.NewReader("not an image")); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("full queue returned %v", err)
	}
	cancel()
	if err := <-waiting; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting operation returned %v", err)
	}
	release <- struct{}{}
	if err := <-first; !errors.Is(err, ErrProcessing) {
		t.Fatalf("failed reader returned %v", err)
	}
	valid := fixtureImage(t, 3, 2, 255, false)
	if _, err := processForTest(p, t.Context(), bytes.NewReader(valid)); err != nil {
		t.Fatalf("slot not released: %v", err)
	}
}

func TestCallbackErrorReleasesSlot(t *testing.T) {
	p := mustProcessor(t, limitsForTest())
	input := fixtureWebP(t, opaqueWebP)
	failure := errors.New("callback failed")
	if err := p.ProcessAndUse(t.Context(), bytes.NewReader(input), func(Result) error {
		return failure
	}); !errors.Is(err, failure) {
		t.Fatalf("callback error: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := p.ProcessAndUse(ctx, bytes.NewReader(input), func(Result) error {
		return nil
	}); err != nil {
		t.Fatalf("slot unavailable after callback error: %v", err)
	}
}

func FuzzProcess(f *testing.F) {
	f.Add(fixtureImage(f, 3, 2, 255, true))
	f.Add(fixtureImage(f, 3, 2, 80, false))
	f.Add(fixtureWebP(f, opaqueWebP))
	f.Add(fixtureWebP(f, alphaWebP))
	f.Add(fixtureWebP(f, extendedAlphaWebP))
	f.Add(fixtureWebP(f, animatedWebP))
	f.Add([]byte("invalid"))
	limits := limitsForTest()
	limits.MaxSizeBytes = 1024
	limits.MaxOutputSizeBytes = 1024
	p := mustProcessor(f, limits)
	f.Fuzz(func(t *testing.T, data []byte) {
		result, err := processForTest(p, t.Context(), bytes.NewReader(data))
		if err != nil {
			return
		}
		if result.SizeBytes <= 0 || result.SizeBytes != int64(len(result.Data)) || result.SizeBytes > limits.MaxOutputSizeBytes {
			t.Fatal("successful output exceeded byte contract")
		}
		if err := p.checkDimensions(result.Width, result.Height); err != nil {
			t.Fatal(err)
		}
		if result.ContentType != "image/jpeg" && result.ContentType != "image/png" {
			t.Fatal("unexpected output MIME")
		}
	})
}

func BenchmarkProcessPNG(b *testing.B) {
	for _, side := range []int{256, 4096} {
		b.Run(fmt.Sprintf("%dx%d", side, side), func(b *testing.B) {
			src := fixtureImage(b, side, side, 255, false)
			limits := config.ImagesConfig{MaxSizeBytes: 5242880, MaxOutputSizeBytes: 5242880, MaxWidth: 4096, MaxHeight: 4096, MaxPixels: 16777216, JPEGQuality: 85, MaxConcurrentProcessing: 2}
			p := mustProcessor(b, limits)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := processForTest(p, b.Context(), bytes.NewReader(src)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
