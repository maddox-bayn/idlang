package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVoiceUsesDictionaryAndLabelsSubstituteVoice(t *testing.T) {
	old := dictionaryIndex
	defer func() { dictionaryIndex = old }()
	dictionaryIndex = buildDictionaryIndex(dictionary{"places": {"house": {Idoma: "Olé"}}})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/transcribe":
			fmt.Fprint(w, `{"transcription":"house","language":"English"}`)
		case "/synthesize":
			var in map[string]string
			if json.NewDecoder(r.Body).Decode(&in) != nil || in["text"] != "Olé" || in["target_lang"] != "Idoma" {
				t.Errorf("unexpected synthesis input %v", in)
			}
			w.Header().Set("X-Voice-Warning", "English substitute voice")
			w.Header().Set("Content-Type", "audio/wav")
			w.Write([]byte("sample"))
		default:
			t.Errorf("unexpected model call %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	t.Setenv("TRANSLATOR_URL", upstream.URL)
	req := httptest.NewRequest("POST", "/api/pipeline", strings.NewReader("fixture"))
	req.Header.Set("Content-Type", "audio/wav")
	reply := httptest.NewRecorder()
	proxyAudioToTranslator("/pipeline")(reply, req)
	var out struct {
		Translation TranslateResponse
		Warning     string `json:"voice_warning"`
		Audio       []byte
	}
	if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &out) != nil || out.Translation.Source != "dictionary" || out.Translation.Translation != "Olé" || out.Warning != "English substitute voice" || string(out.Audio) != "sample" {
		t.Fatal(reply.Body.String())
	}
}

func TestDictionaryPreservesAllMeaningsAndTone(t *testing.T) {
	old := dictionaryIndex
	defer func() { dictionaryIndex = old }()
	vocabulary, err := loadDictionary("idoma_dictionary_v3.json")
	if err != nil {
		t.Fatal(err)
	}
	dictionaryIndex = buildDictionaryIndex(vocabulary)
	for _, key := range []string{"anú", " ANU\u0301 "} {
		result := lookupDictionary(key, "Idoma", "English")
		if result == nil || !reflect.DeepEqual(append([]string{result.Translation}, result.Alternatives...), []string{"he", "him", "she"}) {
			t.Fatalf("%s: %+v", key, result)
		}
	}
	if dictionaryKey("Olé") == dictionaryKey("ole") {
		t.Fatal("tone distinction lost")
	}
}

func TestLearnerProgressSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idlang.db")
	t.Setenv("DATABASE_PATH", path)
	t.Setenv("TURSO_DATABASE_URL", "")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	t.Setenv("LIBRARY_DIR", t.TempDir())
	var err error
	db, err = openConfiguredDB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	signup := httptest.NewRecorder()
	handleSignup(signup, httptest.NewRequest("POST", "/api/auth/signup", strings.NewReader(`{"username":"restart_learner","email":"restart@example.com","display_name":"Learner","password":"test-pass-12345"}`)))
	if signup.Code != 201 {
		t.Fatal(signup.Body.String())
	}
	var creds credentialsResponse
	if err = json.Unmarshal(signup.Body.Bytes(), &creds); err != nil {
		t.Fatal(err)
	}
	units, err := readCourse(context.Background())
	if err != nil || len(units) == 0 {
		t.Fatal("missing course", err)
	}
	first := units[0]
	answers := map[string]string{}
	for _, q := range first.Lesson.Questions {
		answers[q.ID] = q.CorrectAnswer
	}
	payload, _ := json.Marshal(map[string]any{"track_id": first.Track.ID, "revision": first.Lesson.Revision, "answers": answers})
	req := httptest.NewRequest("POST", "/api/learning/complete-track", bytes.NewReader(payload))
	req.AddCookie(signup.Result().Cookies()[0])
	completed := httptest.NewRecorder()
	requireAuth(handleCompleteLearningTrack)(completed, req)
	if completed.Code != 200 {
		t.Fatal(completed.Body.String())
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openConfiguredDB()
	if err != nil {
		t.Fatal(err)
	}
	db = reopened
	persisted, err := getLearningProfile(creds.User.ID)
	if err != nil || persisted.XPPoints != first.Track.XPReward || !reflect.DeepEqual(persisted.CompletedTracks, []string{first.Track.ID}) {
		t.Fatalf("persisted profile %+v, error %v", persisted, err)
	}
}
