package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	webp "github.com/mayahiro/go-webp"
	"golang.org/x/image/bmp"
)

const maxImagePixels = 25_000_000

var (
	errInvalidImage     = errors.New("invalid, oversized or unsupported image for conversion")
	errImageOutputLimit = errors.New("converted image exceeds size limit")
	// Keep Go work independent from the slower HEIF worker queue.
	nativeImageSlots = make(chan struct{}, 2)
)

func imageCodec(body []byte) string {
	if mime := detectHEIF(body); mime != "" {
		return strings.TrimPrefix(mime, "image/")
	}
	switch http.DetectContentType(body) {
	case "image/jpeg":
		return "jpeg"
	case "image/png":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/bmp":
		return "bmp"
	}
	return ""
}

func (cache *parameterMediaCache) transcodeImage(ctx context.Context, key, original string, body []byte, target string, acceptedFormats []string) (string, error) {
	source := imageCodec(body)
	if source == "" {
		return "", errInvalidImage
	}
	if slices.Contains(acceptedFormats, "image/"+source) {
		// Keep accepted URLs and inline data intact, even for animations.
		// Correct a misleading data URI label without re-encoding the pixels.
		if _, err := imageInputBounds(body, source, nil); err != nil {
			return "", err
		}
		if strings.HasPrefix(original, "data:") && !strings.HasPrefix(original, "data:image/"+source+";") {
			_, payload, _ := strings.Cut(original, ",")
			original = "data:image/" + source + ";base64," + payload
		}
		cache.data[key] = original
		return original, nil
	}
	remaining := parameterMediaMaxBytes - cache.convertedBytes
	if cache.transcodes >= 16 || remaining <= 0 {
		return "", errors.New("image conversion limit exceeded")
	}
	cache.transcodes++
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out []byte
	var err error
	if source == "heic" || source == "heif" || target == "heic" || target == "heif" {
		out, err = imageHEIFPool().convert(ctx, body, target, remaining)
	} else {
		out, err = convertNativeImage(ctx, body, source, target, remaining)
	}
	if ctx.Err() != nil {
		return "", errors.New("image conversion cancelled or timed out")
	}
	if err != nil {
		return "", err
	}
	if int64(len(out)) > remaining {
		return "", errImageOutputLimit
	}
	if imageCodec(out) != target {
		return "", errors.New("unexpected converted image format")
	}
	cache.convertedBytes += int64(len(out))
	data := "data:image/" + target + ";base64," + base64.StdEncoding.EncodeToString(out)
	cache.data[key] = data
	return data, nil
}

func convertNativeImage(ctx context.Context, body []byte, source, target string, remaining int64) ([]byte, error) {
	select {
	case nativeImageSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// A codec may be CPU-bound between reads. On cancellation, release the
	// caller immediately but keep the slot occupied until the codec exits.
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		defer func() {
			if recover() != nil {
				out, err = nil, errInvalidImage
			}
			<-nativeImageSlots
			close(done)
		}()
		var img image.Image
		var animated bool
		img, animated, err = decodeFirstImage(body, source)
		if err != nil {
			err = errInvalidImage
			return
		}
		if source == target && !animated {
			out = body
			return
		}
		if ctx.Err() != nil {
			return
		}
		img = orientImage(img, body, source)
		out, err = encodeNativeImage(ctx, img, target, remaining)
	}()
	select {
	case <-done:
		return out, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// tail is nil for complete images. For a URL probe it continues immediately
// after header and is bounded by the request's remaining download budget.
func imageInputBounds(header []byte, source string, tail io.Reader) (image.Rectangle, error) {
	var width, height int
	if source == "heic" || source == "heif" {
		// The HEIF parser needs a complete meta box. Grow the prefix only
		// when that box has not been found yet.
		data := bytes.NewBuffer(header)
		for {
			var ok bool
			width, height, ok = parseHEIFDimensions(data.Bytes())
			if ok || tail == nil {
				break
			}
			n, err := data.ReadFrom(io.LimitReader(tail, int64(data.Len())))
			if err != nil || n == 0 {
				return image.Rectangle{}, errInvalidImage
			}
		}
	} else {
		var input io.Reader = bytes.NewReader(header)
		if tail != nil {
			input = io.MultiReader(input, tail)
		}
		config, format, err := image.DecodeConfig(input)
		if err != nil || format != source {
			return image.Rectangle{}, errInvalidImage
		}
		width, height = config.Width, config.Height
	}
	if width <= 0 || height <= 0 || width > maxImagePixels/height {
		return image.Rectangle{}, errInvalidImage
	}
	return image.Rect(0, 0, width, height), nil
}

func decodeFirstImage(body []byte, source string) (image.Image, bool, error) {
	canvas, err := imageInputBounds(body, source, nil)
	if err != nil {
		return nil, false, err
	}
	reader := bytes.NewReader(body)
	switch source {
	case "webp":
		return decodeWebPFrame(body, canvas)
	case "png":
		return decodePNGFrame(body, canvas)
	case "gif":
		frame, err := gif.Decode(reader)
		if err != nil {
			return nil, false, err
		}
		// gif.Decode leaves a bytes.Reader immediately after the first frame.
		animated := reader.Len() != 1 || body[len(body)-1] != ';'
		if frame.Bounds() == canvas {
			return frame, animated, nil
		}
		img := image.NewNRGBA(canvas)
		draw.Draw(img, frame.Bounds(), frame, frame.Bounds().Min, draw.Src)
		return img, animated, nil
	default:
		img, _, err := image.Decode(reader)
		return img, false, err
	}
}

type imageOutput struct {
	ctx   context.Context
	buf   bytes.Buffer
	limit int64
}

func (out *imageOutput) Write(p []byte) (int, error) {
	if err := out.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(out.buf.Len()+len(p)) > out.limit {
		return 0, errImageOutputLimit
	}
	return out.buf.Write(p)
}

func encodeNativeImage(ctx context.Context, img image.Image, target string, remaining int64) ([]byte, error) {
	bounds := img.Bounds()
	opaque, ok := img.(interface{ Opaque() bool })
	if (target == "jpeg" || target == "bmp") && (!ok || !opaque.Opaque()) {
		flat := image.NewRGBA(bounds)
		draw.Draw(flat, bounds, image.White, image.Point{}, draw.Src)
		draw.Draw(flat, bounds, img, bounds.Min, draw.Over)
		img = flat
	}
	out := &imageOutput{ctx: ctx, limit: remaining}
	var err error
	switch target {
	case "jpeg":
		err = jpeg.Encode(out, img, &jpeg.Options{Quality: 90})
	case "png":
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		err = encoder.Encode(out, img)
	case "gif":
		if _, paletted := img.(*image.Paletted); !paletted && (!ok || !opaque.Opaque()) {
			colors := append(color.Palette(nil), palette.Plan9...)
			colors[1] = color.Transparent
			paletted := image.NewPaletted(bounds, colors)
			draw.FloydSteinberg.Draw(paletted, bounds, img, bounds.Min)
			img = paletted
		}
		err = gif.Encode(out, img, nil)
	case "bmp":
		err = bmp.Encode(out, img)
	case "webp":
		err = webp.EncodeContext(ctx, out, img, &webp.Options{Compression: webp.CompressionLossy, Quality: 90, Mode: webp.ModeFast})
	default:
		return nil, errInvalidImage
	}
	if errors.Is(err, errImageOutputLimit) {
		return nil, err
	}
	if err != nil {
		return nil, errInvalidImage
	}
	return out.buf.Bytes(), nil
}
