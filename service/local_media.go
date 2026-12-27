package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

const localMediaURLPath = "/v1/seedance-media/"
const localMediaUploadGrace = 15 * time.Minute

var localMediaMu sync.Mutex

// Task references and generic relay videos share one directory and capacity.
// Only the former require Seedance-specific media inspection.
type localMediaUpload struct {
	encoded, contentType, assetType string
	relayVideo                      bool
}

func (u localMediaUpload) format(ctx context.Context, file *os.File, size int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if u.relayVideo {
		var header [512]byte
		prefix := header[:min(size, int64(len(header)))]
		if _, err := io.ReadFull(file, prefix); err != nil {
			return "", err
		}
		actual := http.DetectContentType(prefix)
		if actual != u.contentType {
			return "", errors.New("Base64 bytes do not match the declared video MIME type")
		}
		switch actual {
		case "video/mp4", "video/webm", "video/avi":
			return strings.TrimPrefix(actual, "video/"), nil
		default:
			return "", errors.New("unsupported video MIME type")
		}
	}
	metadata, err := inspectSeedanceMedia(ctx, u.assetType, file, size)
	if err != nil {
		return "", err
	}
	if u.assetType == "Image" {
		if err := validateSeedanceMediaMetadata(u.assetType, metadata); err != nil {
			return "", err
		}
	} else if metadata.Format != "mp4" && metadata.Format != "mov" {
		return "", errors.New("video bytes do not match the declared format")
	}
	if !seedanceDeclaredMediaMatches(u.contentType, u.assetType, metadata.Format) {
		return "", fmt.Errorf("%s bytes do not match the declared format", strings.ToLower(u.assetType))
	}
	return metadata.Format, nil
}

func (u localMediaUpload) store(ctx context.Context) (string, error) {
	encoded, assetType := u.encoded, u.assetType
	maxBytes, strictMaximum, err := localBase64MediaLimit(assetType)
	if err != nil {
		return "", err
	}
	storageMB := system_setting.GetSeedanceMediaSetting().SeedanceMediaMaxMB
	if storageMB < 1 || storageMB > system_setting.MaxSeedanceMediaMB {
		return "", errors.New("local media storage limit is invalid")
	}
	storageBytes := storageMB * system_setting.SeedanceMegabyte
	if encoded == "" || int64(len(encoded)) > (min(maxBytes, storageBytes)+2)/3*4+4 {
		return "", fmt.Errorf("%s exceeds the configured storage limit", strings.ToLower(assetType))
	}
	baseAddress := strings.TrimSpace(system_setting.TaskPublicAddress)
	if baseAddress == "" {
		baseAddress = strings.TrimSpace(system_setting.ServerAddress)
	}
	if err := ValidateTaskArtifactBaseURL(baseAddress); err != nil {
		return "", fmt.Errorf("public media address: %w", err)
	}
	baseURL, err := url.Parse(baseAddress)
	if err != nil {
		return "", err
	}
	host := strings.ToLower(baseURL.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return "", fmt.Errorf("configure a publicly reachable TaskPublicAddress for temporary %ss", strings.ToLower(assetType))
	}
	if address := net.ParseIP(host); address != nil && (address.IsPrivate() || address.IsLoopback() || address.IsUnspecified() || address.IsLinkLocalUnicast()) {
		return "", fmt.Errorf("configure a publicly reachable TaskPublicAddress for temporary %ss", strings.ToLower(assetType))
	}
	localMediaMu.Lock()
	defer localMediaMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	directory := localMediaDirectory()
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", fmt.Errorf("could not create temporary %s directory", strings.ToLower(assetType))
	}
	temporary, err := os.CreateTemp(directory, ".upload-*")
	if err != nil {
		return "", fmt.Errorf("could not stage temporary %s", strings.ToLower(assetType))
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	encoding := base64.StdEncoding.Strict()
	if !strings.HasSuffix(encoded, "=") {
		encoding = base64.RawStdEncoding.Strict()
	}
	decoded := base64.NewDecoder(encoding, strings.NewReader(encoded))
	written, err := io.Copy(temporary, io.LimitReader(decoded, min(maxBytes, storageBytes)+1))
	if err != nil || written == 0 {
		return "", fmt.Errorf("invalid %s base64", strings.ToLower(assetType))
	}
	if seedanceMediaSizeExceeded(written, maxBytes, strictMaximum) {
		return "", fmt.Errorf("%s exceeds the configured storage limit", strings.ToLower(assetType))
	}
	if written > storageBytes {
		return "", errors.New("local media storage limit cannot accommodate this upload")
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	format, err := u.format(ctx, temporary, written)
	if err != nil {
		return "", err
	}
	if err := temporary.Sync(); err != nil {
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	name := common.GetUUID() + "." + format
	if u.relayVideo {
		name = relayVideoPrefix + name
	}
	if err := os.Rename(temporary.Name(), filepath.Join(directory, name)); err != nil {
		return "", fmt.Errorf("could not publish temporary %s", strings.ToLower(assetType))
	}
	if err := pruneLocalMedia(directory, storageBytes, name); err != nil {
		_ = os.Remove(filepath.Join(directory, name))
		return "", err
	}
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + localMediaURLPath + name
	baseURL.RawPath = ""
	return baseURL.String(), nil
}

func localBase64MediaLimit(assetType string) (int64, bool, error) {
	if assetType == "Image" {
		return seedanceImageMaxBytes, true, nil
	}
	maxMB := system_setting.GetSeedanceMediaSetting().SeedanceVideoMaxMB
	if maxMB < 1 || maxMB > system_setting.MaxSeedanceMediaMB {
		return 0, false, errors.New("local video storage limit is invalid")
	}
	return min(maxMB*system_setting.SeedanceMegabyte, seedanceVideoMaxBytes), false, nil
}

func localMediaDirectory() string {
	if configured := strings.TrimSpace(os.Getenv("SEEDANCE_VIDEO_DIR")); configured != "" {
		return configured
	}
	return filepath.Join("data", "seedance-video")
}

func pruneLocalMedia(directory string, limit int64, current string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	type storedMedia struct {
		name    string
		size    int64
		modTime int64
	}
	files := make([]storedMedia, 0, len(entries))
	var total int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if !validLocalMediaName(entry.Name()) {
			if strings.HasPrefix(entry.Name(), ".upload-") {
				if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > localMediaUploadGrace {
					_ = os.Remove(filepath.Join(directory, entry.Name()))
				}
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, storedMedia{entry.Name(), info.Size(), info.ModTime().UnixNano()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modTime < files[j].modTime })
	for _, file := range files {
		if total <= limit {
			break
		}
		if file.name == current || time.Since(time.Unix(0, file.modTime)) < localMediaUploadGrace {
			continue
		}
		if err := os.Remove(filepath.Join(directory, file.name)); err != nil {
			return err
		}
		total -= file.size
	}
	if total > limit {
		return errors.New("local media storage limit cannot accommodate this upload")
	}
	return nil
}

func validSeedanceVideoName(name string) bool {
	return validLocalMediaNameWithExtensions(name, ".mp4", ".mov")
}

func validLocalMediaName(name string) bool {
	if id, ok := strings.CutPrefix(name, relayVideoPrefix); ok {
		return validLocalMediaNameWithExtensions(id, ".mp4", ".webm", ".avi")
	}
	return validLocalMediaNameWithExtensions(name, ".mp4", ".mov", ".jpeg", ".png", ".webp", ".bmp", ".tiff", ".gif", ".heic", ".heif")
}

func validLocalMediaNameWithExtensions(name string, extensions ...string) bool {
	stem, extension := "", ""
	for _, candidate := range extensions {
		if candidateStem, ok := strings.CutSuffix(name, candidate); ok {
			stem, extension = candidateStem, candidate
			break
		}
	}
	if extension == "" || len(stem) != 32 {
		return false
	}
	for _, char := range stem {
		if char < '0' || char > '9' && char < 'a' || char > 'f' {
			return false
		}
	}
	return true
}

func OpenSeedanceVideo(name string) (*os.File, error) {
	if !validSeedanceVideoName(name) {
		return nil, os.ErrNotExist
	}
	file, _, err := OpenSeedanceMedia(name)
	return file, err
}

func OpenSeedanceMedia(name string) (*os.File, string, error) {
	if !validLocalMediaName(name) {
		return nil, "", os.ErrNotExist
	}
	path := filepath.Join(localMediaDirectory(), name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", os.ErrNotExist
	}
	if strings.HasPrefix(name, relayVideoPrefix) && time.Since(info.ModTime()) >= relayVideoLifetime {
		return nil, "", os.ErrNotExist
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	extension := filepath.Ext(name)
	if strings.HasPrefix(name, relayVideoPrefix) {
		return file, "video/" + strings.TrimPrefix(extension, "."), nil
	}
	contentType := mime.TypeByExtension(extension)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return file, contentType, nil
}
