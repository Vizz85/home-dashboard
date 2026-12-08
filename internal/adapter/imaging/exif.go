package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// exifInfo is the little the slideshow needs from a photo's EXIF data.
type exifInfo struct {
	Orientation int       // 1–8, 1 = upright; 0 = unknown
	Taken       time.Time // DateTimeOriginal in local time of the camera, zero if missing
}

// readExif scans the JPEG markers for the APP1 "Exif" segment and reads the
// orientation (IFD0, tag 0x0112) and DateTimeOriginal (Exif IFD, 0x9003).
// Missing or broken EXIF data is not an error: the photo is used as it is.
func readExif(jpeg []byte, loc *time.Location) exifInfo {
	r := bytes.NewReader(jpeg)
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return exifInfo{}
	}
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil || hdr[0] != 0xFF {
			return exifInfo{}
		}
		marker := hdr[1]
		size := int(binary.BigEndian.Uint16(hdr[2:])) - 2
		if marker == 0xDA || marker == 0xD9 || size < 0 { // start of scan: no EXIF before the image data
			return exifInfo{}
		}
		seg := make([]byte, size)
		if _, err := io.ReadFull(r, seg); err != nil {
			return exifInfo{}
		}
		if marker == 0xE1 && len(seg) > 6 && string(seg[:6]) == "Exif\x00\x00" {
			info, _ := parseTIFF(seg[6:], loc)
			return info
		}
	}
}

func parseTIFF(b []byte, loc *time.Location) (exifInfo, error) {
	var info exifInfo
	if len(b) < 8 {
		return info, errors.New("short tiff header")
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return info, errors.New("bad byte order")
	}
	ifd0 := int(bo.Uint32(b[4:8]))
	exifIFD := 0
	walk := func(off int, visit func(tag uint16, typ uint16, count uint32, value []byte)) error {
		if off < 8 || off+2 > len(b) {
			return errors.New("bad ifd offset")
		}
		n := int(bo.Uint16(b[off:]))
		for i := 0; i < n; i++ {
			e := off + 2 + i*12
			if e+12 > len(b) {
				return errors.New("short ifd")
			}
			visit(bo.Uint16(b[e:]), bo.Uint16(b[e+2:]), bo.Uint32(b[e+4:]), b[e+8:e+12])
		}
		return nil
	}
	err := walk(ifd0, func(tag, typ uint16, _ uint32, v []byte) {
		switch tag {
		case 0x0112: // Orientation, SHORT
			if typ == 3 {
				info.Orientation = int(bo.Uint16(v))
			}
		case 0x8769: // Exif IFD pointer, LONG
			exifIFD = int(bo.Uint32(v))
		}
	})
	if err != nil {
		return info, err
	}
	if exifIFD == 0 {
		return info, nil
	}
	err = walk(exifIFD, func(tag, typ uint16, count uint32, v []byte) {
		if tag != 0x9003 || typ != 2 || count < 19 { // DateTimeOriginal, ASCII "YYYY:MM:DD HH:MM:SS\0"
			return
		}
		off := int(bo.Uint32(v))
		if off+19 > len(b) {
			return
		}
		if t, err := time.ParseInLocation("2006:01:02 15:04:05", string(b[off:off+19]), loc); err == nil {
			info.Taken = t
		}
	})
	if info.Orientation < 1 || info.Orientation > 8 {
		info.Orientation = 0
	}
	return info, err
}
