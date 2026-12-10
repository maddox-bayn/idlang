package main

import (
	"golang.org/x/crypto/bcrypt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFirstAdminMustReauthenticateToPromote(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	hash, err := bcrypt.GenerateFromPassword([]byte("first admin password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE users SET email=username||'@example.test',password_hash=?,role='member' WHERE id IN ('user_oche','user_ada')`, string(hash))
	if err != nil {
		t.Fatal(err)
	}
	if err := promoteAdmin(db, "oche@example.test"); err != nil {
		t.Fatal(err)
	}
	request := func(actor, password string) int {
		req := httptest.NewRequest("POST", "/api/admin/grant", strings.NewReader(`{"account_id":"user_ada","password":"`+password+`"}`))
		if actor != "" {
			authenticateTestRequest(t, req, actor)
		}
		rec := httptest.NewRecorder()
		requireRole("admin", grantAdmin)(rec, req)
		return rec.Code
	}
	for _, tc := range []struct {
		actor, password string
		expected        int
	}{
		{"", "first admin password", 401}, {"user_ada", "first admin password", 403},
		{"user_oche", "wrong", 403}, {"user_oche", "first admin password", 200},
	} {
		if got := request(tc.actor, tc.password); got != tc.expected {
			t.Fatalf("actor %q got %d, want %d", tc.actor, got, tc.expected)
		}
	}
	var sessions int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions WHERE user_id='user_ada'").Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("sessions %d: %v", sessions, err)
	}
	if got := request("user_ada", "first admin password"); got != 403 {
		t.Fatalf("second admin could authorize: %d", got)
	}
	if err := identifyFirstAdmin(db, "ada@example.test"); err == nil {
		t.Fatal("reassigned first admin")
	}
	if _, err := db.Exec("DELETE FROM first_admin"); err != nil {
		t.Fatal(err)
	}
	if err := migrateFirstAdmin(db); err != nil {
		t.Fatal(err)
	}
	if got := request("user_oche", "first admin password"); got != 403 {
		t.Fatalf("ambiguous migration: %d", got)
	}
	if err := identifyFirstAdmin(db, "oche@example.test"); err != nil {
		t.Fatal(err)
	}
}
