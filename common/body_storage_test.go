package common

import (
	"io"
	"net/http"
	"os"
	"testing"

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

	require.NoError(t, storage.Close())
	_, err = body.NewReader()
	require.ErrorIs(t, err, ErrStorageClosed)
}

func TestReadOnlyDiskBodySharesBytesWithoutChangingReplay(t *testing.T) {
	originalConfig := GetDiskCacheConfig()
	config := originalConfig
	config.Path = t.TempDir()
	SetDiskCacheConfig(config)
	t.Cleanup(func() { SetDiskCacheConfig(originalConfig) })

	payload := []byte(`{"model":"test-model","input":"large body"}`)
	storage, err := newDiskStorage(payload, config.Path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storage.Close()) })
	_, err = storage.Seek(4, io.SeekStart)
	require.NoError(t, err)

	first, err := ReadOnlyBodyStorageBytes(storage)
	require.NoError(t, err)
	second, err := ReadOnlyBodyStorageBytes(storage)
	require.NoError(t, err)
	require.NotEmpty(t, first)
	require.NotEmpty(t, second)
	assert.Same(t, &first[0], &second[0], "read-only consumers must share the same full-body allocation")

	writable, err := storage.Bytes()
	require.NoError(t, err)
	writable[0] = '!'
	assert.Equal(t, payload, second)
	position, err := storage.Seek(0, io.SeekCurrent)
	require.NoError(t, err)
	assert.EqualValues(t, 4, position)

	reader, err := storage.NewReader()
	require.NoError(t, err)
	replayed, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.Equal(t, payload, replayed)

	require.NoError(t, storage.Close())
	_, err = ReadOnlyBodyStorageBytes(storage)
	require.ErrorIs(t, err, ErrStorageClosed)
	_, err = os.Stat(storage.filePath)
	require.ErrorIs(t, err, os.ErrNotExist)
}
