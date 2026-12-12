package compose

import (
	"bytes"
	"errors"
	"image/png"
	"sync"
)

// decoding is held by one image at a time: the memory of a decode does not add up with the requests that come together.
var decoding sync.Mutex

// Bounds of an image.
const (
	MaxImageSide = 4000
	// MaxImagePixels bounds width times height: a decoded image takes up to eight bytes a pixel, whatever the size of the file.
	MaxImagePixels = 4_000_000
	MaxImageBytes  = 600 * 1024
)

// Faults of CleanImage, to be told to the person as they are.
var (
	ErrNotPNG       = errors.New("not a PNG image")
	ErrImageTooBig  = errors.New("image too big")
	ErrImageInvalid = errors.New("image cannot be read")
)

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// CleanImage takes the PNG a screen sends and returns the PNG that is kept: checked by its signature and its size, its dimensions read
// from the header before anything is decoded (4 000 by 4 000 at most, and 4 million pixels in all), decoded in full, then encoded again from the pixels, so that
// whatever else the file held (text chunks, data after the end, a second file) is gone. Another format, SVG included, is refused:
// nothing is ever interpreted as markup. A result over MaxImageBytes is refused too.
func CleanImage(raw []byte) ([]byte, error) {
	if len(raw) > MaxImageBytes {
		return nil, ErrImageTooBig
	}
	if !bytes.HasPrefix(raw, pngSignature) {
		return nil, ErrNotPNG
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrImageInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImageSide || cfg.Height > MaxImageSide {
		return nil, ErrImageTooBig
	}
	if cfg.Width*cfg.Height > MaxImagePixels {
		return nil, ErrImageTooBig
	}
	decoding.Lock()
	defer decoding.Unlock()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrImageInvalid
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, ErrImageInvalid
	}
	if out.Len() > MaxImageBytes {
		return nil, ErrImageTooBig
	}
	return out.Bytes(), nil
}
