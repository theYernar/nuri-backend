package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"net/http"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"

	"github.com/theYernar/nuri-backend/internal/domain"
)

const (
	MaxImageDimension = 10000
	MaxImagePixels    = 40_000_000

	MomentFullMaxPx  = 1600
	MomentThumbMaxPx = 600
	AvatarSizePx     = 512

	JPEGQualityFull  = 82
	JPEGQualityThumb = 80
)

type ProcessedMomentImage struct {
	FullJPEG  []byte
	ThumbJPEG []byte
	Width     int
	Height    int
}

type ProcessedAvatar struct {
	JPEG []byte
}

func DetectImageContentType(data []byte) (string, error) {
	if len(data) == 0 {
		return "", domain.ErrUnsupportedMedia
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
		return ct, nil
	default:
		return "", domain.ErrUnsupportedMedia
	}
}

func decodeAndSanitize(data []byte) (image.Image, error) {
	if _, err := DetectImageContentType(data); err != nil {
		return nil, err
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, domain.ErrUnsupportedMedia
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return nil, domain.NewValidationError("image dimensions exceed allowed limits")
	}

	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, domain.ErrUnsupportedMedia
	}
	return flattenAlpha(img, color.White), nil
}

// flattenAlpha composites images with transparency onto an opaque background before JPEG encoding.
func flattenAlpha(src image.Image, bg color.Color) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

func encodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	// Standard JPEG encoder emits only JFIF/raw JPEG with zero EXIF/GPS metadata.
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

func fitWithin(img image.Image, maxPx int) image.Image {
	b := img.Bounds()
	if b.Dx() <= maxPx && b.Dy() <= maxPx {
		return img
	}
	return imaging.Fit(img, maxPx, maxPx, imaging.Lanczos)
}

func ProcessMomentImage(data []byte) (*ProcessedMomentImage, error) {
	img, err := decodeAndSanitize(data)
	if err != nil {
		return nil, err
	}

	fullImg := fitWithin(img, MomentFullMaxPx)
	thumbImg := fitWithin(fullImg, MomentThumbMaxPx)

	fullBytes, err := encodeJPEG(fullImg, JPEGQualityFull)
	if err != nil {
		return nil, err
	}
	thumbBytes, err := encodeJPEG(thumbImg, JPEGQualityThumb)
	if err != nil {
		return nil, err
	}

	b := fullImg.Bounds()
	return &ProcessedMomentImage{
		FullJPEG:  fullBytes,
		ThumbJPEG: thumbBytes,
		Width:     b.Dx(),
		Height:    b.Dy(),
	}, nil
}

func ProcessAvatarImage(data []byte) (*ProcessedAvatar, error) {
	img, err := decodeAndSanitize(data)
	if err != nil {
		return nil, err
	}
	cropped := imaging.Fill(img, AvatarSizePx, AvatarSizePx, imaging.Center, imaging.Lanczos)
	out, err := encodeJPEG(cropped, JPEGQualityFull)
	if err != nil {
		return nil, err
	}
	return &ProcessedAvatar{JPEG: out}, nil
}
