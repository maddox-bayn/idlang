package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCorrectionReviewAndTrainingExport(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	if _, err := db.Exec("UPDATE users SET role='admin' WHERE id='user_ada'"); err != nil {
		t.Fatal(err)
	}
	request := func(handler http.HandlerFunc, method, body, user string, want int) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		if user != "" {
			authenticateTestRequest(t, req, user)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != want {
			t.Fatalf("%d, expected %d: %s", rec.Code, want, rec.Body)
		}
		return rec
	}
	submit := requireAuth(submitCorrection)
	review := requireRole("admin", reviewCorrections)
	export := requireRole("admin", exportTrainingPairs)
	draft := `{"language":"Idoma","input":"Olé","original":"horse","proposed":"house"}`
	request(submit, "POST", draft, "", 401)
	request(submit, "POST", draft, "user_oche", 200)
	request(submit, "POST", draft, "user_oche", 200)
	request(review, "GET", "", "user_oche", 403)
	request(export, "GET", "", "user_oche", 403)
	if rec := request(export, "GET", "", "user_ada", 200); rec.Body.Len() != 0 {
		t.Fatal("pending data exported")
	}
	var rows []correction
	if err := json.Unmarshal(request(review, "GET", "", "user_ada", 200).Body.Bytes(), &rows); err != nil || len(rows) != 4 {
		t.Fatal("expected three candidates and one deduplicated correction", err)
	}
	id := rows[len(rows)-1].ID
	decision := fmt.Sprintf(`{"id":%d,"status":"approved"}`, id)
	request(review, "POST", decision, "user_ada", 200)
	request(review, "POST", decision, "user_ada", 409)
	request(review, "POST", fmt.Sprintf(`{"id":%d,"status":"rejected"}`, rows[0].ID), "user_ada", 200)
	rec := request(export, "GET", "", "user_ada", 200)
	if bytes.Count(rec.Body.Bytes(), []byte("\n")) != 1 {
		t.Fatal(rec.Body)
	}
	var pair map[string]string
	if json.Unmarshal(rec.Body.Bytes(), &pair) != nil || pair["english"] != "house" || pair["idoma"] != "Olé" {
		t.Fatal(rec.Body)
	}
}

func TestChatAndTextShareDictionaryRoute(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	old, first := dictionaryIndex, dictionaryFirst
	defer func() { dictionaryIndex = old; dictionaryFirst = first }()
	dictionaryIndex = buildDictionaryIndex(dictionary{"places": {"house": {Idoma: "Olé"}}})
	dictionaryFirst = true
	if _, err := db.Exec("INSERT INTO messages(id,sender_id,receiver_id,body) VALUES('shared','user_oche','user_ada','house')"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/messages/action", strings.NewReader(`{"id":"shared","action":"translate"}`))
	authenticateTestRequest(t, req, "user_ada")
	chat := httptest.NewRecorder()
	handleMessageAction(chat, req)
	page := httptest.NewRecorder()
	handleTranslate(page, httptest.NewRequest("POST", "/api/translate", strings.NewReader(`{"text":"house"}`)))
	for _, rec := range []*httptest.ResponseRecorder{chat, page} {
		var out TranslateResponse
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Source != "dictionary" || out.Translation != "Olé" {
			t.Fatal(rec.Code, rec.Body)
		}
	}
}
