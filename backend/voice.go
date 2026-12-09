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
	out := map[string]any{"transcription": json.RawMessage(raw), "translation": result, "timestamp": transcript.Timestamp}
	audio, err := synthesize(r.Context(), result.Translation, target)
	if err != nil {
		out["voice_warning"] = "Translation ready. Speech playback is unavailable."
	} else {
		out["audio"] = audio
		out["audio_format"] = "wav"
	}
	writeJSON(w, 200, out)
}

func synthesize(ctx context.Context, text, target string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]string{"text": text, "target_lang": target})
	req, err := http.NewRequestWithContext(ctx, "POST", translatorBaseURL()+"/synthesize", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("X-Voice-Warning") != "" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "audio/") {
		return nil, errors.New("target voice unavailable")
	}
	audio, err := readLimited(resp.Body, 16<<20)
	if err != nil || len(audio) == 0 {
		return nil, errors.New("invalid audio")
	}
	return audio, nil
}

func playTranslation(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	if !allowRate(w, r, "play:"+currentUser(r).ID, 120, time.Hour) {
		return
	}
	var p struct {
		Text   string
		Target string
	}
	if decodeJSON(w, r, &p, 32<<10) != nil || (p.Target != "English" && p.Target != "Idoma" && p.Target != "Nigerian Pidgin") || strings.TrimSpace(p.Text) == "" || utf8.RuneCountInString(p.Text) > 5000 {
		writeError(w, 400, "Invalid playback request.")
		return
	}
	audio, err := synthesize(r.Context(), p.Text, p.Target)
	if err != nil {
		writeError(w, 503, "Translation ready. Audio is unavailable. Try playback again later.")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(audio)
}

func speechCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		methodNotAllowed(w, "GET")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", translatorBaseURL()+"/language-capabilities", nil)
	if err == nil {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			var caps map[string]struct {
				Translation bool `json:"translation"`
				Recognition bool `json:"recognition"`
				Playback    bool `json:"playback"`
			}
			if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&caps) == nil && len(caps) > 0 {
				writeJSON(w, 200, caps)
				return
			}
		}
	}
	writeError(w, 503, "Speech readiness is unavailable.")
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
