package common

import (
	"bytes"
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// NewOutboundJSONBody wraps the already-marshaled upstream request body into a
// BodyStorage. When disk cache is enabled and the payload exceeds the configured
// threshold, the data is written to a temp file and the original []byte can be
// GC'd, significantly reducing the heap residency while waiting for the
// upstream provider to respond (the dominant cost for large base64 payloads).
//
// In memory mode the underlying memoryStorage reuses the same backing array,
// so this is equivalent to bytes.NewReader(data) in terms of memory usage.
//
// The caller MUST invoke closer.Close() once the upstream call has finished
// (typically via defer) to release the disk file / memory accounting.
//
// The returned body exposes its size and replay capability without exposing
// io.Closer. Request construction uses that metadata to populate ContentLength
// and GetBody, while the caller retains ownership of the underlying storage
// through the separately returned closer.
func NewOutboundJSONBody(data []byte) (body common.ReplayableBody, closer io.Closer, err error) {
	storage, err := common.CreateBodyStorage(data)
	if err != nil {
		return nil, nil, err
	}
	return common.NewReplayableBodyReader(storage), storage, nil
}

// OutboundBodyPart is either immutable literal text or the half-open byte
// range [Start, End) in an immutable request body. Ranges refer to the
// original storage, even when parts are duplicated or ordered differently.
type OutboundBodyPart struct {
	Start, End int64
	Text       string
}

type segmentedOutboundBody struct {
	io.Reader
	source common.BodyStorage
	parts  []OutboundBodyPart
	size   int64
}

// NewSegmentedOutboundBody prepares a validated wire representation for
// transport. The caller owns source and must keep it open and immutable until
// all channel attempts and replays have finished. The returned closer owns
// only the primary cursor. Each NewReader owns its own cursor.
//
// This is byte assembly only. Protocol conversion, capability checks, billing
// validation and any signing must cover the actual outbound representation.
func NewSegmentedOutboundBody(source common.BodyStorage, parts []OutboundBodyPart) (common.ReplayableBody, io.Closer, error) {
	if source == nil {
		return nil, nil, errors.New("missing body storage")
	}
	var size int64
	limit := source.Size()
	for _, p := range parts {
		if p.Start < 0 || p.End < p.Start || p.End > limit || (p.Text != "" && (p.Start != 0 || p.End != 0)) {
			return nil, nil, errors.New("invalid outbound body part")
		}
		n := p.End - p.Start
		if p.Text != "" {
			n = int64(len(p.Text))
		}
		if n > math.MaxInt64-size {
			return nil, nil, errors.New("outbound body size overflow")
		}
		size += n
	}
	b := &segmentedOutboundBody{source: source, parts: slices.Clone(parts), size: size}
	primary, err := b.NewReader()
	if err != nil {
		return nil, nil, err
	}
	b.Reader = primary
	return b, primary, nil
}

func (b *segmentedOutboundBody) Size() int64 { return b.size }

func (b *segmentedOutboundBody) NewReader() (io.ReadCloser, error) {
	var src io.ReaderAt
	var handle io.Closer
	if b.source.IsDisk() {
		r, err := b.source.NewReader()
		if err != nil {
			return nil, err
		}
		at, ok := r.(io.ReaderAt)
		if !ok {
			_ = r.Close()
			return nil, errors.New("body storage cannot read ranges")
		}
		src, handle = at, r
	} else {
		data, err := b.source.Bytes()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != b.source.Size() {
			return nil, io.ErrUnexpectedEOF
		}
		src = bytes.NewReader(data)
	}
	readers := make([]io.Reader, 0, len(b.parts))
	for _, part := range b.parts {
		if part.Text != "" {
			readers = append(readers, strings.NewReader(part.Text))
		} else if part.Start != part.End {
			readers = append(readers, io.NewSectionReader(outboundSource{src}, part.Start, part.End-part.Start))
		}
	}
	body := io.MultiReader(readers...)
	if handle == nil {
		return io.NopCloser(body), nil
	}
	return struct {
		io.Reader
		io.Closer
	}{body, handle}, nil
}

// MultiReader treats EOF as the end of a part. A short read inside an
// advertised source range is a transport error, not a valid boundary.
type outboundSource struct{ io.ReaderAt }

func (s outboundSource) ReadAt(p []byte, off int64) (int, error) {
	n, err := s.ReaderAt.ReadAt(p, off)
	if n < len(p) && (err == nil || err == io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
