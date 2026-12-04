package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestResetSingleUseExpiryAndRevocation(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	const email = "reset-test@example.org"
	if _, err := db.Exec("UPDATE users SET email=?, password_hash='prior' WHERE id='user_oche'", email); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	issue := func() string {
		t.Helper()
		token, err := issueReset(ctx, email)
		if err != nil || len(token) != 64 {
			t.Fatal("issue reset", err)
		}
		return token
	}
	submit := func(token string) int {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"token": token, "password": "my new test password"})
		w := httptest.NewRecorder()
		handleResetPassword(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
		return w.Code
	}
	token := issue()
	if hidden, err := issueReset(ctx, "unknown@example.org"); hidden != "" || err != nil {
		t.Fatal("unknown account")
	}
	if again, err := issueReset(ctx, email); again != "" || err != nil {
		t.Fatal("resend cooldown")
	}
	if _, err := db.Exec("UPDATE password_resets SET expires=?, issued=0", time.Now().Unix()-1); err != nil {
		t.Fatal(err)
	}
	if submit(token) != 400 {
		t.Fatal("expired token accepted")
	}
	token = issue()
	if _, err := db.Exec("UPDATE users SET password_hash='changed' WHERE id='user_oche'"); err != nil {
		t.Fatal(err)
	}
	if submit(token) != 400 {
		t.Fatal("superseded password accepted")
	}
	if _, err := db.Exec("UPDATE password_resets SET issued=0"); err != nil {
		t.Fatal(err)
	}
	token = issue()
	authenticateTestRequest(t, httptest.NewRequest("GET", "/", nil), "user_oche")
	if status := submit(token); status != 200 {
		t.Fatalf("reset status %d", status)
	}
	if submit(token) != 400 {
		t.Fatal("replay accepted")
	}
	var count int
	var hash string
	if err := db.QueryRow("SELECT count(*) FROM sessions WHERE user_id='user_oche'").Scan(&count); err != nil || count != 0 {
		t.Fatal("sessions remained", err)
	}
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id='user_oche'").Scan(&hash); err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte("my new test password")) != nil {
		t.Fatal("password update failed", err)
	}
}
