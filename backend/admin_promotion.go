package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Select an actual account row only when the legacy role is unambiguous.
const assignSoleAdmin = `INSERT INTO first_admin(singleton,user_id)
    SELECT 1,u.id FROM users AS u WHERE u.role='admin'
    AND NOT EXISTS (SELECT 1 FROM users AS other WHERE other.role='admin' AND other.id<>u.id)
    AND NOT EXISTS (SELECT 1 FROM first_admin WHERE singleton=1)
    ON CONFLICT(singleton) DO NOTHING`

// Older installations recorded roles but not the order administrators were appointed.
func migrateFirstAdmin(database *sql.DB) error {
	_, err := database.Exec(`CREATE TABLE IF NOT EXISTS first_admin (
        singleton INTEGER PRIMARY KEY CHECK(singleton=1), user_id TEXT NOT NULL
    )`)
	if err != nil {
		return fmt.Errorf("create first_admin: %w", err)
	}
	_, err = database.Exec(assignSoleAdmin)
	if err != nil {
		return fmt.Errorf("assign sole admin: %w", err)
	}
	return nil
}

// A trusted operator can identify the original admin on a legacy multi-admin database.
func identifyFirstAdmin(database *sql.DB, email string) error {
	res, err := database.Exec(`INSERT INTO first_admin(singleton,user_id)
        SELECT 1,id FROM users WHERE email=? COLLATE NOCASE AND role='admin'
        AND password_hash!='' AND status='active'
        ON CONFLICT(singleton) DO NOTHING`, email)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return errors.New("first admin already set or account is not an active administrator")
	}
	return nil
}

func grantAdmin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	actor := currentUser(r).ID
	var hash string
	const owner = `SELECT u.password_hash FROM first_admin f JOIN users u ON u.id=f.user_id
        WHERE f.singleton=1 AND u.id=? AND u.role='admin' AND u.status='active'`
	if err := db.QueryRowContext(r.Context(), owner, actor).Scan(&hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 403, "Only the first administrator can grant admin access.")
		} else {
			writeError(w, 503, "Cannot verify administrator.")
		}
		return
	}
	if !allowRate(w, r, "grant-admin:"+actor, 5, 15*time.Minute) {
		return
	}
	var input struct {
		AccountID string `json:"account_id"`
		Password  string `json:"password"`
	}
	if decodeJSON(w, r, &input, 2048) != nil || input.AccountID == "" || len(input.Password) == 0 || len(input.Password) > 72 {
		writeError(w, 400, "Select an account and enter your current password.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil {
		writeError(w, 403, "Password verification failed.")
		return
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, 503, "Could not grant admin access.")
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `UPDATE users SET role='admin',updated_at=CURRENT_TIMESTAMP
        WHERE id=? AND role='member' AND status='active' AND password_hash!='' AND email!=''
        AND (`+owner+`)=?`, input.AccountID, actor, hash)
	if err != nil {
		writeError(w, 503, "Could not grant admin access.")
		return
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		writeError(w, 409, "Account or administrator credentials changed. Refresh and try again.")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=?`, input.AccountID); err != nil {
		writeError(w, 503, "Could not grant admin access.")
		return
	}
	if err = tx.Commit(); err != nil {
		writeError(w, 503, "Could not grant admin access.")
		return
	}
	writeJSON(w, 200, map[string]bool{"granted": true})
}
