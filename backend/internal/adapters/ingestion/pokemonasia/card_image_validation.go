package pokemonasia

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path"
	"strings"

	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	_ "golang.org/x/image/webp"
)

func validateCardImage(body []byte, rawURL string) error {
	invalid := func(message string) error {
		return &objectstore.ImageError{Message: message, Permanent: true, State: "invalid"}
	}
	if address, err := url.Parse(rawURL); err == nil {
		name := strings.ToLower(path.Base(address.Path))
		for _, marker := range []string{"noimage", "no_image", "no-image", "placeholder", "coming-soon"} {
			if strings.Contains(name, marker) {
				return invalid("source image is a placeholder")
			}
		}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 25000000/config.Height {
		return invalid("source image cannot be decoded within the pixel limit")
	}
	decoded, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return invalid("source image cannot be decoded")
	}
	bounds := decoded.Bounds()
	firstR, firstG, firstB, firstA := decoded.At(bounds.Min.X, bounds.Min.Y).RGBA()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := decoded.At(x, y).RGBA()
			if (a != 0 || firstA != 0) && (r != firstR || g != firstG || b != firstB || a != firstA) {
				return nil
			}
		}
	}
	return invalid("source image is blank or transparent")
}
