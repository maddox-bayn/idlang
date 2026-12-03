package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("upstream response exceeds limit")
	}
	return data, err
}

func finishVoiceTranslation(w http.ResponseWriter, r *http.Request, body io.Reader) {
	raw, err := readLimited(body, 128<<10)
	var transcript struct {
		Text      string `json:"transcription"`
		Language  string `json:"language"`
		Timestamp string `json:"timestamp"`
	}
	if err != nil || json.Unmarshal(raw, &transcript) != nil || strings.TrimSpace(transcript.Text) == "" || utf8.RuneCountInString(transcript.Text) > 4000 {
		writeError(w, 502, "No usable transcription received.")
		return
	}
	target := "Idoma"
	switch transcript.Language {
	case "Idoma":
		target = "English"
	case "English":
	default:
		writeError(w, 502, "Unsupported transcription language.")
		return
	}
	result, err := resolveTranslation(r.Context(), transcript.Text, transcript.Language, target)
	if err != nil {
		writeError(w, 503, "Voice translation unavailable.")
		return
	}
	result.TranscribedText = transcript.Text
	result.Timestamp = time.Now().UTC().Format(time.RFC3339)
	payload, _ := json.Marshal(map[string]string{"text": result.Translation, "target_lang": target})
	req, err := http.NewRequestWithContext(r.Context(), "POST", translatorBaseURL()+"/synthesize", bytes.NewReader(payload))
	if err != nil {
		writeError(w, 503, "Speech synthesis unavailable.")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeError(w, 503, "Speech synthesis unavailable.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		writeError(w, 503, "Speech synthesis unavailable.")
		return
	}
	audio, err := readLimited(resp.Body, 16<<20)
	if err != nil || len(audio) == 0 {
		writeError(w, 502, "No usable speech received.")
		return
	}
	writeJSON(w, 200, map[string]any{"transcription": json.RawMessage(raw), "translation": result, "audio": audio, "audio_format": "wav", "voice_warning": resp.Header.Get("X-Voice-Warning"), "timestamp": transcript.Timestamp})
}

func handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	usable, _ := countEntries(dict)
	databaseReady := db != nil && db.PingContext(ctx) == nil
	status := 200
	if !databaseReady || usable < expectedMinEntries {
		status = 503
	}
	writeJSON(w, status, map[string]bool{"database_ready": databaseReady, "dictionary_ready": usable >= expectedMinEntries})
}
