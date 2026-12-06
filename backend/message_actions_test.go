package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMessageActionsAndChanges(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	_, err := db.Exec("INSERT INTO messages(id,sender_id,receiver_id,body) VALUES('action-test','user_oche','user_ada','Hello')")
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload TranslateRequest
		if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Text != "Hello" || payload.SourceLang != "English" || payload.TargetLang != "Idoma" {
			t.Error("incorrect model input")
		}
		writeJSON(w, 200, map[string]string{"translation": "test output"})
	}))
	defer model.Close()
	t.Setenv("TRANSLATOR_URL", model.URL)
	action := func(user, op string, revision int64, want int) int64 {
		req := httptest.NewRequest("POST", "/api/messages/action", strings.NewReader(fmt.Sprintf(`{"id":"action-test","action":%q,"revision":%d,"body":"Edited text"}`, op, revision)))
		authenticateTestRequest(t, req, user)
		rec := httptest.NewRecorder()
		handleMessageAction(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: %d %s", op, rec.Code, rec.Body)
		}
		var result struct {
			Revision    int64
			Translation string
		}
		json.Unmarshal(rec.Body.Bytes(), &result)
		if op == "translate" && result.Translation != "test output" {
			t.Fatal("missing model output")
		}
		return result.Revision
	}
	action("user_idoko", "pin", 0, 404)
	action("user_ada", "edit", 0, 403)
	action("user_ada", "delete", 0, 403)
	action("user_ada", "translate", 0, 200)
	rev := action("user_ada", "pin", 0, 200)
	action("user_oche", "edit", 0, 409)
	rev = action("user_oche", "edit", rev, 200)
	read := func(query string) []DirectMessageResponse {
		req := httptest.NewRequest("GET", "/api/messages?peer_id=user_oche&"+query, nil)
		authenticateTestRequest(t, req, "user_ada")
		rec := httptest.NewRecorder()
		handleMessages(rec, req)
		var messages []DirectMessageResponse
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &messages) != nil {
			t.Fatal(rec.Body)
		}
		return messages
	}
	if m := read("pinned=1"); len(m) != 1 || m[0].Body != "Edited text" {
		t.Fatal(m)
	}
	action("user_oche", "delete", rev, 200)
	if m := read(fmt.Sprintf("changes_after=%d", rev)); len(m) != 1 || m[0].Body != "" || !m[0].Deleted || m[0].Pinned {
		t.Fatal(m)
	}
	if len(read("pinned=1")) != 0 {
		t.Fatal("deleted pin retained")
	}
}
