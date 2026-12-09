package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

//go:embed data/otukpo_review.json
var otukpoCandidates []byte

func migrateCorrections(database *sql.DB) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS translation_corrections (
 id INTEGER PRIMARY KEY, submitter TEXT NOT NULL, source_lang TEXT NOT NULL, source_text TEXT NOT NULL,
 original TEXT NOT NULL, proposed TEXT NOT NULL, provenance TEXT NOT NULL, model TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved','rejected')),
 reviewer TEXT, reviewed_at TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE(submitter,source_lang,source_text,original,proposed))`)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`CREATE VIEW IF NOT EXISTS approved_training_pairs AS SELECT DISTINCT
 CASE source_lang WHEN 'English' THEN source_text ELSE proposed END AS english,
 CASE source_lang WHEN 'Idoma' THEN source_text ELSE proposed END AS idoma
 FROM translation_corrections WHERE status='approved'`)
	if err != nil {
		return err
	}
	var seeds []struct{ English, Idoma, Source, Dialect, Note string }
	if err = json.Unmarshal(otukpoCandidates, &seeds); err != nil {
		return err
	}
	for _, s := range seeds {
		_, err = tx.Exec(`INSERT OR IGNORE INTO translation_corrections(submitter,source_lang,source_text,original,proposed,provenance)
 VALUES('contributor:inansco','English',?,'',?,?)`, s.English, s.Idoma, "Inansco · ebf410c · "+s.Dialect+" · "+s.Note)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type correction struct {
	ID         int64  `json:"id"`
	Language   string `json:"language"`
	Input      string `json:"input"`
	Original   string `json:"original"`
	Proposed   string `json:"proposed"`
	Model      string `json:"model"`
	Provenance string `json:"provenance"`
}

func submitCorrection(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	user := currentUser(r)
	if !allowRate(w, r, "correction:"+user.ID, 60, time.Hour) {
		return
	}
	var c correction
	if decodeJSON(w, r, &c, 128<<10) != nil || (c.Language != "English" && c.Language != "Idoma") {
		writeError(w, 400, "Invalid correction.")
		return
	}
	for _, v := range []*string{&c.Input, &c.Original, &c.Proposed} {
		*v = norm.NFC.String(strings.TrimSpace(*v))
		if *v == "" || utf8.RuneCountInString(*v) > 5000 {
			writeError(w, 400, "Enter text of 1 to 5000 characters.")
			return
		}
	}
	if c.Proposed == c.Original || len(c.Model) > 256 {
		writeError(w, 400, "Enter a different translation.")
		return
	}
	_, err := db.ExecContext(r.Context(), `INSERT INTO translation_corrections(submitter,source_lang,source_text,original,proposed,provenance,model)
 VALUES(?,?,?,?,?,'User correction',?) ON CONFLICT(submitter,source_lang,source_text,original,proposed) DO NOTHING`, user.ID, c.Language, c.Input, c.Original, c.Proposed, c.Model)
	if err != nil {
		writeError(w, 503, "Could not submit the correction.")
		return
	}
	writeJSON(w, 200, map[string]bool{"received": true})
}

func reviewCorrections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == "GET" {
		rows, err := db.QueryContext(r.Context(), `SELECT id,source_lang,source_text,original,proposed,model,provenance FROM translation_corrections WHERE status='pending' ORDER BY id LIMIT 50`)
		if err != nil {
			writeError(w, 503, "Review queue unavailable.")
			return
		}
		defer rows.Close()
		items := []correction{}
		for rows.Next() {
			var c correction
			if rows.Scan(&c.ID, &c.Language, &c.Input, &c.Original, &c.Proposed, &c.Model, &c.Provenance) != nil {
				writeError(w, 503, "Could not read correction.")
				return
			}
			items = append(items, c)
		}
		if rows.Err() != nil {
			writeError(w, 503, "Could not finish loading corrections.")
			return
		}
		writeJSON(w, 200, items)
		return
	}
	if r.Method != "POST" {
		methodNotAllowed(w, "GET, POST")
		return
	}
	var decision struct {
		ID     int64
		Status string
	}
	if decodeJSON(w, r, &decision, 1024) != nil || (decision.Status != "approved" && decision.Status != "rejected") {
		writeError(w, 400, "Invalid review decision.")
		return
	}
	res, err := db.ExecContext(r.Context(), "UPDATE translation_corrections SET status=?,reviewer=?,reviewed_at=CURRENT_TIMESTAMP WHERE id=? AND status='pending'", decision.Status, currentUser(r).ID, decision.ID)
	if err != nil {
		writeError(w, 503, "Could not save the review.")
		return
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		writeError(w, 409, "This correction is no longer pending. Refresh the queue.")
		return
	}
	writeJSON(w, 200, map[string]string{"status": decision.Status})
}

func exportTrainingPairs(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		methodNotAllowed(w, "GET")
		return
	}
	rows, err := db.QueryContext(r.Context(), "SELECT english,idoma FROM approved_training_pairs ORDER BY english,idoma")
	if err != nil {
		writeError(w, 503, "Training export unavailable.")
		return
	}
	defer rows.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="approved-idoma-pairs.jsonl"`)
	enc := json.NewEncoder(w)
	for rows.Next() {
		var en, idu string
		if rows.Scan(&en, &idu) != nil || enc.Encode(map[string]string{"english": en, "idoma": idu, "source": "admin-reviewed"}) != nil {
			panic(http.ErrAbortHandler)
		}
	}
	if rows.Err() != nil {
		panic(http.ErrAbortHandler)
	}
}
