// Package profiles validates user-controlled profile settings and media.
package profiles

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"regexp"
)

const (
	MaxImageBytes  = 6 << 20
	MaxImageWidth  = 4096
	MaxImageHeight = 2048
	MaxImagePixels = 8_000_000
)

var accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func ValidAccent(accent string) bool {
	return accentPattern.MatchString(accent)
}

type Image struct {
	Data   []byte
	MIME   string
	Width  int
	Height int
}

// SanitizeBanner checks bounds before decoding and re-encodes accepted images,
// discarding metadata and untrusted trailing content. It never trusts MIME.
func SanitizeBanner(r io.Reader) (Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxImageBytes+1))
	if err != nil {
		return Image{}, err
	}
	if len(data) > MaxImageBytes {
		return Image{}, errors.New("image too large")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return Image{}, errors.New("unsupported or invalid image")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxImageWidth || cfg.Height > MaxImageHeight || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return Image{}, errors.New("image dimensions exceed limits")
	}
	decoded, decodedFormat, err := image.Decode(bytes.NewReader(data))
	if err != nil || decodedFormat != format || decoded.Bounds().Dx() != cfg.Width || decoded.Bounds().Dy() != cfg.Height {
		return Image{}, errors.New("invalid image data")
	}
	var out bytes.Buffer
	mime := "image/png"
	if format == "jpeg" {
		mime = "image/jpeg"
		err = jpeg.Encode(&out, decoded, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&out, decoded)
	}
	if err != nil {
		return Image{}, fmt.Errorf("encode image: %w", err)
	}
	if out.Len() > MaxImageBytes {
		return Image{}, errors.New("re-encoded image too large")
	}
	return Image{Data: out.Bytes(), MIME: mime, Width: cfg.Width, Height: cfg.Height}, nil
}
