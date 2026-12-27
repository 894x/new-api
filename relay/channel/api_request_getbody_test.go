package channel

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

func TestSegmentedBodyReplaysWithoutMutatingRetryInput(t *testing.T) {
	for _, disk := range []bool{false, true} {
		t.Run(fmt.Sprintf("disk=%t", disk), func(t *testing.T) {
			previous := common.GetDiskCacheConfig()
			t.Cleanup(func() { common.SetDiskCacheConfig(previous) })
			common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: disk, ThresholdMB: 0, MaxSizeMB: 32, Path: t.TempDir()})
			const img = `"data:image/png;base64,AA\/AA"`
			const vid = `"data:video/mp4;base64,QUJD"`
			const raw = `{"image":` + img + `,"video":` + vid + `,"n":0,"flag":false}`
			storage, err := common.CreateBodyStorage([]byte(raw))
			require.NoError(t, err)
			defer storage.Close()
			require.Equal(t, disk, storage.IsDisk())
			image := int64(strings.Index(raw, img))
			video := int64(strings.Index(raw, vid))
			// A caller may reuse its plan slice when trying another channel.
			parts := []relaycommon.OutboundBodyPart{
				{Text: `{"channel":"A","text":"中文","parts":[`},
				{Start: video, End: video + int64(len(vid))},
				{Text: `,{"url":`},
				{Start: image, End: image + int64(len(img))},
				{Text: `},`},
				{Start: video, End: video + int64(len(vid))},
				{Text: `],`},
				{Start: int64(strings.Index(raw, `"n":`)), End: int64(len(raw))},
			}
			body, closer, err := relaycommon.NewSegmentedOutboundBody(storage, parts)
			require.NoError(t, err)
			parts[0].Text = `{"channel":"B","text":"中文","parts":[`
			second, closeSecond, err := relaycommon.NewSegmentedOutboundBody(storage, parts)
			require.NoError(t, err)
			want := `{"channel":"A","text":"中文","parts":[` + vid + `,{"url":` + img + `},` + vid + `],"n":0,"flag":false}`
			req, err := http.NewRequest(http.MethodPost, "http://example.invalid", body)
			require.NoError(t, err)
			ApplyUpstreamBodyMetadata(req, body)
			require.NotNil(t, req.GetBody)
			assert.EqualValues(t, len(want), req.ContentLength)
			first := make([]byte, 12)
			_, err = io.ReadFull(req.Body, first)
			require.NoError(t, err)
			replay, err := req.GetBody()
			require.NoError(t, err)
			data, err := io.ReadAll(replay)
			require.NoError(t, err)
			require.NoError(t, replay.Close())
			assert.Equal(t, want, string(data))
			rest, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.NoError(t, req.Body.Close())
			assert.Equal(t, want, string(append(first, rest...)))
			require.NoError(t, closer.Close())
			forwarded, err := io.ReadAll(second)
			require.NoError(t, err)
			require.NoError(t, closeSecond.Close())
			assert.Equal(t, strings.Replace(want, `"A"`, `"B"`, 1), string(forwarded))
			original, err := storage.Bytes()
			require.NoError(t, err)
			assert.Equal(t, raw, string(original))
			require.NoError(t, storage.Close())
			_, err = req.GetBody()
			require.ErrorIs(t, err, common.ErrStorageClosed)
		})
	}
}

func TestSegmentedBodyRejectsInvalidRangesBeforeDispatch(t *testing.T) {
	storage, err := common.CreateBodyStorage([]byte("abcd"))
	require.NoError(t, err)
	defer storage.Close()
	for _, bad := range []relaycommon.OutboundBodyPart{
		{Start: -1, End: 1}, {Start: 2, End: 1}, {Start: 1, End: 5}, {Start: 1, End: 2, Text: "ambiguous"},
	} {
		body, closer, err := relaycommon.NewSegmentedOutboundBody(storage, []relaycommon.OutboundBodyPart{bad})
		require.Error(t, err)
		assert.Nil(t, body)
		assert.Nil(t, closer)
	}
}

func TestSegmentedBodySurvivesHTTP307(t *testing.T) {
	original := []byte(`{"image":"data:image/png;base64,AAAA"}`)
	storage, err := common.CreateBodyStorage(original)
	require.NoError(t, err)
	defer storage.Close()
	parts := []relaycommon.OutboundBodyPart{{Text: `{"image":{"url":`}, {Start: 9, End: int64(len(original) - 1)}, {Text: "}}"}}
	body, closer, err := relaycommon.NewSegmentedOutboundBody(storage, parts)
	require.NoError(t, err)
	defer closer.Close()
	const expected = `{"image":{"url":"data:image/png;base64,AAAA"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.ContentLength != int64(len(expected)) || string(data) != expected {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/first" {
			w.Header().Set("Location", "/second")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	req, err := http.NewRequest(http.MethodPost, server.URL+"/first", body)
	require.NoError(t, err)
	ApplyUpstreamBodyMetadata(req, body)
	response, err := server.Client().Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "/second", response.Request.URL.Path)
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, expected, string(data))
}

func TestApplyUpstreamBodyMetadataSetsReplayableMetadata(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"model":"test-model","messages":[{"role":"user","content":"hi"}]}`)

	body, closer, err := relaycommon.NewOutboundJSONBody(payload)
	require.NoError(t, err)
	defer closer.Close()

	// NewRequest hides the body's dynamic type behind req.Body, so metadata
	// extraction must use the original body passed to NewRequest.
	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", body)
	require.NoError(t, err)
	assert.Nil(t, req.GetBody)
	assert.Zero(t, req.ContentLength)
	_, requestBodyIsReplayable := req.Body.(common.ReplayableBody)
	assert.False(t, requestBodyIsReplayable)

	ApplyUpstreamBodyMetadata(req, req.Body)
	assert.Nil(t, req.GetBody)
	assert.Zero(t, req.ContentLength)

	ApplyUpstreamBodyMetadata(req, body)

	assert.EqualValues(t, len(payload), req.ContentLength)
	require.NotNil(t, req.GetBody)

	// Drain the primary body as the transport does on the first attempt, then
	// make sure GetBody can replay the complete payload repeatedly.
	sent, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, payload, sent)

	for i := range 2 {
		rc, err := req.GetBody()
		require.NoError(t, err)
		replay, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		assert.Equal(t, payload, replay, "replay %d must equal the original payload", i+1)
	}
}

func TestApplyUpstreamBodyMetadataHidesRawBodyStorageCloser(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"model":"test-model","input":"raw storage"}`)
	storage, err := common.CreateBodyStorage(payload)
	require.NoError(t, err)
	defer storage.Close()

	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", storage)
	require.NoError(t, err)
	_, exposesStorageBeforeApply := req.Body.(common.BodyStorage)
	require.True(t, exposesStorageBeforeApply)

	ApplyUpstreamBodyMetadata(req, storage)

	_, exposesStorageAfterApply := req.Body.(common.BodyStorage)
	assert.False(t, exposesStorageAfterApply)
	assert.EqualValues(t, len(payload), req.ContentLength)
	require.NotNil(t, req.GetBody)

	sent, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, payload, sent)
	require.NoError(t, req.Body.Close())

	replayBody, err := req.GetBody()
	require.NoError(t, err, "closing the HTTP request body must not close the shared storage")
	replay, err := io.ReadAll(replayBody)
	require.NoError(t, err)
	require.NoError(t, replayBody.Close())
	assert.Equal(t, payload, replay)
}

func TestApplyUpstreamBodyMetadataKeepsNativeMetadataForNonReplayableBody(t *testing.T) {
	tests := []struct {
		name string
		body func() io.Reader
	}{
		{name: "bytes reader", body: func() io.Reader { return bytes.NewReader([]byte("original")) }},
		{name: "bytes buffer", body: func() io.Reader { return bytes.NewBufferString("original") }},
		{name: "strings reader", body: func() io.Reader { return strings.NewReader("original") }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			body := test.body()
			req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", body)
			require.NoError(t, err)
			require.NotNil(t, req.GetBody, "net/http must derive GetBody for the concrete reader")

			ApplyUpstreamBodyMetadata(req, body)

			rc, err := req.GetBody()
			require.NoError(t, err)
			got, err := io.ReadAll(rc)
			require.NoError(t, err)
			require.NoError(t, rc.Close())
			assert.Equal(t, "original", string(got), "an already correct GetBody must not be overwritten")
			assert.EqualValues(t, len("original"), req.ContentLength, "native content length must not be overwritten")
		})
	}
}

func TestApplyUpstreamBodyMetadataKeepsExistingGetBody(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"model":"test-model"}`)
	body, closer, err := relaycommon.NewOutboundJSONBody(payload)
	require.NoError(t, err)
	defer closer.Close()

	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", body)
	require.NoError(t, err)
	req.ContentLength = 99
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("existing"))), nil
	}

	ApplyUpstreamBodyMetadata(req, body)

	assert.EqualValues(t, len(payload), req.ContentLength)
	rc, err := req.GetBody()
	require.NoError(t, err)
	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.NoError(t, rc.Close())
	assert.Equal(t, "existing", string(got))
}

func TestApplyUpstreamBodyMetadataEmptyStorageRemainsReplayable(t *testing.T) {
	t.Parallel()

	storage, err := common.CreateBodyStorage(nil)
	require.NoError(t, err)
	defer storage.Close()
	body := common.NewReplayableBodyReader(storage)

	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", body)
	require.NoError(t, err)
	ApplyUpstreamBodyMetadata(req, body)

	assert.Zero(t, req.ContentLength)
	require.NotNil(t, req.GetBody)
	rc, err := req.GetBody()
	require.NoError(t, err)
	replay, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.NoError(t, rc.Close())
	assert.Empty(t, replay)
}

// stubTaskAdaptor implements just enough of TaskAdaptor for DoTaskApiRequest.
type stubTaskAdaptor struct {
	TaskAdaptor
	baseURL     string
	capturedReq *http.Request
}

func (s *stubTaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return s.baseURL + "/v1/video/generations", nil
}

func (s *stubTaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	s.capturedReq = req
	return nil
}

// TestDoTaskApiRequest_KeepsReplayableGetBody guards against reintroducing the
// hand-rolled GetBody override that wrapped the already consumed request
// reader: any transport-level retry would then have silently replayed an empty
// body. net/http derives a correct snapshot-based GetBody from the
// *bytes.Reader bodies the task adaptors pass in, and it must be left intact.
func TestDoTaskApiRequest_KeepsReplayableGetBody(t *testing.T) {
	service.InitHttpClient()

	payload := []byte(`{"model":"test-model","prompt":"hello"}`)

	type receivedBody struct {
		body []byte
		err  error
	}
	receivedCh := make(chan receivedBody, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		receivedCh <- receivedBody{body: body, err: err}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/video/generations", bytes.NewReader(payload))

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	adaptor := &stubTaskAdaptor{baseURL: server.URL}
	resp, err := DoTaskApiRequest(adaptor, ctx, info, bytes.NewReader(payload))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	received := <-receivedCh
	require.NoError(t, received.err)
	assert.Equal(t, payload, received.body)

	req := adaptor.capturedReq
	require.NotNil(t, req)
	require.NotNil(t, req.GetBody)
	// Even after the request body has been fully written, GetBody must still
	// return the complete payload, repeatedly.
	for i := range 2 {
		rc, err := req.GetBody()
		require.NoError(t, err)
		replay, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		assert.Equal(t, payload, replay, "replay %d must equal the original payload", i+1)
	}
}

type h2ServerResult struct {
	err           error
	streamCount   int
	attemptBodies [][]byte
}

func acceptH2TestConnection(ln net.Listener) (net.Conn, *http2.Framer, error) {
	conn, err := ln.Accept()
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	preface := make([]byte, len(http2.ClientPreface))
	if _, err := io.ReadFull(conn, preface); err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("read client preface: %w", err)
	}
	if !bytes.Equal(preface, []byte(http2.ClientPreface)) {
		conn.Close()
		return nil, nil, fmt.Errorf("unexpected client preface")
	}

	framer := http2.NewFramer(conn, conn)
	framer.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
	if err := framer.WriteSettings(); err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, framer, nil
}

func readH2TestRequest(framer *http2.Framer) (uint32, []byte, error) {
	var streamID uint32
	var body []byte
	for {
		frame, err := framer.ReadFrame()
		if err != nil {
			return 0, nil, fmt.Errorf("read frame: %w", err)
		}
		switch f := frame.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				if err := framer.WriteSettingsAck(); err != nil {
					return 0, nil, err
				}
			}
		case *http2.MetaHeadersFrame:
			streamID = f.Header().StreamID
			if f.StreamEnded() {
				return streamID, body, nil
			}
		case *http2.DataFrame:
			if streamID == 0 {
				streamID = f.Header().StreamID
			}
			if f.Header().StreamID != streamID {
				continue
			}
			body = append(body, f.Data()...)
			if f.StreamEnded() {
				return streamID, body, nil
			}
		}
	}
}

func writeH2TestResponse(framer *http2.Framer, streamID uint32) error {
	var hpackBuf bytes.Buffer
	henc := hpack.NewEncoder(&hpackBuf)
	if err := henc.WriteField(hpack.HeaderField{Name: ":status", Value: "200"}); err != nil {
		return err
	}
	if err := framer.WriteHeaders(http2.HeadersFrameParam{
		StreamID:      streamID,
		BlockFragment: hpackBuf.Bytes(),
		EndHeaders:    true,
	}); err != nil {
		return err
	}
	return framer.WriteData(streamID, true, []byte(`{}`))
}

func awaitH2ServerResult(t *testing.T, resultCh <-chan h2ServerResult) h2ServerResult {
	t.Helper()
	select {
	case result := <-resultCh:
		return result
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for HTTP/2 test server")
		return h2ServerResult{}
	}
}

// runResetOnFirstStreamServer speaks just enough raw HTTP/2 to emulate an
// upstream that accepts the first request, waits until the request body has
// been fully written, and then resets the stream with REFUSED_STREAM (the
// retry-safe reset some proxy/CDN-fronted upstreams send under load or during
// graceful shutdown, see RFC 9113 section 8.7). When expectRetry is true it
// serves the retried stream a 200 response; otherwise it stops after the reset.
func runResetOnFirstStreamServer(ln net.Listener, expectRetry bool) <-chan h2ServerResult {
	resCh := make(chan h2ServerResult, 1)
	go func() {
		res := h2ServerResult{}
		defer func() { resCh <- res }()

		conn, framer, err := acceptH2TestConnection(ln)
		if err != nil {
			res.err = err
			return
		}
		defer func() {
			// Deliver RST_STREAM (or the final response) before closing the
			// connection. Unread SETTINGS acknowledgments otherwise turn a
			// stream reset into a TCP reset on Windows.
			if res.err == nil {
				res.err = conn.(*net.TCPConn).CloseWrite()
				if res.err == nil {
					_, res.err = io.Copy(io.Discard, conn)
				}
			}
			conn.Close()
		}()

	attempts:
		for attempt := 0; ; attempt++ {
			streamID, body, err := readH2TestRequest(framer)
			if err != nil {
				res.err = err
				return
			}
			res.streamCount++
			res.attemptBodies = append(res.attemptBodies, body)

			if attempt == 0 {
				if err := framer.WriteRSTStream(streamID, http2.ErrCodeRefusedStream); err != nil {
					res.err = err
					return
				}
				if !expectRetry {
					break attempts
				}
				continue
			}

			if err := writeH2TestResponse(framer, streamID); err != nil {
				res.err = err
			}
			return
		}
	}()
	return resCh
}

func runGoAwayAfterFirstRequestServer(ln net.Listener) <-chan h2ServerResult {
	resCh := make(chan h2ServerResult, 1)
	go func() {
		res := h2ServerResult{}
		defer func() { resCh <- res }()

		for attempt := range 2 {
			conn, framer, err := acceptH2TestConnection(ln)
			if err != nil {
				res.err = err
				return
			}
			streamID, body, err := readH2TestRequest(framer)
			if err != nil {
				conn.Close()
				res.err = err
				return
			}
			res.streamCount++
			res.attemptBodies = append(res.attemptBodies, body)

			if attempt == 0 {
				err = framer.WriteGoAway(0, http2.ErrCodeNo, nil)
			} else {
				err = writeH2TestResponse(framer, streamID)
			}

			// Deliver the final frames and FIN, then drain the peer's remaining
			// SETTINGS acknowledgments until it closes. Closing a TCP connection
			// with unread input can send RST (notably on Windows), racing GOAWAY
			// delivery and turning this graceful-shutdown test into a reset test.
			// The connection deadline bounds the drain; no timing sleep is needed.
			if err == nil {
				err = conn.(*net.TCPConn).CloseWrite()
			}
			if err == nil {
				_, err = io.Copy(io.Discard, conn)
			}
			conn.Close()
			if err != nil {
				res.err = err
				return
			}
		}
	}()
	return resCh
}

func newH2PriorKnowledgeClient(ln net.Listener) (*http.Client, *http2.Transport) {
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, _ string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, ln.Addr().String())
		},
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}, transport
}

func newPassThroughBody(t *testing.T, payload []byte) (common.ReplayableBody, common.BodyStorage) {
	t.Helper()
	storage, err := common.CreateBodyStorage(payload)
	require.NoError(t, err)
	return common.NewReplayableBodyReader(storage), storage
}

// TestUpstreamGetBody_HTTP2RetryAfterUpstreamStreamReset exercises the actual
// failure this change fixes: an HTTP/2 upstream resets the stream with a
// retryable error after the request body has been written. With GetBody wired
// up the transport must transparently retry, and the retried request must
// carry the complete body.
func TestUpstreamGetBody_HTTP2RetryAfterUpstreamStreamReset(t *testing.T) {
	payload := []byte(`{"model":"test-model","messages":[{"role":"user","content":"retry me"}]}`)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	resCh := runResetOnFirstStreamServer(ln, true)

	client, transport := newH2PriorKnowledgeClient(ln)
	defer transport.CloseIdleConnections()

	// Build the upstream request exactly the way DoApiRequest does: pass the
	// original replayable body to the metadata helper after NewRequest.
	body, closer, err := relaycommon.NewOutboundJSONBody(payload)
	require.NoError(t, err)
	defer closer.Close()

	req, err := http.NewRequest(http.MethodPost, "http://upstream.test/v1/chat/completions", body)
	require.NoError(t, err)
	ApplyUpstreamBodyMetadata(req, body)
	require.NotNil(t, req.GetBody)

	resp, err := client.Do(req)
	require.NoError(t, err, "the transport must transparently retry after RST_STREAM")
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	srv := awaitH2ServerResult(t, resCh)
	require.NoError(t, srv.err)
	assert.Equal(t, 2, srv.streamCount, "the request must have been attempted twice")
	require.Len(t, srv.attemptBodies, 2)
	assert.Equal(t, payload, srv.attemptBodies[0], "first attempt must carry the full body")
	assert.Equal(t, payload, srv.attemptBodies[1], "the retried request must carry the complete body")
}

func TestUpstreamGetBody_HTTP2RetryAfterUpstreamStreamReset_PassThrough(t *testing.T) {
	payload := []byte(`{"model":"test-model","messages":[{"role":"user","content":"pass through"}]}`)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	resCh := runResetOnFirstStreamServer(ln, true)

	client, transport := newH2PriorKnowledgeClient(ln)
	defer transport.CloseIdleConnections()

	body, storage := newPassThroughBody(t, payload)
	defer storage.Close()
	req, err := http.NewRequest(http.MethodPost, "http://upstream.test/v1/chat/completions", body)
	require.NoError(t, err)
	ApplyUpstreamBodyMetadata(req, body)
	require.NotNil(t, req.GetBody)
	assert.EqualValues(t, len(payload), req.ContentLength)

	resp, err := client.Do(req)
	require.NoError(t, err, "the transport must transparently retry a pass-through body after RST_STREAM")
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	srv := awaitH2ServerResult(t, resCh)
	require.NoError(t, srv.err)
	assert.Equal(t, 2, srv.streamCount)
	require.Len(t, srv.attemptBodies, 2)
	assert.Equal(t, payload, srv.attemptBodies[0])
	assert.Equal(t, payload, srv.attemptBodies[1])
}

func TestUpstreamGetBody_HTTP2RetryAfterGracefulGoAway_PassThrough(t *testing.T) {
	payload := []byte(`{"model":"test-model","messages":[{"role":"user","content":"go away"}]}`)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	resCh := runGoAwayAfterFirstRequestServer(ln)

	client, transport := newH2PriorKnowledgeClient(ln)
	defer transport.CloseIdleConnections()

	body, storage := newPassThroughBody(t, payload)
	defer storage.Close()
	req, err := http.NewRequest(http.MethodPost, "http://upstream.test/v1/chat/completions", body)
	require.NoError(t, err)
	ApplyUpstreamBodyMetadata(req, body)
	require.NotNil(t, req.GetBody)

	resp, err := client.Do(req)
	require.NoError(t, err, "the transport must retry on a new connection after graceful GOAWAY")
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	srv := awaitH2ServerResult(t, resCh)
	require.NoError(t, srv.err)
	assert.Equal(t, 2, srv.streamCount)
	require.Len(t, srv.attemptBodies, 2)
	assert.Equal(t, payload, srv.attemptBodies[0])
	assert.Equal(t, payload, srv.attemptBodies[1])
}

// TestUpstreamGetBody_HTTP2CannotRetryWithoutGetBody documents the pre-fix
// behavior: without GetBody the transport cannot safely retry once the body
// has been written, and the whole relay request fails.
func TestUpstreamGetBody_HTTP2CannotRetryWithoutGetBody(t *testing.T) {
	payload := []byte(`{"model":"test-model","messages":[{"role":"user","content":"retry me"}]}`)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	resCh := runResetOnFirstStreamServer(ln, false)

	client, transport := newH2PriorKnowledgeClient(ln)
	defer transport.CloseIdleConnections()

	body, closer, err := relaycommon.NewOutboundJSONBody(payload)
	require.NoError(t, err)
	defer closer.Close()

	req, err := http.NewRequest(http.MethodPost, "http://upstream.test/v1/chat/completions", body)
	require.NoError(t, err)
	req.ContentLength = body.Size()
	assert.Nil(t, req.GetBody)

	resp, err := client.Do(req) //nolint:bodyclose // Do fails, no body to close
	require.Error(t, err)
	assert.Nil(t, resp)
	require.ErrorContains(t, err, "cannot retry err")
	require.ErrorContains(t, err, "Request.Body was written")

	srv := awaitH2ServerResult(t, resCh)
	require.NoError(t, srv.err)
	assert.Equal(t, 1, srv.streamCount)
	require.Len(t, srv.attemptBodies, 1)
	assert.Equal(t, payload, srv.attemptBodies[0])
}

func TestSharedChatMediaDecodesCompleteRequestAndPreservesReplay(t *testing.T) {
	payload := strings.Repeat("QUJD", 32<<10)
	body := `{"model":"chat","stream":false,"temperature":0,"messages":[{"role":"user","content":[{"type":"text","text":"data:image/png;base64, user text <>&"},{"type":"image_url","image_url":"data:image/png;base64,` + payload + `"},{"type":"video_url","video_url":{"url":"data:video/mp4;base64,` + payload + `","detail":"low"}},{"type":"input_audio","input_audio":{"data":"` + payload + `","format":"wav"}},{"type":"file","file":{"file_data":"data:application/pdf;base64,` + payload + `"}}]}]}`
	var want dto.GeneralOpenAIRequest
	require.NoError(t, common.Unmarshal([]byte(body), &want))
	for _, disk := range []bool{false, true} {
		t.Run(fmt.Sprintf("disk=%t", disk), func(t *testing.T) {
			previous := common.GetDiskCacheConfig()
			t.Cleanup(func() { common.SetDiskCacheConfig(previous) })
			common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: disk, ThresholdMB: 0, MaxSizeMB: 32, Path: t.TempDir()})
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json; charset=utf-8")
			storage, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			defer storage.Close()
			data, err := storage.Bytes()
			require.NoError(t, err)
			relaycommon.NewChatMedia(c, data).Bind(c, storage)
			for range 2 {
				req, ok := relaycommon.DecodeSharedChatRequest(c)
				require.True(t, ok)
				assert.Equal(t, &want, req)
				replay, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				assert.Equal(t, body, string(replay))
				req.Messages[0].Content.([]any)[1].(map[string]any)["image_url"] = "replaced in one attempt"
			}
			// An equal-length replacement must never resolve to the previous group's bytes.
			next, err := common.CreateBodyStorage([]byte(strings.Replace(body, "QUJD", "QUJE", 1)))
			require.NoError(t, err)
			defer next.Close()
			c.Set(common.KeyBodyStorage, next)
			_, ok := relaycommon.DecodeSharedChatRequest(c)
			assert.False(t, ok)
			if !disk {
				relaycommon.NewChatMedia(c, data).Bind(c, next)
				_, ok = relaycommon.DecodeSharedChatRequest(c)
				assert.False(t, ok, "a different memory buffer of equal length is not the indexed body")
			}
		})
	}
}

func TestSharedChatOutboundMatchesFullJSONAcrossChannelAttempts(t *testing.T) {
	payload := strings.Repeat("YWJj", 32<<10)
	const prefix = "data:image/png;base64,"
	raw := `{"model":"chat","temperature":0,"stream":false,"service_tier":"auto","messages":[{"role":"user","content":[{"type":"text","text":"data:image/png;base64,"},{"type":"image_url","image_url":"` + prefix + payload + `"},{"type":"video_url","video_url":{"url":"data:video/mp4;base64,` + payload + `","detail":"low"}},{"type":"input_audio","input_audio":{"data":"` + payload + `","format":"wav"}},{"type":"file","file":{"file_data":"data:application/pdf;base64,` + payload + `"}}]}]}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(raw))
	c.Request.Header.Set("Content-Type", gin.MIMEJSON)
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	defer storage.Close()
	data, err := storage.Bytes()
	require.NoError(t, err)
	relaycommon.NewChatMedia(c, data).Bind(c, storage)
	req, ok := relaycommon.DecodeSharedChatRequest(c)
	require.True(t, ok)
	full, err := common.Marshal(req)
	require.NoError(t, err)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, ApiType: constant.APITypeOpenAI}, RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI}
	for _, v2 := range []bool{false, true} {
		if v2 {
			info.ChannelOtherSettings.PolicyVersion = 2
		}
		for _, letter := range []string{"A", "B"} {
			const from = "messages.*.content.*.image_url"
			info.ParamOverride = map[string]any{"operations": []any{
				map[string]any{"mode": "append", "path": "messages.0.content.0.text", "value": letter},
				map[string]any{"mode": "move", "from": from, "to": from + ".url", "conditions": []any{map[string]any{"path": from, "mode": "prefix", "value": "data:"}}},
			}}
			want, err := relaycommon.RemoveDisabledFields(bytes.Clone(full), info.ChannelOtherSettings, false)
			require.NoError(t, err)
			want, err = relaycommon.ApplyRequestPoliciesWithRelayInfo(want, info)
			require.NoError(t, err)
			encoded, build, err := relaycommon.MarshalChatRequest(c, info, req)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), payload)
			encoded, err = relaycommon.RemoveDisabledFields(encoded, info.ChannelOtherSettings, false)
			require.NoError(t, err)
			encoded, err = relaycommon.ApplyRequestPoliciesWithRelayInfo(encoded, info)
			require.NoError(t, err)
			body, closer, err := build(encoded)
			require.NoError(t, err)
			got, err := io.ReadAll(body)
			require.NoError(t, err)
			require.NoError(t, closer.Close())
			assert.EqualValues(t, len(want), body.Size())
			assert.Equal(t, want, got)
			assert.Contains(t, string(got), prefix+letter+`"`)
			assert.Contains(t, string(got), `"image_url":{"url":"`+prefix)
		}
	}
	// A condition that can observe the payload must receive the whole value.
	info.ParamOverride = map[string]any{"operations": []any{map[string]any{"mode": "return_error", "value": "blocked", "conditions": []any{map[string]any{"path": "messages.0.content.1.image_url", "mode": "suffix", "value": "YWJj"}}}}}
	data, _, err = relaycommon.MarshalChatRequest(c, info, req)
	require.NoError(t, err)
	assert.Equal(t, full, data)
	_, err = relaycommon.ApplyRequestPoliciesWithRelayInfo(data, info)
	require.Error(t, err)
	info.ParamOverride = nil
	req.Messages[0].Content.([]any)[1].(map[string]any)["image_url"] = "https://example.invalid/converted"
	data, _, err = relaycommon.MarshalChatRequest(c, info, req)
	require.NoError(t, err)
	assert.Contains(t, string(data), "https://example.invalid/converted")
	assert.NotContains(t, string(data), prefix+payload)
}

func TestChatMediaValidationPreservesAmbiguousAndInvalidInputs(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", gin.MIMEJSON)
	const start = `{"model":"chat","max_tokens":0,"messages":[{"role":"user","content":[{"type":"image_url","image_url":"data:image/png;base64,`
	const end = `"}]}]}`
	payload := strings.Repeat("QUJD", 20<<10)
	body := []byte(start + payload + end)
	media := relaycommon.NewChatMedia(c, body)
	require.NotNil(t, media)
	assert.Contains(t, string(media.ValidationJSON(body)), `"max_tokens":0`)
	// A similarly shaped body may have different protected fields.
	other := bytes.Replace(body, []byte(`"max_tokens":0`), []byte(`"max_tokens":9`), 1)
	assert.True(t, bytes.Equal(other, media.ValidationJSON(other)))
	for _, bad := range []string{
		strings.Replace(start, `"model"`, `"mo\u0064el":"duplicate","model"`, 1) + payload + end,
		strings.Replace(start, "messages", "Messages", 1) + payload + end,
		start + payload + "\x01" + end,
		start + payload + `\/` + end,
		start + payload + `<script>` + end,
		start + payload + string([]byte{0xff}) + end,
		start + payload + end + `{}`,
	} {
		assert.Nil(t, relaycommon.NewChatMedia(c, []byte(bad)))
	}
}
