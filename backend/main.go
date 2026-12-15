package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const omniRouteURL = "http://localhost:20128/v1/chat/completions"
const model = "groq/llama-3.3-70b-versatile"

type TranslateRequest struct {
	Text       string `json:"text"`
	SourceLang string `json:"source_lang,omitempty"`
	TargetLang string `json:"target_lang,omitempty"`
	Operation  string `json:"operation,omitempty"`
}

type TranslateResponse struct {
	SourceLang      string   `json:"source_lang,omitempty"`
	TargetLang      string   `json:"target_lang,omitempty"`
	TranscribedText string   `json:"transcribed_text,omitempty"`
	Timestamp       string   `json:"timestamp,omitempty"`
	Translation     string   `json:"translation"`
	Explanation     string   `json:"explanation,omitempty"`
	Model           string   `json:"model,omitempty"`
	Source          string   `json:"source,omitempty"`
	Alternatives    []string `json:"alternatives,omitempty"`
	// Warning is forwarded from the Python service when the loaded checkpoint
	// cannot genuinely produce Idoma, so the UI can say so instead of
	// presenting untranslated text as a translation.
	Warning string `json:"warning,omitempty"`
}

type Question struct {
	ID            string   `json:"id"`
	Question      string   `json:"question"`
	Options       []string `json:"options"`
	CorrectAnswer string   `json:"correctAnswer"`
	Translation   string   `json:"translation,omitempty"`
}

type LessonResponse struct {
	AncestorID   string     `json:"ancestorId"`
	AncestorName string     `json:"ancestorName,omitempty"`
	Questions    []Question `json:"questions"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type omniRouteRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type omniRouteResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type dictionary map[string]map[string]WordEntry

type WordEntry struct {
	Idoma   string `json:"idoma"`
	Tone    string `json:"tone,omitempty"`
	POS     string `json:"pos,omitempty"`
	Example string `json:"example,omitempty"`
}

// UnmarshalJSON accepts both dictionary schemas: the v2 object form
// {"idoma": "...", "tone": "..."} and the v1 bare-string form "Adah".
// Without this the v1 fallback file fails to parse and the dictionary
// silently loads as empty.
func (e *WordEntry) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		e.Idoma = s
		return nil
	}

	type wordEntryAlias WordEntry
	var alias wordEntryAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	*e = WordEntry(alias)
	return nil
}

var dict dictionary

// dictSource is the file the loaded dictionary actually came from. /health reports
// it because a category count alone could not distinguish v3 from the fabricated v2
// -- both had 22 -- and a deploy silently serving the wrong file looked healthy for
// as long as nobody translated a word and read the answer closely.
var dictSource string

// dictionaryFirst controls whether an exact dictionary hit short-circuits the
// model. It is on by default, and with idoma_dictionary_v3.json that is the right
// default rather than a trade-off: all 1,225 entries are real and none is a
// placeholder, so a hit is correct by construction.
//
// The file is a union of three sources, merged by data_pipeline/merge_dictionary.py
// so that the tone-marked form always wins: 226 hand-curated tone-marked entries,
// and 1,000 more from the idomaland.org scrape that the curated set never had. Tone
// is meaning-bearing in Idoma ("àkpà" is bridge, "ákpá" is cloud), so where both
// sources have a word the curated form is served and the scraped variant is kept in
// `example` as "also: X".
//
// It earns its place because the fine-tuned checkpoint is dictionary-level. Trained
// on 989 pairs, it approximates words it has seen ("Nmachi" for the reference
// "Nmaochi") and guesses at words it has not -- it answers "onyilo", which means
// *man*, for water. A lookup for a covered word cannot make either mistake, so the
// model is best used for what the dictionary misses.
//
// The fabricated idoma_dictionary_v2.json has been deleted: 109 of its 218 entries
// were the "ụụ" placeholder, and among the rest "òdò" was given for black, day,
// evening, morning, night and red alike. It is deliberately not in the fallback
// chain -- serving it was worse than serving nothing, because a dictionary hit also
// suppresses the model that would otherwise have answered.
var dictionaryFirst = true

func main() {
	if runAdminCommand() {
		return
	}
	var err error
	dictPath := os.Getenv("DICTIONARY_PATH")
	if dictPath == "" {
		dictPath = "idoma_dictionary_v3.json"
	}

	dict, err = loadDictionary(dictPath)
	if err != nil {
		// idoma_dictionary_v2.json is NOT a fallback -- see the note on
		// dictionaryFirst. The only fallback is the small v1 file, whose 26 entries
		// are all real, and it is now a subset of v3 anyway.
		log.Printf("Warning: could not load primary dictionary: %v", err)
		dict, err = loadDictionary("idoma_dictionary.json")
	}
	if err != nil {
		log.Printf("Warning: could not load dictionary fallback: %v", err)
		dict = dictionary{}
		dictSource = "(none)"
	}

	if v := os.Getenv("DICTIONARY_FIRST"); v != "" {
		dictionaryFirst = !strings.EqualFold(v, "false") && v != "0"
	}

	dictionaryIndex = buildDictionaryIndex(dict)
	usable, placeholders := countEntries(dict)
	log.Printf("Loaded %d categories from %s: %d usable entries, %d skipped as placeholders",
		len(dict), dictSource, usable, placeholders)
	if placeholders > 0 {
		log.Printf("Warning: %d dictionary entries are the %q placeholder and will be ignored; "+
			"see data_pipeline/README.md", placeholders, idomaPlaceholder)
	}

	// A fallback that quietly succeeds is the failure mode that actually bit this
	// deploy: DICTIONARY_PATH pointed at a secret file that was never mounted, the
	// chain fell through, and /health went on reporting "healthy" while the model
	// answered words the dictionary was supposed to cover. Say so at the top of the
	// log instead.
	if usable < expectedMinEntries {
		log.Printf("WARNING: only %d usable entries loaded from %s, expected at least %d. "+
			"The primary dictionary probably did not load, so requests that should be "+
			"answered by lookup will fall through to the model. Check DICTIONARY_PATH=%q.",
			usable, dictSource, expectedMinEntries, dictPath)
	}

	if !dictionaryFirst {
		log.Printf("DICTIONARY_FIRST=false: every request goes to the model")
	}

	dbPath := os.Getenv("DATABASE_PATH")
	if dbPath == "" {
		dbPath = "idlang.db"
	}
	db, err = openConfiguredDB()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	if os.Getenv("TURSO_DATABASE_URL") != "" {
		log.Print("Connected to Turso libSQL")
	} else {
		log.Printf("Connected to SQLite at %s", dbPath)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleRoot)
	mux.HandleFunc("/api/language-capabilities", speechCapabilities)
	mux.HandleFunc("/api/speech/play", requireAuth(playTranslation))
	mux.HandleFunc("/api/corrections", requireAuth(submitCorrection))
	mux.HandleFunc("/api/admin/corrections", requireRole("admin", reviewCorrections))
	mux.HandleFunc("/api/admin/training-pairs", requireRole("admin", exportTrainingPairs))
	mux.HandleFunc("/api/translate", translationAccess(true, handleTranslate))
	mux.HandleFunc("/api/translation/access", handleTranslationAccess)
	mux.HandleFunc("/api/admin/curriculum", requireRole("admin", editCourse))
	mux.HandleFunc("/api/admin/challenges", requireRole("admin", reviewTasks))
	mux.HandleFunc("/api/learning/curriculum", requireAuth(courseCatalog))
	mux.HandleFunc("/api/learning/challenges", requireAuth(learnerTasks))
	mux.HandleFunc("/api/admin/overview", requireRole("admin", handleAdminOverview))
	mux.HandleFunc("/api/admin/activity", requireRole("admin", handleAdminActivity))
	mux.HandleFunc("/api/admin/grant", requireRole("admin", grantAdmin))
	mux.HandleFunc("/api/admin/users", requireRole("admin", handleAdminUsers))
	mux.HandleFunc("/api/admin/library", requireRole("admin", handleAdminLibrary))
	mux.HandleFunc("/api/generate-lesson", handleGenerateLesson)
	mux.HandleFunc("/api/transcribe", translationAccess(false, proxyAudioToTranslator("/transcribe")))
	mux.HandleFunc("/api/pipeline", translationAccess(true, proxyAudioToTranslator("/pipeline")))
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/ready", handleReady)

	// --- Auth. Identity is established here and nowhere else. ---
	mux.HandleFunc("/api/auth/signup", handleSignup)
	mux.HandleFunc("/api/auth/forgot-password", handleForgotPassword)
	mux.HandleFunc("/api/auth/reset-password", handleResetPassword)
	mux.HandleFunc("/api/auth/login", handleLogin)
	mux.HandleFunc("/api/auth/logout", handleLogout)
	mux.HandleFunc("/api/auth/me", withUser(handleMe))
	mux.HandleFunc("/api/auth/password", requireAuth(handleChangePassword))

	// --- Profiles ---
	mux.HandleFunc("/api/profile", withUser(handleProfile))
	mux.HandleFunc("/api/profile/", withUser(handleProfile))
	mux.HandleFunc("/api/profile/update", requireAuth(handleUpdateProfile))
	mux.HandleFunc("/api/profile/avatar", requireAuth(handleUploadAvatar))
	mux.HandleFunc("/api/users/search", requireAuth(handleSearchUsers))

	// --- Social feed ---
	mux.HandleFunc("/api/posts", withUser(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handleGetPosts(w, r)
		case http.MethodPost:
			requireAuth(handleCreatePost)(w, r)
		default:
			methodNotAllowed(w, "GET, POST")
		}
	}))
	mux.HandleFunc("/api/posts/", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/posts/"), "/"), "/") {
			handlePostEngagement(w, r)
			return
		}
		handleDeletePost(w, r)
	}))
	mux.HandleFunc("/api/restore-post-media/", requireAuth(restorePostMedia))
	mux.HandleFunc("/api/feed/prompt", requireAuth(handleFeedPrompt))
	mux.HandleFunc("/api/saved", requireAuth(handleSavedItems))
	mux.HandleFunc("/api/connections", requireAuth(handleConnections))
	mux.HandleFunc("/api/messages", withUser(handleMessages))
	mux.HandleFunc("/api/messages/action", withUser(handleMessageAction))
	mux.HandleFunc("/api/messages/read", withUser(handleMarkMessagesRead))

	// --- Learning ---
	mux.HandleFunc("/api/learning/tracks", requireAuth(handleGetLearningTracks))
	mux.HandleFunc("/api/learning/complete-track", requireAuth(handleCompleteLearningTrack))
	mux.HandleFunc("/api/learning/daily", requireAuth(handleGetDailyPractice))
	mux.HandleFunc("/api/learning/practice", requireAuth(handleCompleteDailyPractice))

	// --- E-Library. Files are streamed through a handler, never a static
	// FileServer, so type, disposition and visibility are controlled. ---
	mux.HandleFunc("/api/store/checkout", requireAuth(bookCheckout))
	mux.HandleFunc("/api/store/verify", requireAuth(bookVerify))
	mux.HandleFunc("/api/store/webhook", bookWebhook)
	mux.HandleFunc("/api/library", withUser(handleLibrary))
	mux.HandleFunc("/api/library/", withUser(handleLibraryByID))
	mux.HandleFunc("/api/books", withUser(handleBooks))
	mux.HandleFunc("/api/books/", withUser(handleLibraryByID))

	// Uploaded post media. Extension allowlist + nosniff: an uploaded .svg or
	// .html can no longer execute same-origin.
	os.MkdirAll("uploads", 0755)
	mux.HandleFunc("/uploads/", handleUploadedFile)

	handler := corsMiddleware(mux)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Idlang backend listening on :%s", port)
	server := &http.Server{Addr: ":" + port, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 150 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	go runFeedVideoWorker()
	log.Fatal(server.ListenAndServe())
}

func translatorBaseURL() string {
	if u := os.Getenv("TRANSLATOR_URL"); u != "" {
		return u
	}
	return "http://localhost:5005"
}

// expectedMinEntries is a floor on the entry count of a correctly deployed
// dictionary. idoma_dictionary_v3.json carries 1,225; the v1 fallback carries 26, so
// anything near or below that floor means the primary file did not load.
//
// The floor sits well under 1,225 so that hand-editing entries out of the dictionary
// does not trip the warning, but well over the 226 the file held before the
// idomaland.org corpus was merged in -- so a stale image or a half-applied deploy is
// still caught rather than reported healthy.
const expectedMinEntries = 1000

// handleRoot answers the bare URL. This is registered on "/" purely so that opening
// the service in a browser explains what it is: with only /api/* and /health
// registered, ServeMux answered the root with Go's bare "404 page not found", which
// reads as a dead deploy even while every real endpoint is up.
//
// "/" in ServeMux is the catch-all pattern, matching every path no other pattern
// claims, so genuinely unknown paths must still 404 -- otherwise a typo like
// /api/translte would return this banner with status 200 and the caller would never
// learn the route was wrong.
func handleRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.URL.Path != "/" {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]any{
			"error": fmt.Sprintf("No such endpoint: %s", r.URL.Path),
			"endpoints": []string{
				"GET /health", "POST /api/translate", "POST /api/transcribe",
				"POST /api/pipeline", "POST /api/generate-lesson",
			},
		})
		return
	}

	json.NewEncoder(w).Encode(map[string]any{
		"service": "idlang-backend",
		"status":  "ok",
		"description": "English <-> Idoma translation API. Dictionary-first: an exact " +
			"hit in the curated Idoma dictionary is served directly, and only what the " +
			"dictionary misses is routed to the neural model.",
		"endpoints": map[string]string{
			"GET /health":                 "readiness, dictionary source and entry counts",
			"GET /api/translation/access": "establish/check a guest translation trial",
			"POST /api/translate":         `{"text","source_lang","target_lang"}`,
			"POST /api/transcribe":        "multipart audio -> text",
			"POST /api/pipeline":          "multipart audio -> text -> translation -> speech",
			"POST /api/generate-lesson":   `{"ancestorId"}`,
		},
		"example": `curl -c cookies.txt $URL/api/translation/access && curl -b cookies.txt -X POST $URL/api/translate -H 'Content-Type: application/json' ` +
			`-d '{"text":"house","source_lang":"English","target_lang":"Idoma"}'`,
	})
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	usable, placeholders := countEntries(dict)

	// The old payload reported only len(dict), and v2 and v3 both had 22 categories
	// -- so the number that was supposed to prove the deploy was correct was exactly
	// the number that could not tell the two files apart. Report the source and the
	// entry counts, which can.
	status := "healthy"
	if usable < expectedMinEntries {
		status = "degraded"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":              status,
		"service":             "idlang-backend",
		"dictionary":          len(dict),
		"dictionary_source":   dictSource,
		"dictionary_entries":  usable,
		"dictionary_skipped":  placeholders,
		"dictionary_first":    dictionaryFirst,
		"translator_upstream": translatorBaseURL(),
	})
}

// proxyAudioToTranslator streams multipart audio uploads through to the Python
// translator service. The frontend calls /api/transcribe and /api/pipeline, so
// these must exist on the Go backend or Speech and Full Pipeline modes 404.
func proxyAudioToTranslator(upstreamPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}

		contentType := r.Header.Get("Content-Type")
		if contentType == "" {
			http.Error(w, `{"error":"Content-Type is required"}`, http.StatusBadRequest)
			return
		}

		const maxAudioBytes = 10 << 20
		if r.ContentLength > maxAudioBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "Audio must be 10 MiB or smaller.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAudioBytes)

		// Audio + model inference is slow; allow well beyond the text timeout.
		client := &http.Client{Timeout: 120 * time.Second}
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		path := upstreamPath
		if path == "/pipeline" {
			path = "/transcribe"
		}
		upstream := translatorBaseURL() + path

		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, upstream, r.Body)
		if err != nil {
			http.Error(w, `{"error":"Failed to build upstream request"}`, http.StatusInternalServerError)
			return
		}
		req.Header.Set("Content-Type", contentType)

		resp, err := client.Do(req)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "Audio must be 10 MiB or smaller.")
				return
			}
			log.Printf("translator %s unavailable: %v", upstreamPath, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "Translator service unavailable. Ensure the Python service is running.",
			})
			return
		}
		defer resp.Body.Close()

		if upstreamPath == "/pipeline" && resp.StatusCode == 200 {
			finishVoiceTranslation(w, r, resp.Body)
			return
		}
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		if _, err := io.Copy(w, resp.Body); err != nil {
			log.Printf("proxy %s copy failed: %v", upstreamPath, err)
		}
	}
}

// countEntries reports how many dictionary entries are usable and how many are
// the placeholder, so the count is visible in the startup log rather than only
// discoverable by translating a word and getting nonsense back.
func countEntries(d dictionary) (usable, placeholders int) {
	for _, words := range d {
		for _, entry := range words {
			if usableEntry(entry) {
				usable++
			} else {
				placeholders++
			}
		}
	}
	return usable, placeholders
}

func loadDictionary(path string) (dictionary, error) {
	candidates := []string{
		path,
		filepath.Join("backend", path),
		filepath.Join("..", "backend", path),
	}

	for _, candidate := range candidates {
		f, err := os.Open(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("open %s: %w", candidate, err)
		}

		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", candidate, err)
		}

		var d dictionary
		if err := json.Unmarshal(data, &d); err != nil {
			return nil, fmt.Errorf("parse %s: %w", candidate, err)
		}

		log.Printf("Loaded dictionary from %s", candidate)
		dictSource = candidate
		return d, nil
	}

	return nil, fmt.Errorf("dictionary file %q not found", path)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		stateChanging := r.Method == http.MethodPost || r.Method == http.MethodPatch ||
			r.Method == http.MethodPut || r.Method == http.MethodDelete

		// CSRF gate. A cross-site form POST carries an Origin that we did not
		// allow, and browsers will not let the attacker read the response --
		// but the mutation would still happen. Reject it before dispatch.
		if stateChanging && origin != "" && !originAllowed(r, origin) {
			writeError(w, http.StatusForbidden, "Origin not allowed.")
			return
		}

		if origin != "" && originAllowed(r, origin) {
			// Echo the origin rather than "*": credentials and "*" are
			// mutually exclusive.
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, X-Requested-With")
			w.Header().Set("Access-Control-Max-Age", "600")
		} else if origin == "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, X-Requested-With")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// allowedOrigins is configured with ALLOWED_ORIGINS (comma separated). Requests
// with no Origin header (same-origin navigation, curl, health checks) are
// always permitted; cross-origin browser requests must match.
func allowedOrigins() []string {
	raw := os.Getenv("ALLOWED_ORIGINS")
	if strings.TrimSpace(raw) == "" {
		return []string{"http://localhost:5173", "http://127.0.0.1:5173"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimRight(strings.TrimSpace(p), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func originAllowed(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	// Same host, any scheme (the reverse-proxy case).
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, allowed := range allowedOrigins() {
		if strings.EqualFold(strings.TrimRight(allowed, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

// handleUploadedFile serves post media. Extensions are allowlisted so an
// uploaded .html or .svg cannot execute on this origin.
func handleUploadedFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		methodNotAllowed(w, "GET, HEAD")
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, "/uploads/")
	rel = strings.Trim(rel, "/")
	if rel == "" || strings.Contains(rel, "..") || strings.Contains(rel, `\`) {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}

	ext := strings.ToLower(filepath.Ext(rel))
	if !allowedUploadExt[ext] {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}

	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}

	if strings.HasPrefix(rel, "avatars/db-") {
		serveAvatar(w, r, strings.TrimPrefix(rel, "avatars/"))
		return
	}
	if strings.HasPrefix(rel, "media/db-") {
		servePostMedia(w, r, strings.TrimPrefix(rel, "media/"))
		return
	}

	full := filepath.Join("uploads", clean)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "public, max-age=86400")

	if ct := contentTypeForExt(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeFile(w, r, full)
}

func contentTypeForExt(ext string) string {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".mp3":
		return "audio/mpeg"
	case ".ogg":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".m4a":
		return "audio/mp4"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	return ""
}

const linguisticRules = `LINGUISTIC GUARDRAILS — Idoma Language Rules:

1. Tone Enforcement: Apply diacritics precisely as provided in the dictionary. Tone differentiates meaning in Idoma (e.g., "àkpà" = bridge, "ákpá" = cloud).

2. Initial Vowel Rule: All native Idoma nouns begin with a vowel sound. Do not generate native nouns starting with a consonant.

3. Borrowed Nouns: If translating a modern or foreign word starting with a consonant, prepend a vowel to simulate mother-tongue phonology (e.g., "James" → "Ijamisi", "table" → "iteburu").

4. Pluralization: Do NOT use English inflectional suffixes (like adding 's'). Pluralize using:
   - Prefix "áá" (e.g., "Obá" → "Ááòbá")
   - Reduplication (e.g., "Ékpà" → "ékpà ékpà")
   - Quantifiers or number determiners after the noun (e.g., "òlé éyè" = one house, "òlé wùné" = many houses)

5. Noun Formation: No native Idoma noun begins with a consonant. No zero morphemes for singular/plural.

6. Scope: Focus strictly on authentic Idoma dialects of Benue State, Nigeria. Exclude Igede and Igbo (Obi).`

func buildResourceContext() string {
	var buf bytes.Buffer
	buf.WriteString("INJECTED VOCABULARY RESOURCES (verified Idoma dictionary):\n\n")
	for category, words := range dict {
		buf.WriteString(fmt.Sprintf("--- %s ---\n", category))
		for english, entry := range words {
			if entry.POS != "" {
				buf.WriteString(fmt.Sprintf("[%s] %s -> %s", entry.POS, english, entry.Idoma))
			} else {
				buf.WriteString(fmt.Sprintf("%s -> %s", english, entry.Idoma))
			}
			if entry.Example != "" {
				buf.WriteString(fmt.Sprintf("  Example: %s", entry.Example))
			}
			buf.WriteString("\n")
		}
		buf.WriteString("\n")
	}
	return buf.String()
}

func buildSystemPrompt() string {
	return `You are the OmniRoute language processing engine for Idlang. Your translations must strictly adhere to the phonological and grammatical rules of the Idoma language.

` + linguisticRules + `

Execution:
- Base all output exclusively on the provided injected JSON vocabulary resources.
- If a requested word falls outside the scope of the provided dictionary, output the fallback string: "Missing from Idlang archives."`
}

func handleTranslate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req TranslateRequest
	if err := decodeJSON(w, r, &req, 32<<10); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "Request body exceeds 32 KiB.")
			return
		}
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	req.Text = strings.TrimSpace(req.Text)
	if utf8.RuneCountInString(req.Text) > 4000 {
		writeError(w, http.StatusRequestEntityTooLarge, "Text must be 4,000 characters or fewer.")
		return
	}
	if req.Text == "" {
		http.Error(w, `{"error":"Text is required"}`, http.StatusBadRequest)
		return
	}

	// Set defaults
	if req.SourceLang == "" {
		req.SourceLang = "English"
	}
	if req.TargetLang == "" {
		if req.SourceLang == "English" {
			req.TargetLang = "Idoma"
		} else {
			req.TargetLang = "English"
		}
	}

	if req.SourceLang == "English" && req.TargetLang == "Nigerian Pidgin" {
		result, err := callPythonNMT(r.Context(), req.Text, req.SourceLang, req.TargetLang)
		if err != nil || strings.TrimSpace(result.Translation) == "" {
			writeError(w, 503, "Nigerian Pidgin translation unavailable.")
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if (req.SourceLang != "English" && req.SourceLang != "Idoma") || (req.TargetLang != "English" && req.TargetLang != "Idoma") || req.SourceLang == req.TargetLang {
		writeError(w, http.StatusBadRequest, "Choose English to Idoma or Idoma to English.")
		return
	}

	result, err := resolveTranslation(r.Context(), req.Text, req.SourceLang, req.TargetLang)
	if err != nil {
		writeError(w, 503, "Translation service is unavailable. Please try again.")
		return
	}
	writeJSON(w, 200, result)
}

func resolveTranslation(ctx context.Context, text, source, target string) (*TranslateResponse, error) {
	if dictionaryFirst {
		if result := lookupDictionary(text, source, target); result != nil {
			return result, nil
		}
	}
	result, err := callPythonNMT(ctx, text, source, target)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.Translation) == "" {
		return nil, errors.New("empty model translation")
	}
	return result, nil
}

// idomaPlaceholder is the filler that filled half of the deleted
// idoma_dictionary_v2.json: 109 of its 218 entries mapped to this single string,
// including bird, monkey, elephant, sleep, work, buy, sell, white, green, blue,
// yellow and brown. Returning it as a translation is worse than returning nothing,
// and because the dictionary is consulted before the model it also suppressed the
// real translation. Entries containing it are treated as absent.
//
// The check stays after v2's deletion: it is the guard that keeps a regenerated or
// hand-edited dictionary from reintroducing the same failure silently.
const idomaPlaceholder = "ụụ"

func usableEntry(entry WordEntry) bool {
	idoma := strings.TrimSpace(entry.Idoma)
	return idoma != "" && !strings.Contains(idoma, idomaPlaceholder)
}

// lookupDictionary resolves an exact match from the bundled dictionary.
//
// The dictionary is keyed by English, so direction matters. English -> Idoma
// matches the keys and returns the Idoma form; Idoma -> English matches the
// Idoma forms and returns the English key. The previous version ignored
// direction entirely, so an Idoma -> English request for "water" matched the
// English key and answered "Ennkpo" — the source language's own word.
func lookupDictionary(text, sourceLang, targetLang string) *TranslateResponse {
	index := dictionaryIndex.forward
	if sourceLang == "Idoma" {
		index = dictionaryIndex.reverse
	}
	hits := index[dictionaryKey(text)]
	if len(hits) == 0 {
		return nil
	}
	first := hits[0]
	result := &TranslateResponse{SourceLang: sourceLang, TargetLang: targetLang, Source: "dictionary", Translation: first.word, Explanation: first.description}
	for _, hit := range hits[1:] {
		result.Alternatives = append(result.Alternatives, hit.word)
	}
	return result
}

// Keep cold inference requests from consuming unlimited gateway resources.
// Each gateway replica has its own admission budget.
var nmtSlots = make(chan struct{}, 8)

func callPythonNMT(ctx context.Context, text, sourceLang, targetLang string) (*TranslateResponse, error) {
	select {
	case nmtSlots <- struct{}{}:
		defer func() { <-nmtSlots }()
	default:
		return nil, errors.New("translator at capacity")
	}

	translatorURL := translatorBaseURL()

	type PythonRequest struct {
		Text       string `json:"text"`
		SourceLang string `json:"source_lang"`
		TargetLang string `json:"target_lang,omitempty"`
	}

	reqBody := PythonRequest{
		Text:       text,
		SourceLang: sourceLang,
		TargetLang: targetLang,
	}
	b, _ := json.Marshal(&reqBody)

	// A warm ZeroGPU Space answers in ~1.5s, but it sleeps when idle and the next
	// request pays for the container start plus a GPU allocation -- far longer than
	// 15s. That timeout turned every first-request-after-idle into
	// "translator service unavailable", which reads as an outage rather than a
	// cold start.
	client := &http.Client{Timeout: 90 * time.Second}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/translate", translatorURL), bytes.NewBuffer(b))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("translator service unavailable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Upstream error bodies can contain user text and must stay out of logs.
		return nil, fmt.Errorf("translator error: status %d", resp.StatusCode)
	}

	type PythonResponse struct {
		Translation string `json:"translation"`
		Model       string `json:"model,omitempty"`

		Warning string `json:"warning,omitempty"`
	}

	var pr PythonResponse
	const maxResponse = 128 << 10
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxResponse {
		return nil, errors.New("translator response exceeds size limit")
	}
	if err := json.Unmarshal(payload, &pr); err != nil {
		return nil, err
	}

	return &TranslateResponse{
		SourceLang: sourceLang, TargetLang: targetLang,
		Translation: pr.Translation,
		Model:       pr.Model,
		Source:      "model",
		Warning:     pr.Warning,
		Explanation: "Model translation",
	}, nil
}

func callOmniRouteTranslate(text, resourceContext string) (*TranslateResponse, error) {
	prompt := fmt.Sprintf(`Translate the following text into the appropriate language.

Text: "%s"

%s

Respond with valid JSON only (no markdown, no preamble) in this exact shape:
{"translation": "the translation here", "explanation": "brief note referencing the dictionary entry, or 'Missing from Idlang archives' if not found"}

IMPORTANT: If you cannot find the word or phrase in the injected vocabulary resources above, you MUST set the translation field to exactly "Missing from Idlang archives." Do not guess or invent words.`, text, resourceContext)

	body := omniRouteRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: buildSystemPrompt()},
			{Role: "user", Content: prompt},
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(omniRouteURL, "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("omniRoute request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("omniRoute status %d: %s", resp.StatusCode, string(respBody))
	}

	var omniResp omniRouteResponse
	if err := json.Unmarshal(respBody, &omniResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}

	if len(omniResp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	raw := []byte(omniResp.Choices[0].Message.Content)
	raw = bytes.TrimSpace(raw)
	raw = bytes.TrimPrefix(raw, []byte("```json"))
	raw = bytes.TrimPrefix(raw, []byte("```"))
	raw = bytes.TrimSuffix(raw, []byte("```"))
	raw = bytes.TrimSpace(raw)

	var result TranslateResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w (content: %s)", err, string(raw))
	}

	return &result, nil
}

func handleGenerateLesson(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AncestorID string `json:"ancestorId"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	lesson := &LessonResponse{
		AncestorID: req.AncestorID,
		Questions:  generateLessonQuestions(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(lesson)
}

func generateLessonQuestions() []Question {
	return []Question{
		{ID: "q1", Question: "What is the Idoma word for 'ancestor'?", Options: []string{"Ekwu", "Ekwu", "Alekwu", "Ogiri"}, CorrectAnswer: "Ekwu", Translation: "Ekwu — ancestor or elder in Idoma"},
		{ID: "q2", Question: "What does 'Ole' mean in Idoma?", Options: []string{"Spirit", "Family tree", "Warrior", "King"}, CorrectAnswer: "Family tree", Translation: "Ole — the family tree or lineage"},
		{ID: "q3", Question: "How do you say 'Our ancestor' in Idoma?", Options: []string{"Ekwu wa che", "Ekwu oma", "Oche wa", "Alekwu ka"}, CorrectAnswer: "Ekwu wa che", Translation: "'Ekwu wa che' — 'Our ancestor'"},
		{ID: "q4", Question: "Which Idoma word means 'spirit guardian'?", Options: []string{"Ekwu", "Onyonu", "Alekwu", "Ogiri"}, CorrectAnswer: "Alekwu", Translation: "Alekwu — spirit or guardian deity"},
		{ID: "q5", Question: "What is the Idoma word for 'water'?", Options: []string{"ēnyi", "ēchō", "Olà", "ōchi"}, CorrectAnswer: "ēnyi", Translation: "ēnyi — water"},
	}
}
