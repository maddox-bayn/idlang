package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"testing"
)

func TestPrepareFeedVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	setupTestDB(t)
	defer cleanupTestDB()
	data, err := os.ReadFile("../e2e/fixtures/playback.webm")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = "feed-video-test"
	source := postUpload{"db-test.webm", data}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO posts(id,user_id,content,media_type,media_url) VALUES(?,'user_oche','Clip','video',?)", id, source.url()); err != nil {
		t.Fatal(err)
	}
	if err = source.save(ctx, tx, id); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = migrateFeedVideos(db); err != nil {
		t.Fatal(err)
	}
	worked, err := prepareNextFeedVideo(ctx)
	if !worked || err != nil {
		t.Fatalf("prepare: %v %v", worked, err)
	}
	var clip, poster []byte
	err = db.QueryRow(`SELECT c.data,i.data FROM feed_videos v JOIN post_media_chunks c ON c.name=v.playback AND c.part=0 JOIN post_media_chunks i ON i.name=v.poster AND i.part=0 WHERE v.post_id=?`, id).Scan(&clip, &poster)
	if err != nil {
		t.Fatal(err)
	}
	index, media := bytes.Index(clip, []byte("moov")), bytes.Index(clip, []byte("mdat"))
	if index < 0 || media <= index || !bytes.HasPrefix(poster, []byte{0xff, 0xd8}) {
		t.Fatal("invalid fast-start video or poster")
	}
	if again, err := prepareNextFeedVideo(ctx); err != nil || again {
		t.Fatal("completed job repeated", err)
	}
}
