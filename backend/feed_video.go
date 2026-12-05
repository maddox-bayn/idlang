package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Store derivatives with the post so a Render restart cannot discard them.
func migrateFeedVideos(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS feed_videos (
 post_id TEXT PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
 source TEXT NOT NULL, playback TEXT NOT NULL DEFAULT '', poster TEXT NOT NULL DEFAULT '',
 attempts INTEGER NOT NULL DEFAULT 0, available INTEGER NOT NULL DEFAULT 0)`)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT OR IGNORE INTO feed_videos(post_id,source)
 SELECT p.id,c.name FROM posts p JOIN post_media_chunks c ON c.post_id=p.id AND c.part=0
 AND p.media_url='/uploads/media/' || c.name WHERE p.media_type='video'`)
	return err
}

var feedVideoWake = make(chan struct{}, 1)

func wakeFeedVideoWorker() {
	select {
	case feedVideoWake <- struct{}{}:
	default:
	}
}

func queueFeedVideo(ctx context.Context, tx *sql.Tx, id string, u *postUpload) error {
	if !strings.HasSuffix(u.name, ".mp4") && !strings.HasSuffix(u.name, ".webm") {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM post_media_chunks WHERE post_id=? AND name IN
 (SELECT playback FROM feed_videos WHERE post_id=? UNION SELECT poster FROM feed_videos WHERE post_id=?)`, id, id, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO feed_videos(post_id,source) VALUES(?,?)", id, u.name)
	return err
}

func runFeedVideoWorker() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		worked, err := prepareNextFeedVideo(ctx)
		cancel()
		if err != nil {
			log.Print("Feed video preparation deferred")
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-feedVideoWake:
		case <-time.After(time.Minute):
		}
	}
}

func prepareNextFeedVideo(ctx context.Context) (bool, error) {
	var id, source string
	now := time.Now().Unix()
	err := db.QueryRowContext(ctx, `SELECT post_id,source FROM feed_videos WHERE playback='' AND attempts<4 AND available<=? ORDER BY attempts,available LIMIT 1`, now).Scan(&id, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	res, err := db.ExecContext(ctx, `UPDATE feed_videos SET available=?,attempts=attempts+1 WHERE post_id=? AND source=? AND playback='' AND available<=?`, now+300, id, source, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	return true, renderFeedVideo(ctx, id, source)
}

func renderFeedVideo(ctx context.Context, id, source string) error {
	dir, err := os.MkdirTemp("", "feed-video-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var size int64
	if err = db.QueryRowContext(ctx, `SELECT part * ? + length(data) FROM post_media_chunks WHERE name=? AND post_id=? ORDER BY part DESC LIMIT 1`, postMediaChunk, source, id).Scan(&size); err != nil {
		return err
	}
	if size <= 0 || size > maxLibraryUpload {
		return errors.New("invalid feed upload size")
	}
	input := filepath.Join(dir, "source")
	file, err := os.Create(input)
	if err != nil {
		return err
	}
	reader := io.NewSectionReader(&chunkReader{query: postChunkQuery, ctx: ctx, name: source, part: -1}, 0, size)
	_, err = io.Copy(file, reader)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	demux := "mov"
	if strings.HasSuffix(source, ".webm") {
		demux = "matroska"
	}
	clip := filepath.Join(dir, "clip.mp4")
	poster := filepath.Join(dir, "poster.jpg")
	// Put the MP4 index first so the browser can play the first range immediately.
	args := []string{"-nostdin", "-v", "error", "-protocol_whitelist", "file", "-f", demux, "-threads", "1", "-i", input,
		"-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-vf", "scale=w='min(640,iw)':h='min(640,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2",
		"-c:v", "libx264", "-threads", "1", "-preset", "veryfast", "-crf", "26", "-maxrate", "650k", "-bufsize", "1300k", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "64k", "-movflags", "+faststart", "-fs", "16777216", clip,
		"-map", "0:v:0", "-frames:v", "1", "-vf", "scale=w='min(480,iw)':h='min(480,ih)':force_original_aspect_ratio=decrease", "-threads", "1", poster}
	if err = exec.CommandContext(ctx, "ffmpeg", args...).Run(); err != nil {
		return err
	}
	data, err := os.ReadFile(clip)
	if err != nil {
		return err
	}
	// FFmpeg can finish successfully after hitting -fs. Never publish a truncated clip.
	if len(data) == 0 || len(data) >= 15<<20 {
		return errors.New("video exceeds rendition budget")
	}
	thumb, err := os.ReadFile(poster)
	if err != nil {
		return err
	}
	prefix := "db-" + uuid.NewString()
	video := postUpload{prefix + ".mp4", data}
	image := postUpload{prefix + ".jpg", thumb}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE feed_videos SET playback=?,poster=? WHERE post_id=? AND source=? AND playback=''", video.name, image.name, id, source)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if err = video.save(ctx, tx, id); err != nil {
		return err
	}
	if err = image.save(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
