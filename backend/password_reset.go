package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func migratePasswordResets(d *sql.DB) error {
	_, err := d.Exec(`CREATE TABLE IF NOT EXISTS password_resets(user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, token_hash TEXT UNIQUE NOT NULL, password_version TEXT NOT NULL, expires INTEGER NOT NULL, issued INTEGER NOT NULL)`)
	return err
}

func resetDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func issueReset(ctx context.Context, email string) (string, error) {
	var id, version string
	err := db.QueryRowContext(ctx, `SELECT id,password_hash FROM users WHERE email=? COLLATE NOCASE AND status='active' AND password_hash IS NOT NULL`, email).Scan(&id, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var raw [32]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	now := time.Now().Unix()
	res, err := db.ExecContext(ctx, `INSERT INTO password_resets(user_id,token_hash,password_version,expires,issued) VALUES(?,?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET token_hash=excluded.token_hash,password_version=excluded.password_version,expires=excluded.expires,issued=excluded.issued WHERE password_resets.issued <= ?`, id, resetDigest(token), resetDigest(version), now+1800, now, now-60)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if n == 0 || err != nil {
		return "", err
	}
	return token, nil
}

var deliverySlots = make(chan struct{}, 8)

func handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	var input struct {
		Email string `json:"email"`
	}
	if decodeJSON(w, r, &input, 4096) != nil {
		writeError(w, 400, "Enter your account email.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if len(email) > 254 || !emailRe.MatchString(email) {
		writeError(w, 400, "Enter a valid email address.")
		return
	}
	key, from := os.Getenv("RESEND_API_KEY"), os.Getenv("PASSWORD_RESET_FROM")
	if key == "" || from == "" {
		writeError(w, 503, "Password reset email is currently unavailable.")
		return
	}
	if !allowRate(w, r, "forgot-password", 8, 15*time.Minute) {
		return
	}
	select {
	case deliverySlots <- struct{}{}:
	default:
		writeError(w, 503, "Email service is busy. Try again shortly.")
		return
	}
	go func() {
		defer func() { <-deliverySlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		token, err := issueReset(ctx, email)
		if err != nil {
			log.Print("password reset issuance failed")
			return
		}
		if token == "" {
			return
		}
		payload, _ := json.Marshal(map[string]any{"from": from, "to": []string{email}, "subject": "Reset your Idlang password", "text": "To choose a new Idlang password, open this link within 30 minutes:\nhttps://www.idlang.com.ng/#reset-password=" + token + "\n\nIf you did not request this, you can ignore this email."})
		req, err := http.NewRequestWithContext(ctx, "POST", "https://api.resend.com/emails", bytes.NewReader(payload))
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			log.Print("password reset email delivery failed")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			log.Printf("password reset email rejected: HTTP %d", resp.StatusCode)
		}
	}()
	writeJSON(w, 202, map[string]bool{"accepted": true})
}

func handleResetPassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	if !allowRate(w, r, "reset-password", 20, 15*time.Minute) {
		return
	}
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if decodeJSON(w, r, &in, 4096) != nil || len(in.Password) < 12 || len(in.Password) > 72 {
		writeError(w, 400, "Choose a password between 12 and 72 bytes.")
		return
	}
	const invalid = "This link is invalid or expired. Request another reset email."
	raw, err := hex.DecodeString(in.Token)
	if err != nil || len(raw) != 32 {
		writeError(w, 400, invalid)
		return
	}
	hash := resetDigest(in.Token)
	ctx := r.Context()
	var id, old, version string
	err = db.QueryRowContext(ctx, `SELECT u.id,u.password_hash,p.password_version FROM password_resets p JOIN users u ON u.id=p.user_id WHERE p.token_hash=? AND p.expires>? AND u.status='active'`, hash, time.Now().Unix()).Scan(&id, &old, &version)
	if errors.Is(err, sql.ErrNoRows) || err == nil && resetDigest(old) != version {
		writeError(w, 400, invalid)
		return
	}
	if err != nil {
		writeError(w, 503, "Recovery is temporarily unavailable.")
		return
	}
	password, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
	if err != nil {
		writeError(w, 500, "Could not set password.")
		return
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, 503, "Recovery is temporarily unavailable.")
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash=?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND status='active' AND password_hash=? AND EXISTS(SELECT 1 FROM password_resets WHERE user_id=? AND token_hash=? AND expires>?)`, string(password), id, old, id, hash, time.Now().Unix())
	if err != nil {
		writeError(w, 503, "Could not update password.")
		return
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		writeError(w, 400, invalid)
		return
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM password_resets WHERE user_id=?", id)
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 503, "Could not save password.")
		return
	}
	clearSessionCookie(w, r)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
