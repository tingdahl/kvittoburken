package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
)

func buildExifAPP1Segment(bo binary.ByteOrder, orientation uint16) []byte {
	var tiff bytes.Buffer
	if bo == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	_ = binary.Write(&tiff, bo, uint16(42))
	_ = binary.Write(&tiff, bo, uint32(8)) // IFD0 offset
	_ = binary.Write(&tiff, bo, uint16(1)) // 1 directory entry
	_ = binary.Write(&tiff, bo, uint16(exifOrientationTag))
	_ = binary.Write(&tiff, bo, uint16(3)) // SHORT
	_ = binary.Write(&tiff, bo, uint32(1)) // count
	_ = binary.Write(&tiff, bo, orientation)
	_ = binary.Write(&tiff, bo, uint16(0)) // padding
	_ = binary.Write(&tiff, bo, uint32(0)) // next IFD offset

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	segLen := uint16(len(payload) + 2)
	var seg bytes.Buffer
	seg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&seg, binary.BigEndian, segLen)
	seg.Write(payload)
	return seg.Bytes()
}

func injectJPEGAPP1(jpg []byte, app1 []byte) []byte {
	out := make([]byte, 0, len(jpg)+len(app1))
	out = append(out, jpg[0], jpg[1]) // SOI
	out = append(out, app1...)
	out = append(out, jpg[2:]...)
	return out
}

func encodeJPEGBytes(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func makeNoisyImage(w, h int, seed int64) *image.RGBA {
	rng := rand.New(rand.NewSource(seed))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(rng.Intn(256))
		img.Pix[i+1] = uint8(rng.Intn(256))
		img.Pix[i+2] = uint8(rng.Intn(256))
		img.Pix[i+3] = 255
	}
	return img
}

func TestComputeTargetImageDimensions(t *testing.T) {
	cases := []struct {
		name     string
		w, h     int
		wantW    int
		wantH    int
		checkMax bool
	}{
		{"small image no upscale", 800, 600, 800, 600, false},
		{"exact short edge within area", 1600, 2400, 1600, 2400, false},
		{"12MP photo", 3024, 4032, 1600, 2133, false},
		{"48MP photo", 6048, 8064, 1600, 2133, false},
		{"landscape 48MP photo", 8064, 6048, 2133, 1600, false},
		{"tall 1:5 thermal receipt", 1200, 6000, 948, 4743, false},
		{"extreme 1:10 strip capped by long edge", 600, 6000, 480, 4800, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotW, gotH := ComputeTargetImageDimensions(tc.w, tc.h)
			if gotW != tc.wantW || gotH != tc.wantH {
				t.Fatalf("ComputeTargetImageDimensions(%d, %d) = (%d, %d), want (%d, %d)",
					tc.w, tc.h, gotW, gotH, tc.wantW, tc.wantH)
			}
			if int64(gotW)*int64(gotH) > ImageMaxAreaPixels {
				t.Fatalf("area %d exceeds ImageMaxAreaPixels %d", int64(gotW)*int64(gotH), ImageMaxAreaPixels)
			}
		})
	}
}

func TestParseAndApplyExifOrientation_AllEight(t *testing.T) {
	// Asymmetric 60x40 image with distinct corner colors:
	// TL = Red, TR = Green, BL = Blue, BR = Yellow
	const w, h = 60, 40
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	red := color.RGBA{R: 255, G: 0, B: 0, A: 255}
	green := color.RGBA{R: 0, G: 255, B: 0, A: 255}
	blue := color.RGBA{R: 0, G: 0, B: 255, A: 255}
	yellow := color.RGBA{R: 255, G: 255, B: 0, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			switch {
			case x < w/2 && y < h/2:
				src.SetRGBA(x, y, red)
			case x >= w/2 && y < h/2:
				src.SetRGBA(x, y, green)
			case x < w/2 && y >= h/2:
				src.SetRGBA(x, y, blue)
			default:
				src.SetRGBA(x, y, yellow)
			}
		}
	}
	baseJPG := encodeJPEGBytes(t, src, 95)

	// Expected top-left color and output dimensions after EXIF transform
	expectations := []struct {
		orient     uint16
		wantW      int
		wantH      int
		wantTL     color.RGBA
	}{
		{1, w, h, red},
		{2, w, h, green},  // flip H -> old TR moves to TL
		{3, w, h, yellow}, // rot 180 -> old BR moves to TL
		{4, w, h, blue},   // flip V -> old BL moves to TL
		{5, h, w, red},    // transpose -> old (0,0) stays at TL
		{6, h, w, blue},   // rot 90 CW -> old BL (0,h-1) moves to TL (0,0)
		{7, h, w, yellow}, // transverse -> old BR moves to TL
		{8, h, w, green},  // rot 270 CW -> old TR (w-1,0) moves to TL (0,0)
	}

	assertNear := func(t *testing.T, got color.Color, want color.RGBA, label string) {
		t.Helper()
		gr, gg, gb, _ := got.RGBA()
		r, g, b := int(gr>>8), int(gg>>8), int(gb>>8)
		diff := absInt(r-int(want.R)) + absInt(g-int(want.G)) + absInt(b-int(want.B))
		if diff > 60 {
			t.Errorf("%s: got RGB(%d,%d,%d), want ~RGB(%d,%d,%d)", label, r, g, b, want.R, want.G, want.B)
		}
	}

	for _, boCase := range []struct {
		name string
		bo   binary.ByteOrder
	}{
		{"LittleEndian", binary.LittleEndian},
		{"BigEndian", binary.BigEndian},
	} {
		for _, exp := range expectations {
			name := boCase.name + "_orient_" + string(rune('0'+exp.orient))
			t.Run(name, func(t *testing.T) {
				app1 := buildExifAPP1Segment(boCase.bo, exp.orient)
				jpg := injectJPEGAPP1(baseJPG, app1)

				if got := parseJPEGExifOrientation(jpg); got != int(exp.orient) {
					t.Fatalf("parseJPEGExifOrientation = %d, want %d", got, exp.orient)
				}

				outName, outData, err := OptimizeIncomingImage("photo.jpg", jpg)
				if err != nil {
					t.Fatalf("OptimizeIncomingImage failed: %v", err)
				}
				if outName != "photo.jpg" {
					t.Fatalf("outName = %q, want photo.jpg", outName)
				}

				decoded, _, err := image.Decode(bytes.NewReader(outData))
				if err != nil {
					t.Fatalf("failed to decode optimized image: %v", err)
				}
				bounds := decoded.Bounds()
				if bounds.Dx() != exp.wantW || bounds.Dy() != exp.wantH {
					t.Fatalf("dimensions = %dx%d, want %dx%d", bounds.Dx(), bounds.Dy(), exp.wantW, exp.wantH)
				}
				assertNear(t, decoded.At(2, 2), exp.wantTL, "top-left")
			})
		}
	}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestParseJPEGExifOrientation_Malformed(t *testing.T) {
	cases := [][]byte{
		nil,
		{},
		{0xFF, 0xD8},
		{0x00, 0x00, 0x00, 0x00},
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x05, 'E', 'x', 'i'},           // truncated segment
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10, 'E', 'x', 'i', 'f', 0, 0, 'X', 'X', 0, 42, 0, 0}, // bad endianness
		append([]byte{0xFF, 0xD8}, buildExifAPP1Segment(binary.LittleEndian, 99)...),          // out of range orientation
	}
	for i, data := range cases {
		if got := parseJPEGExifOrientation(data); got != 1 {
			t.Errorf("case %d: parseJPEGExifOrientation = %d, want 1", i, got)
		}
	}
}

func TestOptimizeIncomingImage_DownsizesHighResJPEG(t *testing.T) {
	// 4000x3000 noisy image produces a large JPEG (> 3 MiB at high quality)
	src := makeNoisyImage(4000, 3000, 42)
	raw := encodeJPEGBytes(t, src, 95)

	outName, outData, err := OptimizeIncomingImage("receipt.jpg", raw)
	if err != nil {
		t.Fatalf("OptimizeIncomingImage failed: %v", err)
	}
	if outName != "receipt.jpg" {
		t.Fatalf("outName = %q, want receipt.jpg", outName)
	}
	if int64(len(outData)) > MaxImageUploadSizeBytes {
		t.Fatalf("optimized JPEG size %d exceeds limit %d", len(outData), MaxImageUploadSizeBytes)
	}
	if len(outData) >= len(raw) {
		t.Fatalf("expected optimized JPEG (%d) to be smaller than raw (%d)", len(outData), len(raw))
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(outData))
	if err != nil {
		t.Fatalf("DecodeConfig failed: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("format = %q, want jpeg", format)
	}
	// Downsized to 2133x1600 (or slightly smaller if quality ladder triggered scale retry)
	if cfg.Width > 2133 || cfg.Height > 1600 {
		t.Fatalf("unexpected dimensions %dx%d, expected <= 2133x1600", cfg.Width, cfg.Height)
	}
}

func TestOptimizeIncomingImage_SmallPNGPreservedUntouched(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	raw := buf.Bytes()

	outName, outData, err := OptimizeIncomingImage("swish.png", raw)
	if err != nil {
		t.Fatalf("OptimizeIncomingImage failed: %v", err)
	}
	if outName != "swish.png" {
		t.Fatalf("outName = %q, want swish.png", outName)
	}
	if !bytes.Equal(outData, raw) {
		t.Fatalf("expected small PNG returned byte-for-byte untouched")
	}
}

func TestOptimizeIncomingImage_LargeTransparentPNGConvertedToJPGOnWhite(t *testing.T) {
	// Create a 2400x3200 transparent RGBA image with a noisy center band so PNG stays > 1 MiB
	const w, h = 2400, 3200
	rng := rand.New(rand.NewSource(7))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// Top and bottom stay fully transparent (A=0)
	// Middle band has opaque random noise so lossless PNG stays large (> 1 MiB)
	for y := 400; y < 1800; y++ {
		for x := 200; x < 2200; x++ {
			idx := img.PixOffset(x, y)
			img.Pix[idx] = uint8(rng.Intn(256))
			img.Pix[idx+1] = uint8(rng.Intn(256))
			img.Pix[idx+2] = uint8(rng.Intn(256))
			img.Pix[idx+3] = 255
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	raw := buf.Bytes()

	outName, outData, err := OptimizeIncomingImage("scan.PNG", raw)
	if err != nil {
		t.Fatalf("OptimizeIncomingImage failed: %v", err)
	}
	if outName != "scan.jpg" {
		t.Fatalf("outName = %q, want scan.jpg", outName)
	}
	if int64(len(outData)) > MaxImageUploadSizeBytes {
		t.Fatalf("optimized output size %d exceeds limit %d", len(outData), MaxImageUploadSizeBytes)
	}

	decoded, format, err := image.Decode(bytes.NewReader(outData))
	if err != nil {
		t.Fatalf("image.Decode failed: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("format = %q, want jpeg", format)
	}

	// Previously transparent top-left pixel MUST be flattened onto white (not black!)
	r, g, b, _ := decoded.At(5, 5).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("expected transparent corner flattened to white, got RGB(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestOptimizeIncomingImage_DecompressionBombRejected(t *testing.T) {
	// Craft minimal PNG signature + IHDR with valid CRC claiming 20000x20000 (400 MP > MaxIncomingImagePixels)
	var buf bytes.Buffer
	buf.Write(pngMagicHeader)
	_ = binary.Write(&buf, binary.BigEndian, uint32(13)) // IHDR length
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(20000)) // width
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(20000)) // height
	ihdr.Write([]byte{8, 6, 0, 0, 0})                        // bit depth, color type, compression, filter, interlace
	buf.Write(ihdr.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))

	_, _, err := OptimizeIncomingImage("bomb.png", buf.Bytes())
	if !errors.Is(err, ErrInvalidIncomingAttachment) {
		t.Fatalf("expected ErrInvalidIncomingAttachment for bomb PNG, got %v", err)
	}
}

func TestOptimizeIncomingImage_OversizedCorruptJPEGRejected(t *testing.T) {
	corrupt := make([]byte, MaxImageUploadSizeBytes+1024)
	copy(corrupt, jpegMagicHeader)
	_, _, err := OptimizeIncomingImage("corrupt.jpg", corrupt)
	if !errors.Is(err, ErrInvalidIncomingAttachment) {
		t.Fatalf("expected ErrInvalidIncomingAttachment for oversized corrupt JPEG, got %v", err)
	}
}

func TestOptimizeIncomingImage_NonImagePassthrough(t *testing.T) {
	pdf := []byte("%PDF-1.4\nhello\n%%EOF\n")
	outName, outData, err := OptimizeIncomingImage("invoice.pdf", pdf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outName != "invoice.pdf" || !bytes.Equal(outData, pdf) {
		t.Fatalf("expected PDF passed through unchanged")
	}
}
