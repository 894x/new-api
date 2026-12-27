package common

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewReplayableBodyReaderKeepsStorageLifecycleWithCaller(t *testing.T) {
	payload := []byte(`{"model":"test-model","input":"hello"}`)
	storage, err := CreateBodyStorage(payload)
	require.NoError(t, err)
	defer storage.Close()

	body := NewReplayableBodyReader(storage)
	assert.EqualValues(t, len(payload), body.Size())
	_, exposesCloser := any(body).(io.Closer)
	assert.False(t, exposesCloser, "the request body must not expose the storage closer")

	req, err := http.NewRequest(http.MethodPost, "https://example.com", body)
	require.NoError(t, err)
	require.NoError(t, req.Body.Close())

	replayBody, err := body.NewReader()
	require.NoError(t, err, "closing the HTTP request body must not close the storage")
	replay, err := io.ReadAll(replayBody)
	require.NoError(t, err)
	require.NoError(t, replayBody.Close())
	assert.Equal(t, payload, replay)

	active, err := body.NewReader()
	require.NoError(t, err)
	require.NoError(t, storage.Close())
	remaining, err := io.ReadAll(active)
	require.NoError(t, err)
	require.NoError(t, active.Close())
	assert.Equal(t, payload, remaining)
	_, err = body.NewReader()
	require.ErrorIs(t, err, ErrStorageClosed)
}

func TestBodyStorageEnforcesActualReadLimitRegardlessOfDeclaredLength(t *testing.T) {
	previous := GetDiskCacheConfig()
	t.Cleanup(func() { SetDiskCacheConfig(previous) })
	SetDiskCacheConfig(DiskCacheConfig{})
	const size = 1 << 20
	data := bytes.Repeat([]byte("0123456789abcdef"), size/16)
	for _, declared := range []int64{-1, 0, size / 2, size, size * 2, 1 << 40} {
		storage, err := CreateBodyStorageFromReader(bytes.NewReader(data), declared, size*2)
		require.NoError(t, err)
		got, err := storage.Bytes()
		require.NoError(t, err)
		assert.True(t, bytes.Equal(data, got), "declared length %d", declared)
		require.NoError(t, storage.Close())
		storage, err = CreateBodyStorageFromReader(bytes.NewReader(data), declared, size-1)
		require.ErrorIs(t, err, ErrRequestBodyTooLarge)
		require.Nil(t, storage)
	}
	failure := errors.New("incomplete upload")
	for _, n := range []int{size / 4, size} {
		stream := io.MultiReader(bytes.NewReader(data[:n]), iotest.ErrReader(failure))
		storage, err := CreateBodyStorageFromReader(stream, size, size)
		require.ErrorIs(t, err, failure)
		assert.Nil(t, storage)
	}
}
