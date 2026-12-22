package service

import (
	"bytes"
	"encoding/binary"
	"image"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// Transcoding drops metadata. Apply the EXIF display orientation first.
func orientImage(img image.Image, body []byte, format string) image.Image {
	orientation := exifOrientation(imageEXIF(body, format))
	if orientation < 2 || orientation > 8 {
		return img
	}
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	transforms := [9]f64.Aff3{
		2: {-1, 0, w, 0, 1, 0},
		3: {-1, 0, w, 0, -1, h},
		4: {1, 0, 0, 0, -1, h},
		5: {0, 1, 0, 1, 0, 0},
		6: {0, -1, h, 1, 0, 0},
		7: {0, -1, h, -1, 0, w},
		8: {0, 1, 0, -1, 0, w},
	}
	if orientation >= 5 {
		bounds = image.Rect(0, 0, bounds.Dy(), bounds.Dx())
	}
	dst := image.NewNRGBA(bounds)
	draw.NearestNeighbor.Transform(dst, transforms[orientation], img, img.Bounds(), draw.Src, nil)
	return dst
}

func imageEXIF(body []byte, format string) []byte {
	switch format {
	case "jpeg":
		for rest := body[2:]; len(rest) >= 4 && rest[0] == 0xff; {
			if rest[1] == 0xda || rest[1] == 0xd9 {
				break
			}
			size := int(binary.BigEndian.Uint16(rest[2:]))
			if size < 2 || size > len(rest)-2 {
				break
			}
			if rest[1] == 0xe1 && bytes.HasPrefix(rest[4:2+size], []byte("Exif\x00\x00")) {
				return rest[4 : 2+size]
			}
			rest = rest[2+size:]
		}
	case "png":
		for rest := body[8:]; len(rest) >= 12; {
			n := int(binary.BigEndian.Uint32(rest))
			if n < 0 || n > len(rest)-12 {
				break
			}
			if string(rest[4:8]) == "eXIf" {
				return rest[8 : 8+n]
			}
			rest = rest[12+n:]
		}
	case "webp":
		_, exif := webpChunk(body[12:], "EXIF")
		return exif
	}
	return nil
}

// Only the orientation SHORT in the first TIFF directory is relevant.
func exifOrientation(exif []byte) uint16 {
	data := bytes.TrimPrefix(exif, []byte("Exif\x00\x00"))
	if len(data) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0
	}
	offset := order.Uint32(data[4:])
	if uint64(offset) > uint64(len(data)-2) {
		return 0
	}
	count := order.Uint16(data[offset:])
	entries := data[offset+2:]
	for range count {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x112 && order.Uint16(entries[2:]) == 3 && order.Uint32(entries[4:]) == 1 {
			return order.Uint16(entries[8:])
		}
		entries = entries[12:]
	}
	return 0
}
