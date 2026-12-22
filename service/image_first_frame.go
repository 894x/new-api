package service

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
	"io"

	"golang.org/x/image/webp"
)

// The first ANMF carries an independent VP8/VP8L bitstream, optionally
// preceded by ALPH. Wrap only that frame for the static Go WebP decoder.
func decodeWebPFrame(body []byte, canvas image.Rectangle) (image.Image, bool, error) {
	end := uint64(binary.LittleEndian.Uint32(body[4:8])) + 8
	if end > uint64(len(body)) || end < 12 {
		return nil, false, errInvalidImage
	}
	animated := len(body) >= 30 && string(body[12:16]) == "VP8X" && body[20]&2 != 0
	frame := canvas
	chunks := body[12:end]
	var frameSize []byte
	if animated {
		_, data := webpChunk(chunks, "ANMF")
		if len(data) < 16 {
			return nil, false, errInvalidImage
		}
		x, y := 2*webpUint24(data), 2*webpUint24(data[3:])
		frame = image.Rect(0, 0, 1+webpUint24(data[6:]), 1+webpUint24(data[9:])).Add(image.Pt(x, y))
		if !frame.In(canvas) {
			return nil, false, errInvalidImage
		}
		frameSize = data[6:12]
		chunks = data[16:]
	}
	// Validate the actual bitstream dimensions separately from the VP8X
	// canvas so a small declared canvas cannot mask an oversized frame.
	compressed, _ := webpChunk(chunks, "VP8 ", "VP8L")
	if compressed == nil {
		return nil, false, errInvalidImage
	}
	header := []byte("RIFF\x00\x00\x00\x00WEBP")
	binary.LittleEndian.PutUint32(header[4:], uint32(4+len(compressed)))
	config, err := webp.DecodeConfig(io.MultiReader(bytes.NewReader(header), bytes.NewReader(compressed)))
	if err != nil || config.Width != frame.Dx() || config.Height != frame.Dy() {
		return nil, false, errInvalidImage
	}
	var reader io.Reader = bytes.NewReader(body)
	if animated {
		if string(chunks[:4]) == "ALPH" {
			// ANMF and VP8X store the same pair of 24-bit dimensions.
			header = append(header, "VP8X\x0a\x00\x00\x00\x10\x00\x00\x00"...)
			header = append(header, frameSize...)
		}
		binary.LittleEndian.PutUint32(header[4:], uint32(len(header)-8+len(chunks)))
		reader = io.MultiReader(bytes.NewReader(header), bytes.NewReader(chunks))
	}
	img, err := webp.Decode(reader)
	if err != nil || frame == canvas {
		return img, animated, err
	}
	dst := image.NewNRGBA(canvas)
	draw.Draw(dst, frame, img, image.Point{}, draw.Src)
	return dst, true, nil
}

// Return a complete RIFF chunk and its payload without the padding byte.
func webpChunk(chunks []byte, names ...string) ([]byte, []byte) {
	for len(chunks) >= 8 {
		size := int(binary.LittleEndian.Uint32(chunks[4:8]))
		if size < 0 || size > len(chunks)-8 {
			return nil, nil
		}
		end := min(len(chunks), 8+size+size%2)
		for _, name := range names {
			if string(chunks[:4]) == name {
				return chunks[:end], chunks[8 : 8+size]
			}
		}
		chunks = chunks[end:]
	}
	return nil, nil
}

func webpUint24(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}

// PNG's default IDAT image is usually the first frame. When APNG supplies
// a separate poster, reconstruct just the first fcTL/fdAT frame as a PNG.
func decodePNGFrame(body []byte, canvas image.Rectangle) (image.Image, bool, error) {
	var animated, poster bool
	var frame image.Rectangle
	var first bytes.Buffer
	for rest := body[8:]; len(rest) >= 12; {
		n := int(binary.BigEndian.Uint32(rest))
		if n < 0 || n > len(rest)-12 {
			return nil, false, errInvalidImage
		}
		kind := string(rest[4:8])
		chunk := rest[:12+n]
		payload := rest[8 : 8+n]
		rest = rest[12+n:]
		if !frame.Empty() && (kind == "fcTL" || kind == "IEND") {
			writePNGChunk(&first, "IEND", nil)
			img, err := png.Decode(&first)
			if err != nil || frame == canvas {
				return img, true, err
			}
			dst := image.NewNRGBA(canvas)
			draw.Draw(dst, frame, img, image.Point{}, draw.Src)
			return dst, true, nil
		}
		switch kind {
		case "acTL":
			animated = true
		case "IDAT":
			if !animated {
				img, err := png.Decode(bytes.NewReader(body))
				return img, false, err
			}
			poster = true
		case "fcTL":
			if !poster {
				img, err := png.Decode(bytes.NewReader(body))
				return img, true, err
			}
			if n != 26 || crc32.ChecksumIEEE(chunk[4:8+n]) != binary.BigEndian.Uint32(chunk[8+n:]) {
				return nil, false, errInvalidImage
			}
			w, h := binary.BigEndian.Uint32(payload[4:]), binary.BigEndian.Uint32(payload[8:])
			x, y := binary.BigEndian.Uint32(payload[12:]), binary.BigEndian.Uint32(payload[16:])
			if w == 0 || h == 0 || uint64(x)+uint64(w) > uint64(canvas.Dx()) || uint64(y)+uint64(h) > uint64(canvas.Dy()) {
				return nil, false, errInvalidImage
			}
			frame = image.Rect(0, 0, int(w), int(h)).Add(image.Pt(int(x), int(y)))
			first.Write(body[:8])
			header := bytes.Clone(body[16:29])
			copy(header, payload[4:12])
			writePNGChunk(&first, "IHDR", header)
			for prev := body[33:]; len(prev) >= 12; {
				length := int(binary.BigEndian.Uint32(prev))
				if length < 0 || length > len(prev)-12 {
					return nil, false, errInvalidImage
				}
				name := string(prev[4:8])
				if name == "IDAT" {
					break
				}
				if name == "PLTE" || name == "tRNS" {
					first.Write(prev[:12+length])
				}
				prev = prev[12+length:]
			}
		case "fdAT":
			if frame.Empty() || n < 4 || crc32.ChecksumIEEE(chunk[4:8+n]) != binary.BigEndian.Uint32(chunk[8+n:]) {
				return nil, false, errInvalidImage
			}
			writePNGChunk(&first, "IDAT", payload[4:])
		}
	}
	return nil, false, errInvalidImage
}

func writePNGChunk(buf *bytes.Buffer, kind string, payload []byte) {
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(payload)))
	buf.Write(size[:])
	start := buf.Len()
	buf.WriteString(kind)
	buf.Write(payload)
	binary.BigEndian.PutUint32(size[:], crc32.ChecksumIEEE(buf.Bytes()[start:]))
	buf.Write(size[:])
}
