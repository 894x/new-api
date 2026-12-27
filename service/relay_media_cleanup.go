package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Only relay videos had expiring links. Never age out existing task references.
const relayVideoPrefix = "relay-"
const relayVideoLifetime = 24 * time.Hour

func DeleteExpiredRelayMedia(ctx context.Context) error {
	directory := localMediaDirectory()
	dir, err := os.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	cutoff := time.Now().Add(-relayVideoLifetime)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(128)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, relayVideoPrefix) || !validLocalMediaName(name) {
				continue
			}
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.ModTime().After(cutoff) {
				continue
			}
			localMediaMu.Lock()
			err = os.Remove(filepath.Join(directory, name))
			localMediaMu.Unlock()
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
}

func StartRelayMediaCleanup() {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if err := DeleteExpiredRelayMedia(context.Background()); err != nil {
				common.SysError("temporary relay media cleanup failed: " + err.Error())
			}
		}
	}()
}
