package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

// sample is a w×h image: red on the left half, blue on the right, so the
// orientation can be checked after processing.
func sample(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{220, 20, 20, 255}
			if x >= w/2 {
				c = color.RGBA{20, 20, 220, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// withExif inserts an APP1 segment with orientation and DateTimeOriginal
// (little-endian TIFF) after the JPEG's SOI marker.
func withExif(t *testing.T, img image.Image, orientation uint16, taken string) []byte {
	t.Helper()
	var j bytes.Buffer
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	tiff := make([]byte, 8)
	copy(tiff, "II")
	le.PutUint16(tiff[2:], 42)
	le.PutUint32(tiff[4:], 8)
	entry := func(tag, typ uint16, count, value uint32) []byte {
		e := make([]byte, 12)
		le.PutUint16(e, tag)
		le.PutUint16(e[2:], typ)
		le.PutUint32(e[4:], count)
		le.PutUint32(e[8:], value)
		return e
	}
	// IFD0 at 8: 2 entries (12 bytes each) + count + next = 2+24+4 = 30 → Exif IFD at 38.
	ifd0 := []byte{2, 0}
	ifd0 = append(ifd0, entry(0x0112, 3, 1, uint32(orientation))...)
	ifd0 = append(ifd0, entry(0x8769, 4, 1, 38)...)
	ifd0 = append(ifd0, 0, 0, 0, 0)
	// Exif IFD at 38: 1 entry → 2+12+4 = 18 → string at 56.
	exif := []byte{1, 0}
	exif = append(exif, entry(0x9003, 2, 20, 56)...)
	exif = append(exif, 0, 0, 0, 0)
	tiff = append(append(append(tiff, ifd0...), exif...), append([]byte(taken), 0)...)

	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(app1)+2))
	seg = append(seg, app1...)
	b := j.Bytes()
	return append(append(append([]byte{}, b[:2]...), seg...), b[2:]...)
}

func TestLandscapeIsShrunk(t *testing.T) {
	p := New(Size{256, 160}, Size{64, 64}, berlin)
	res, err := p.Process(withExif(t, sample(1000, 500), 1, "2026:07:14 18:30:05"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 256 || res.Height != 128 {
		t.Errorf("display = %d×%d", res.Width, res.Height)
	}
	if !res.Taken.Equal(time.Date(2026, 7, 14, 18, 30, 5, 0, berlin)) {
		t.Errorf("taken = %v", res.Taken)
	}
	th, err := jpeg.Decode(bytes.NewReader(res.Thumb))
	if err != nil || th.Bounds().Dx() != 64 || th.Bounds().Dy() != 32 {
		t.Errorf("thumb = %v %v", th.Bounds(), err)
	}
}

func TestOrientationSixIsRotated(t *testing.T) {
	// The camera stored the photo lying on its side: 400×200, red on the
	// left. Orientation 6 means "turn 90° clockwise": red ends up on top.
	p := New(Size{256, 160}, Size{64, 64}, berlin)
	res, err := p.Process(withExif(t, sample(400, 200), 6, "2026:07:14 18:30:05"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 80 || res.Height != 160 {
		t.Fatalf("display = %d×%d, want portrait 80×160", res.Width, res.Height)
	}
	img, _ := jpeg.Decode(bytes.NewReader(res.Display))
	top := color.RGBAModel.Convert(img.At(40, 10)).(color.RGBA)
	bottom := color.RGBAModel.Convert(img.At(40, 150)).(color.RGBA)
	if top.R < 150 || bottom.B < 150 {
		t.Errorf("not rotated clockwise: top %v, bottom %v", top, bottom)
	}
}

func TestSmallPNGIsNotEnlarged(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, sample(100, 50)); err != nil {
		t.Fatal(err)
	}
	res, err := New(Size{256, 160}, Size{64, 64}, berlin).Process(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 100 || res.Height != 50 || res.Original != "png" || !res.Taken.IsZero() {
		t.Errorf("result = %+v", res)
	}
}

func TestRejectsNonImages(t *testing.T) {
	if _, err := New(Size{10, 10}, Size{5, 5}, berlin).Process([]byte("GIF89a not really")); err == nil {
		t.Error("expected an error")
	}
}

func TestOrientAllEight(t *testing.T) {
	// 2×1 image: pixel A at (0,0), B at (1,0).
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	a, b := color.RGBA{1, 0, 0, 255}, color.RGBA{2, 0, 0, 255}
	src.SetRGBA(0, 0, a)
	src.SetRGBA(1, 0, b)
	want := map[int][2]image.Point{ // where A and B end up
		1: {{0, 0}, {1, 0}}, 2: {{1, 0}, {0, 0}}, 3: {{1, 0}, {0, 0}}, 4: {{0, 0}, {1, 0}},
		5: {{0, 0}, {0, 1}}, 6: {{0, 0}, {0, 1}}, 7: {{0, 1}, {0, 0}}, 8: {{0, 1}, {0, 0}},
	}
	for o, pts := range want {
		got := orient(src, o)
		if got.RGBAAt(pts[0].X, pts[0].Y) != a || got.RGBAAt(pts[1].X, pts[1].Y) != b {
			t.Errorf("orientation %d: %v", o, got.Pix)
		}
	}
}
