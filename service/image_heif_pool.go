package service

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

//go:embed image_transcode.py
var imageTranscoder string

const heifIdleTimeout = 5 * time.Minute

var imageHEIFPool = sync.OnceValue(func() *heifPool {
	size := common.GetEnvOrDefault("IMAGE_TRANSCODE_POOL_SIZE", 2)
	if size < 1 || size > 16 {
		size = 2
	}
	return &heifPool{busy: make(chan struct{}, size)}
})

type heifPool struct {
	busy chan struct{}
	mu   sync.Mutex
	idle []*heifWorker
}

type heifWorker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	timer  *time.Timer // protected by the pool mutex
}

func imagePython() string {
	if path := os.Getenv("IMAGE_TRANSCODE_PYTHON"); path != "" {
		return path
	}
	if runtime.GOOS == "windows" {
		return "python"
	}
	return "python3"
}

func startHEIFWorker() (*heifWorker, error) {
	cmd := exec.Command(imagePython(), "-I", "-B", "-c", imageTranscoder)
	cmd.Env = []string{}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New("cannot open image converter input")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, errors.New("cannot open image converter output")
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("image converter unavailable, check IMAGE_TRANSCODE_PYTHON")
	}
	return &heifWorker{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}

func (w *heifWorker) close() {
	_ = w.cmd.Process.Kill()
	_ = w.cmd.Wait()
}

func (p *heifPool) take() *heifWorker {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.idle)
	if n == 0 {
		return nil
	}
	w := p.idle[n-1]
	p.idle = p.idle[:n-1]
	w.timer.Stop()
	w.timer = nil
	return w
}

func (p *heifPool) release(w *heifWorker) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idle = append(p.idle, w)
	// A timer callback may already be waiting for the lock when take stops it.
	// Only the timer for this particular idle period may retire this worker.
	var timer *time.Timer
	timer = time.AfterFunc(heifIdleTimeout, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if w.timer != timer {
			return
		}
		index := slices.Index(p.idle, w)
		p.idle = slices.Delete(p.idle, index, index+1)
		w.close()
	})
	w.timer = timer
}

// Each worker serves one job at a time. The wire format is a NUL-padded
// four-byte target, a big-endian uint32 length and the image bytes. Replies
// use a uint32 length followed by bytes, or zero for a rejected image.
func (w *heifWorker) exchange(body []byte, target string, remaining int64) ([]byte, error) {
	var header [8]byte
	copy(header[:4], target)
	binary.BigEndian.PutUint32(header[4:], uint32(len(body)))
	if _, err := w.stdin.Write(header[:]); err != nil {
		return nil, err
	}
	if _, err := w.stdin.Write(body); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(w.stdout, header[:4]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:4])
	if int64(size) > remaining {
		return nil, errImageOutputLimit
	}
	out := make([]byte, int(size))
	_, err := io.ReadFull(w.stdout, out)
	return out, err
}

func (p *heifPool) convert(ctx context.Context, body []byte, target string, remaining int64) ([]byte, error) {
	select {
	case p.busy <- struct{}{}:
		defer func() { <-p.busy }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	w := p.take()
	for {
		reused := w != nil
		if !reused {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var err error
			w, err = startHEIFWorker()
			if err != nil {
				return nil, err
			}
		}
		// A request owns the process only while exchanging a single frame.
		// A cancelled or partial exchange must never be returned to the pool.
		process := w.cmd.Process
		stop := context.AfterFunc(ctx, func() { _ = process.Kill() })
		out, err := w.exchange(body, target, remaining)
		if !stop() || ctx.Err() != nil {
			w.close()
			return nil, ctx.Err()
		}
		if err == nil {
			p.release(w)
			if len(out) == 0 {
				return nil, errInvalidImage
			}
			return out, nil
		}
		w.close()
		if errors.Is(err, errImageOutputLimit) {
			return nil, err
		}
		if w.cmd.ProcessState.ExitCode() == 2 {
			return nil, errors.New("image converter requires Pillow and pillow-heif")
		}
		if !reused {
			return nil, errors.New("image converter stopped unexpectedly")
		}
		// An idle process may have exited. Retry once on a fresh process.
		w = nil
	}
}
