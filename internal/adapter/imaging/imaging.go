// Package imaging turns an uploaded photo into the versions the system
// keeps: the display copy (fits the screen) and a small thumbnail for the
// web app. It uses only the standard library: JPEG and PNG in, JPEG out,
// EXIF orientation applied, area-averaging downscale.
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register the PNG decoder
	"time"
)

// MaxPixels refuses images that would not fit in memory on a 1 GB Pi
// (an RGBA copy of 50 MP is 200 MB).
const MaxPixels = 50_000_000

// ErrUnsupported is returned for files that are not JPEG or PNG images.
var ErrUnsupported = errors.New("unsupported image")

// Size is a bounding box.
type Size struct{ W, H int }

// Result holds the encoded versions and what was learnt about the photo.
type Result struct {
	Display   []byte
	Thumb     []byte
	Width     int // of the display version
	Height    int
	Taken     time.Time // from EXIF, zero if unknown
	Original  string    // "jpeg" or "png"
	SourceW   int
	SourceH   int
	Processed time.Duration
}

// Processor converts photos. The zero value is not usable; use New.
type Processor struct {
	Display Size
	Thumb   Size
	Quality int
	Loc     *time.Location // for EXIF dates, which have no time zone
}

// New returns a processor for a display of the given size.
func New(display, thumb Size, loc *time.Location) *Processor {
	return &Processor{Display: display, Thumb: thumb, Quality: 85, Loc: loc}
}

// Process decodes data and produces the display and thumbnail versions.
func (p *Processor) Process(data []byte) (Result, error) {
	start := time.Now()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	if format != "jpeg" && format != "png" {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupported, format)
	}
	if cfg.Width*cfg.Height > MaxPixels {
		return Result{}, fmt.Errorf("%w: %d×%d is too large", ErrUnsupported, cfg.Width, cfg.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	var ex exifInfo
	if format == "jpeg" {
		ex = readExif(data, p.Loc)
	}

	rgba := toRGBA(src)
	// Rotated photos swap width and height, so fit the box after rotation.
	box := p.Display
	if ex.Orientation >= 5 {
		box = Size{p.Display.H, p.Display.W}
	}
	disp := orient(downscale(rgba, fit(rgba.Bounds().Dx(), rgba.Bounds().Dy(), box)), ex.Orientation)
	tbox := p.Thumb
	if ex.Orientation >= 5 {
		tbox = Size{p.Thumb.H, p.Thumb.W}
	}
	thumb := orient(downscale(rgba, fit(rgba.Bounds().Dx(), rgba.Bounds().Dy(), tbox)), ex.Orientation)

	res := Result{Width: disp.Bounds().Dx(), Height: disp.Bounds().Dy(), Taken: ex.Taken, Original: format, SourceW: cfg.Width, SourceH: cfg.Height}
	if res.Display, err = encode(disp, p.Quality); err != nil {
		return Result{}, err
	}
	if res.Thumb, err = encode(thumb, 80); err != nil {
		return Result{}, err
	}
	res.Processed = time.Since(start)
	return res, nil
}

func encode(img image.Image, q int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func toRGBA(src image.Image) *image.RGBA {
	if r, ok := src.(*image.RGBA); ok && r.Bounds().Min == (image.Point{}) {
		return r
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// fit returns the largest size with the aspect ratio of w×h inside box.
// Images are never enlarged.
func fit(w, h int, box Size) Size {
	if w <= box.W && h <= box.H {
		return Size{w, h}
	}
	if w*box.H > h*box.W { // wider than the box
		return Size{box.W, max(1, h*box.W/w)}
	}
	return Size{max(1, w*box.H/h), box.H}
}

// downscale resizes by averaging every source pixel that falls into each
// destination pixel (box filter): sharp enough for photos when shrinking,
// and each source pixel is read once.
func downscale(src *image.RGBA, to Size) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if to.W == sw && to.H == sh {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, to.W, to.H))
	// Accumulate per destination row to keep memory small.
	sums := make([]uint64, to.W*4)
	counts := make([]uint64, to.W)
	colOf := make([]int, sw)
	for x := 0; x < sw; x++ {
		colOf[x] = x * to.W / sw
	}
	dy := 0
	for y := 0; y < sh; y++ {
		ty := y * to.H / sh
		if ty != dy {
			flushRow(dst, dy, sums, counts)
			dy = ty
		}
		row := src.Pix[y*src.Stride : y*src.Stride+sw*4]
		for x := 0; x < sw; x++ {
			c := colOf[x]
			p := row[x*4 : x*4+4]
			sums[c*4] += uint64(p[0])
			sums[c*4+1] += uint64(p[1])
			sums[c*4+2] += uint64(p[2])
			sums[c*4+3] += uint64(p[3])
			counts[c]++
		}
	}
	flushRow(dst, dy, sums, counts)
	return dst
}

func flushRow(dst *image.RGBA, y int, sums, counts []uint64) {
	out := dst.Pix[y*dst.Stride:]
	for x := range counts {
		n := counts[x]
		if n == 0 {
			continue
		}
		for k := 0; k < 4; k++ {
			out[x*4+k] = uint8((sums[x*4+k] + n/2) / n) //nolint:gosec // an average of 8-bit values fits in 8 bits
			sums[x*4+k] = 0
		}
		counts[x] = 0
	}
}

// orient applies an EXIF orientation so the image is upright.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // mirrored horizontally
				nx, ny = w-1-x, y
			case 3: // rotated 180°
				nx, ny = w-1-x, h-1-y
			case 4: // mirrored vertically
				nx, ny = x, h-1-y
			case 5: // mirrored along the top-left diagonal
				nx, ny = y, x
			case 6: // rotated 90° clockwise to be upright
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8: // rotated 90° counter-clockwise to be upright
				nx, ny = y, w-1-x
			default:
				nx, ny = x, y
			}
			si := y*src.Stride + x*4
			di := ny*dst.Stride + nx*4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}
