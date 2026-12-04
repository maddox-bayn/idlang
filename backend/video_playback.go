package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Original uploads remain authoritative. Cache only derived, immutable playback files.
var videoEncoder = make(chan struct{}, 1)

const playbackBudget = 192 << 20
const maxPlaybackSize = 32 << 20

func trimPlaybackCache(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []os.FileInfo
	var total int64
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".webm") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, info)
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for _, file := range files {
		if total+maxPlaybackSize <= playbackBudget {
			break
		}
		if err = os.Remove(filepath.Join(dir, file.Name())); err != nil {
			return err
		}
		total -= file.Size()
	}
	return nil
}

func encodePlayback(ctx context.Context, dir, path, name string, size int64) error {
	if err := trimPlaybackCache(dir); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, "encode-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	input := filepath.Join(work, "source.mp4")
	f, err := os.Create(input)
	if err != nil {
		return err
	}
	reader := io.NewSectionReader(&chunkReader{query: postChunkQuery, ctx: ctx, name: name, part: -1}, 0, size)
	_, err = io.CopyN(f, reader, size)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	output := filepath.Join(work, "output.webm")
	// A local MP4 demuxer with external references disabled. Restrict resolution,
	// worker threads, output size and wall time on small application instances.
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-threads", "1", "-i", input,
		"-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-vf", "scale=w='min(640,iw)':h='min(640,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-threads", "1", "-b:v", "550k", "-pix_fmt", "yuv420p", "-c:a", "libopus", "-b:a", "64k", "-fs", fmt.Sprint(maxPlaybackSize), output)
	if err = cmd.Run(); err != nil {
		return err
	}
	info, err := os.Stat(output)
	if err != nil {
		return err
	}
	if info.Size() == 0 || info.Size() >= maxPlaybackSize {
		return errors.New("playback rendition exceeds budget")
	}
	return os.Rename(output, path)
}

func serveCompatibleVideo(w http.ResponseWriter, r *http.Request, name string, size int64) {
	id := strings.TrimSuffix(strings.TrimPrefix(name, "db-"), ".mp4")
	if _, err := uuid.Parse(id); err != nil || name != "db-"+id+".mp4" || size <= 0 || size > maxLibraryUpload {
		writeError(w, 415, "No compatible playback version available.")
		return
	}
	dir := filepath.Join(os.TempDir(), "idlang-playback-v1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		writeError(w, 503, "Playback storage is unavailable.")
		return
	}
	path := filepath.Join(dir, id+".webm")
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		select {
		case videoEncoder <- struct{}{}:
		default:
			w.Header().Set("Retry-After", "5")
			writeError(w, 503, "Another video is being prepared. Retry shortly.")
			return
		}

		// Recheck after admission in case another request just published the file.
		f, err = os.Open(path)
		if os.IsNotExist(err) {
			ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
			defer cancel()
			if err = encodePlayback(ctx, dir, path, name, size); err != nil {
				<-videoEncoder
				writeError(w, 503, "Could not prepare this video for your browser.")
				return
			}
			f, err = os.Open(path)
		}
		<-videoEncoder
	}
	if err != nil {
		writeError(w, 503, "Playback unavailable.")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "video/webm")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("ETag", `"`+id+`-webm-v1"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, id+".webm", time.Time{}, f)
}
