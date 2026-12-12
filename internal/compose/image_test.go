package compose

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"testing"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, 0, color.RGBA{R: 200, G: uint8(x), B: 30, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// chunk builds a PNG chunk with its checksum.
func chunk(kind string, data []byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint32(len(data)))
	body := append([]byte(kind), data...)
	b.Write(body)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(body))
	return b.Bytes()
}

// insertBefore puts a chunk before the last chunk (IEND) of a PNG.
func insertBeforeEnd(raw, c []byte) []byte {
	end := len(raw) - 12
	return append(append(append([]byte{}, raw[:end]...), c...), raw[end:]...)
}

func TestCleanImageKeepsAGoodPNG(t *testing.T) {
	out, err := CleanImage(pngOf(t, 120, 40))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 120 || img.Bounds().Dy() != 40 {
		t.Fatalf("result: %v %v", img, err)
	}
	if r, _, _, _ := img.At(5, 0).RGBA(); r>>8 != 200 {
		t.Errorf("pixel lost: %d", r>>8)
	}
}

func TestCleanImageRefusesWhatIsNotAPNG(t *testing.T) {
	for name, raw := range map[string][]byte{
		"svg":        []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"svg in xml": []byte(`<?xml version="1.0"?><svg onload="x()"/>`),
		"html":       []byte(`<html><script>x()</script></html>`),
		"jpeg":       {0xff, 0xd8, 0xff, 0xe0, 0, 0},
		"gif":        []byte("GIF89a......"),
		"empty":      nil,
		"signature":  pngSignature,
	} {
		if _, err := CleanImage(raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := CleanImage([]byte(`<svg/>`)); !errors.Is(err, ErrNotPNG) {
		t.Errorf("svg: %v", err)
	}
	if _, err := CleanImage(append([]byte("<svg/>"), pngOf(t, 4, 4)...)); !errors.Is(err, ErrNotPNG) {
		t.Errorf("polyglot with a PNG after: %v", err)
	}
}

func TestCleanImageBounds(t *testing.T) {
	if _, err := CleanImage(pngOf(t, MaxImageSide, 1)); err != nil {
		t.Errorf("4000 wide: %v", err)
	}
	if _, err := CleanImage(pngOf(t, 1, MaxImageSide)); err != nil {
		t.Errorf("4000 high: %v", err)
	}
	if _, err := CleanImage(pngOf(t, MaxImageSide+1, 1)); !errors.Is(err, ErrImageTooBig) {
		t.Errorf("4001 wide: %v", err)
	}
	if _, err := CleanImage(pngOf(t, 1, MaxImageSide+1)); !errors.Is(err, ErrImageTooBig) {
		t.Errorf("4001 high: %v", err)
	}
	// A header that announces 60 000 by 60 000: refused from the header, before any decoding (the data is a few bytes).
	raw := pngOf(t, 2, 2)
	ihdr := make([]byte, 13)
	copy(ihdr, raw[16:29])
	binary.BigEndian.PutUint32(ihdr[0:], 60000)
	binary.BigEndian.PutUint32(ihdr[4:], 60000)
	forged := append(append(append([]byte{}, pngSignature...), chunk("IHDR", ihdr)...), raw[33:]...)
	if _, err := CleanImage(forged); !errors.Is(err, ErrImageTooBig) {
		t.Errorf("announced giant: %v", err)
	}
	// Over 600 KiB: refused whatever it holds.
	noise := image.NewRGBA(image.Rect(0, 0, 400, 400))
	rand.New(rand.NewSource(1)).Read(noise.Pix)
	var big bytes.Buffer
	png.Encode(&big, noise)
	if big.Len() <= MaxImageBytes {
		t.Fatalf("test image too small: %d", big.Len())
	}
	if _, err := CleanImage(big.Bytes()); !errors.Is(err, ErrImageTooBig) {
		t.Errorf("over 600 KiB: %v", err)
	}
}

func TestCleanImageStripsWhatTheFileCarried(t *testing.T) {
	raw := pngOf(t, 30, 10)
	trapped := insertBeforeEnd(raw, chunk("tEXt", []byte("Comment\x00<script>alert(1)</script>")))
	trapped = insertBeforeEnd(trapped, chunk("zTXt", []byte("k\x00\x00xx")))
	trapped = append(trapped, []byte("<svg onload=alert(1)>tail after IEND")...)
	if !bytes.Contains(trapped, []byte("<script>")) {
		t.Fatal("trap not set")
	}
	out, err := CleanImage(trapped)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"<script>", "tEXt", "zTXt", "<svg", "tail after"} {
		if bytes.Contains(out, []byte(s)) {
			t.Errorf("%q survived", s)
		}
	}
	if !bytes.HasSuffix(out, []byte("IEND\xaeB`\x82")) {
		t.Error("data after the end")
	}
	// A file whose pixels are cut or whose checksum is wrong is refused, not repaired.
	if _, err := CleanImage(raw[:len(raw)-20]); !errors.Is(err, ErrImageInvalid) {
		t.Errorf("cut: %v", err)
	}
	broken := append([]byte{}, raw...)
	broken[len(raw)/2] ^= 0xff
	if _, err := CleanImage(broken); err == nil {
		t.Error("damaged file accepted")
	}
}

// The pixels in all are bounded, from the header, whatever each side is.
func TestImageTotalPixelsAreBounded(t *testing.T) {
	if _, err := CleanImage(pngOf(t, 2001, 2000)); !errors.Is(err, ErrImageTooBig) {
		t.Errorf("4 002 000 pixels: %v", err)
	}
	if _, err := CleanImage(pngOf(t, 2000, 2000)); err != nil {
		t.Errorf("4 000 000 pixels: %v", err)
	}
}
