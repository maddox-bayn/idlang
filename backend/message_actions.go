package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

func migrateMessageActions(database *sql.DB) error {
	for _, column := range []string{"pinned", "deleted", "edited", "revision"} {
		if err := addColumnIfMissing(database, "messages", column, "ALTER TABLE messages ADD COLUMN "+column+" INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	_, err := database.Exec("CREATE INDEX IF NOT EXISTS idx_messages_revision ON messages(revision)")
	return err
}

// A deleted row retains its ID and timestamp so existing history cursors remain valid.
func handleMessageAction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	viewer := currentUser(r)
	if viewer == nil {
		writeError(w, 401, "Sign in to continue.")
		return
	}
	var req struct {
		ID, Action, Body string
		Revision         int64
	}
	if decodeJSON(w, r, &req, 32<<10) != nil {
		writeError(w, 400, "Invalid message action.")
		return
	}
	var sender, receiver, body string
	err := db.QueryRowContext(r.Context(), "SELECT sender_id,receiver_id,body FROM messages WHERE id=? AND deleted=0 AND (sender_id=? OR receiver_id=?)", req.ID, viewer.ID, viewer.ID).Scan(&sender, &receiver, &body)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "Message unavailable.")
		return
	}
	if err != nil {
		writeError(w, 503, "Could not load the message.")
		return
	}
	peer := sender
	if peer == viewer.ID {
		peer = receiver
	}
	connected, blocked, err := messagePeerAccess(viewer.ID, peer)
	if err != nil {
		writeError(w, 503, "Could not verify the connection.")
		return
	}
	if !connected || blocked {
		writeError(w, 403, "Conversation unavailable.")
		return
	}
	if req.Action == "translate" {
		if !allowRate(w, r, "dm-translate:"+viewer.ID, 60, time.Hour) {
			return
		}
		result, err := resolveTranslation(r.Context(), body, "English", "Idoma")
		if err != nil || strings.TrimSpace(result.Translation) == "" {
			writeError(w, 503, "Translation unavailable. Try again shortly.")
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if (req.Action == "edit" || req.Action == "delete") && sender != viewer.ID {
		writeError(w, 403, "Only the sender can change this message.")
		return
	}
	var update string
	var args []any
	switch req.Action {
	case "edit":
		req.Body = strings.TrimSpace(req.Body)
		if req.Body == "" || len(req.Body) > 5000 {
			writeError(w, 400, "Enter a message of up to 5000 bytes.")
			return
		}
		update = "body=?, edited=1"
		args = append(args, req.Body)
	case "delete":
		update = "body='', deleted=1, pinned=0"
	case "pin":
		update = "pinned=1"
	case "unpin":
		update = "pinned=0"
	default:
		writeError(w, 400, "Unknown message action.")
		return
	}
	args = append(args, req.ID, req.Revision)
	var revision int64
	err = db.QueryRowContext(r.Context(), "UPDATE messages SET "+update+", revision=(SELECT COALESCE(MAX(revision),0)+1 FROM messages) WHERE id=? AND revision=? AND deleted=0 RETURNING revision", args...).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 409, "This message changed. Reopen its actions and try again.")
		return
	}
	if err != nil {
		writeError(w, 503, "Could not update the message.")
		return
	}
	writeJSON(w, 200, map[string]int64{"revision": revision})
}
