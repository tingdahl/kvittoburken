package files

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

const (
	ImageSkipOptimizeBytes    int64 = 512 << 10 // 512 KiB
	PNGKeepMaxBytes           int64 = 1 << 20   // 1 MiB
	ImageMaxShortEdge               = 1600
	ImageMaxLongEdge                = 4800
	ImageMaxAreaPixels              = 4_500_000
	MaxIncomingImagePixels          = 100_000_000
	MaxIncomingImageDimension       = 32768
)

var (
	imageQualityLadder = []int{85, 78, 70, 62}
	exifSignature      = []byte("Exif\x00\x00")
)

const (
	imageScaleRetryFactor = 0.8
	imageMaxScaleRetries  = 2
	exifOrientationTag    = 0x0112
)

// ComputeTargetImageDimensions computes receipt-safe target dimensions that cap the short edge,
// long edge, and total pixel area without upscaling or crushing tall thermal receipts.
func ComputeTargetImageDimensions(srcW, srcH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return srcW, srcH
	}

	shortEdge := srcW
	longEdge := srcH
	if srcH < srcW {
		shortEdge = srcH
		longEdge = srcW
	}

	scale := 1.0
	if shortEdge > ImageMaxShortEdge {
		s := float64(ImageMaxShortEdge) / float64(shortEdge)
		if s < scale {
			scale = s
		}
	}
	if longEdge > ImageMaxLongEdge {
		s := float64(ImageMaxLongEdge) / float64(longEdge)
		if s < scale {
			scale = s
		}
	}

	area := float64(srcW) * float64(srcH)
	if area > float64(ImageMaxAreaPixels) {
		s := math.Sqrt(float64(ImageMaxAreaPixels) / area)
		if s < scale {
			scale = s
		}
	}

	if scale >= 1.0 {
		return srcW, srcH
	}

	dstW := int(math.Floor(float64(srcW)*scale + 1e-9))
	dstH := int(math.Floor(float64(srcH)*scale + 1e-9))
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	return dstW, dstH
}

// parseJPEGExifOrientation reads EXIF IFD0 Orientation (tag 0x0112) from a JPEG byte slice.
// Returns 1 (normal) if missing, unsupported, or corrupt.
func parseJPEGExifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}

	offset := 2
	for offset+1 < len(data) {
		if data[offset] != 0xFF {
			return 1
		}
		for offset < len(data) && data[offset] == 0xFF {
			offset++
		}
		if offset >= len(data) {
			return 1
		}
		marker := data[offset]
		offset++

		// End of headers / image data or standalone markers
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}

		if offset+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		if segLen < 2 || offset+segLen > len(data) {
			return 1
		}

		if marker == 0xE1 && segLen >= 2+len(exifSignature)+8 {
			payload := data[offset+2 : offset+segLen]
			if bytes.HasPrefix(payload, exifSignature) {
				if orient := parseTIFFOrientation(payload[len(exifSignature):]); orient >= 1 && orient <= 8 {
					return orient
				}
			}
		}

		offset += segLen
	}

	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}

	var bo binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}

	if bo.Uint16(tiff[2:4]) != 42 {
		return 1
	}

	ifdOffset := int(bo.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}

	entryCount := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entriesStart := ifdOffset + 2
	for i := 0; i < entryCount; i++ {
		entryOff := entriesStart + i*12
		if entryOff+12 > len(tiff) {
			return 1
		}
		tag := bo.Uint16(tiff[entryOff : entryOff+2])
		if tag == exifOrientationTag {
			typ := bo.Uint16(tiff[entryOff+2 : entryOff+4])
			count := bo.Uint32(tiff[entryOff+4 : entryOff+8])
			if typ == 3 && count >= 1 { // SHORT
				val := int(bo.Uint16(tiff[entryOff+8 : entryOff+10]))
				if val >= 1 && val <= 8 {
					return val
				}
			}
			return 1
		}
	}

	return 1
}

// applyExifOrientation transforms src according to EXIF orientation values 1..8.
func applyExifOrientation(src image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return src
	}

	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return src
	}

	dstW, dstH := w, h
	if orientation >= 5 && orientation <= 8 {
		dstW, dstH = h, w
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2: // Flip horizontal
				dx, dy = w-1-x, y
			case 3: // Rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // Flip vertical
				dx, dy = x, h-1-y
			case 5: // Transpose (flip horizontal + rotate 270 CW)
				dx, dy = y, x
			case 6: // Rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // Transverse (flip horizontal + rotate 90 CW)
				dx, dy = h-1-y, w-1-x
			case 8: // Rotate 270 CW
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.Set(dx, dy, src.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}

	return dst
}

// flattenOntoWhite composites src onto an opaque white RGBA image.
func flattenOntoWhite(src image.Image) *image.RGBA {
	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(src.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			if c.A == 255 {
				dst.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
			} else if c.A == 0 {
				dst.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				a := float64(c.A) / 255.0
				inv := 1.0 - a
				r := uint8(math.Round(float64(c.R)*a + 255.0*inv))
				g := uint8(math.Round(float64(c.G)*a + 255.0*inv))
				b := uint8(math.Round(float64(c.B)*a + 255.0*inv))
				dst.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}

	return dst
}

// downscaleImageArea downscales src to (dstW, dstH) using box/area averaging for crisp text.
// When flattenWhite is true, alpha is composited onto a solid white background and an *image.RGBA is returned.
// When flattenWhite is false, alpha is preserved in an *image.NRGBA.
func downscaleImageArea(src image.Image, dstW, dstH int, flattenWhite bool) image.Image {
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return src
	}
	if srcW == dstW && srcH == dstH {
		if flattenWhite {
			return flattenOntoWhite(src)
		}
		return src
	}

	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)

	var (
		dstRGBA  *image.RGBA
		dstNRGBA *image.NRGBA
	)
	if flattenWhite {
		dstRGBA = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	} else {
		dstNRGBA = image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	}

	for dy := 0; dy < dstH; dy++ {
		sy0 := int(math.Floor(float64(dy) * scaleY))
		sy1 := int(math.Ceil(float64(dy+1) * scaleY))
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > srcH {
			sy1 = srcH
		}

		for dx := 0; dx < dstW; dx++ {
			sx0 := int(math.Floor(float64(dx) * scaleX))
			sx1 := int(math.Ceil(float64(dx+1) * scaleX))
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > srcW {
				sx1 = srcW
			}

			var sumR, sumG, sumB, sumA uint64
			var count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					c := color.NRGBAModel.Convert(src.At(bounds.Min.X+sx, bounds.Min.Y+sy)).(color.NRGBA)
					if flattenWhite {
						if c.A == 255 {
							sumR += uint64(c.R)
							sumG += uint64(c.G)
							sumB += uint64(c.B)
						} else if c.A == 0 {
							sumR += 255
							sumG += 255
							sumB += 255
						} else {
							a := float64(c.A) / 255.0
							inv := 1.0 - a
							sumR += uint64(math.Round(float64(c.R)*a + 255.0*inv))
							sumG += uint64(math.Round(float64(c.G)*a + 255.0*inv))
							sumB += uint64(math.Round(float64(c.B)*a + 255.0*inv))
						}
						count++
					} else {
						a := uint64(c.A)
						sumR += uint64(c.R) * a
						sumG += uint64(c.G) * a
						sumB += uint64(c.B) * a
						sumA += a
						count++
					}
				}
			}

			if flattenWhite {
				if count == 0 {
					dstRGBA.SetRGBA(dx, dy, color.RGBA{R: 255, G: 255, B: 255, A: 255})
				} else {
					dstRGBA.SetRGBA(dx, dy, color.RGBA{
						R: uint8((sumR + count/2) / count),
						G: uint8((sumG + count/2) / count),
						B: uint8((sumB + count/2) / count),
						A: 255,
					})
				}
			} else {
				if count == 0 || sumA == 0 {
					dstNRGBA.SetNRGBA(dx, dy, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
				} else {
					dstNRGBA.SetNRGBA(dx, dy, color.NRGBA{
						R: uint8((sumR + sumA/2) / sumA),
						G: uint8((sumG + sumA/2) / sumA),
						B: uint8((sumB + sumA/2) / sumA),
						A: uint8((sumA + count/2) / count),
					})
				}
			}
		}
	}

	if flattenWhite {
		return dstRGBA
	}
	return dstNRGBA
}

func replaceExtensionWithJPG(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".png") {
		return name[:len(name)-4] + ".jpg"
	}
	return name
}

func encodeJPEGWithLadder(img image.Image, maxBytes int64) ([]byte, error) {
	currentImg := flattenOntoWhite(img)
	var lastEncoded []byte

	for attempt := 0; attempt <= imageMaxScaleRetries; attempt++ {
		if attempt > 0 {
			bounds := currentImg.Bounds()
			nextW := int(math.Round(float64(bounds.Dx()) * imageScaleRetryFactor))
			nextH := int(math.Round(float64(bounds.Dy()) * imageScaleRetryFactor))
			if nextW < 1 {
				nextW = 1
			}
			if nextH < 1 {
				nextH = 1
			}
			if nextW == bounds.Dx() && nextH == bounds.Dy() {
				break
			}
			currentImg = downscaleImageArea(currentImg, nextW, nextH, true).(*image.RGBA)
		}

		for _, q := range imageQualityLadder {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, currentImg, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			encoded := buf.Bytes()
			lastEncoded = encoded
			if int64(len(encoded)) <= maxBytes {
				return encoded, nil
			}
		}
	}

	return lastEncoded, nil
}

// OptimizeIncomingImage downsizes and re-encodes emailed JPEG/PNG receipts to fit within
// MaxImageUploadSizeBytes while maintaining legibility and applying EXIF orientation.
// Non-image files (e.g. PDFs) are returned unchanged.
func OptimizeIncomingImage(name string, data []byte) (string, []byte, error) {
	lower := strings.ToLower(name)
	isJPEG := strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg")
	isPNG := strings.HasSuffix(lower, ".png")
	if !isJPEG && !isPNG {
		return name, data, nil
	}

	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data))
	if cfgErr != nil {
		if int64(len(data)) <= MaxImageUploadSizeBytes {
			return name, data, nil
		}
		return "", nil, fmt.Errorf("%w: failed to decode oversized image: %v", ErrInvalidIncomingAttachment, cfgErr)
	}

	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxIncomingImageDimension || cfg.Height > MaxIncomingImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > MaxIncomingImagePixels {
		return "", nil, fmt.Errorf("%w: image dimensions %dx%d exceed safe limit", ErrInvalidIncomingAttachment, cfg.Width, cfg.Height)
	}

	orientation := 1
	if isJPEG {
		orientation = parseJPEGExifOrientation(data)
	}

	orientedW, orientedH := cfg.Width, cfg.Height
	if orientation >= 5 && orientation <= 8 {
		orientedW, orientedH = cfg.Height, cfg.Width
	}

	dstW, dstH := ComputeTargetImageDimensions(orientedW, orientedH)

	// Skip re-encoding small images already within bounds and properly oriented.
	if int64(len(data)) <= ImageSkipOptimizeBytes && dstW == orientedW && dstH == orientedH && orientation == 1 {
		return name, data, nil
	}

	img, _, decErr := image.Decode(bytes.NewReader(data))
	if decErr != nil {
		if int64(len(data)) <= MaxImageUploadSizeBytes {
			return name, data, nil
		}
		return "", nil, fmt.Errorf("%w: failed to decode image: %v", ErrInvalidIncomingAttachment, decErr)
	}

	if orientation != 1 {
		img = applyExifOrientation(img, orientation)
	}

	resized := dstW != orientedW || dstH != orientedH

	if isPNG {
		working := img
		if resized {
			working = downscaleImageArea(img, dstW, dstH, false)
		}

		var pngBuf bytes.Buffer
		if err := png.Encode(&pngBuf, working); err == nil {
			pngBytes := pngBuf.Bytes()
			if int64(len(pngBytes)) <= PNGKeepMaxBytes && len(pngBytes) < len(data) && int64(len(pngBytes)) <= MaxImageUploadSizeBytes {
				return name, pngBytes, nil
			}
		}

		jpegSource := img
		if resized {
			jpegSource = downscaleImageArea(img, dstW, dstH, true)
		}
		encoded, err := encodeJPEGWithLadder(jpegSource, MaxImageUploadSizeBytes)
		if err != nil {
			return "", nil, fmt.Errorf("%w: failed to encode PNG as JPEG: %v", ErrInvalidIncomingAttachment, err)
		}
		if int64(len(encoded)) > MaxImageUploadSizeBytes {
			return "", nil, fmt.Errorf("%w: optimized image still exceeds %d bytes", ErrInvalidIncomingAttachment, MaxImageUploadSizeBytes)
		}
		return replaceExtensionWithJPG(name), encoded, nil
	}

	// JPEG path
	working := img
	if resized {
		working = downscaleImageArea(img, dstW, dstH, true)
	}
	encoded, err := encodeJPEGWithLadder(working, MaxImageUploadSizeBytes)
	if err != nil {
		return "", nil, fmt.Errorf("%w: failed to encode JPEG: %v", ErrInvalidIncomingAttachment, err)
	}

	if int64(len(data)) <= MaxImageUploadSizeBytes && orientation == 1 && len(encoded) >= len(data) {
		return name, data, nil
	}
	if int64(len(encoded)) > MaxImageUploadSizeBytes {
		return "", nil, fmt.Errorf("%w: optimized image still exceeds %d bytes", ErrInvalidIncomingAttachment, MaxImageUploadSizeBytes)
	}

	return name, encoded, nil
}
