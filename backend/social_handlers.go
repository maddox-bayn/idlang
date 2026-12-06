package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// --- Timeline Engine ---

type PostResponse struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Author       *User     `json:"author"`
	Content      string    `json:"content"`
	MediaType    string    `json:"media_type"`
	MediaURL     string    `json:"media_url"`
	PlaybackURL  string    `json:"playback_url,omitempty"`
	PosterURL    string    `json:"poster_url,omitempty"`
	Tags         []string  `json:"tags"`
	LikeCount    int       `json:"like_count"`
	Liked        bool      `json:"liked"`
	CommentCount int       `json:"comment_count"`
	CreatedAt    time.Time `json:"created_at"`
}

type PostComment struct {
	ID        string    `json:"id"`
	PostID    string    `json:"post_id"`
	UserID    string    `json:"user_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type PostsListResponse struct {
	Posts []PostResponse `json:"posts"`
	Total int            `json:"total"`
	Page  int            `json:"page"`
	Limit int            `json:"limit"`
}

func handleGetPosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	viewer := currentUser(r)
	viewerID := ""
	if viewer != nil {
		viewerID = viewer.ID
	}
	topic := normalizePostTopic(r.URL.Query().Get("topic"))
	topicPattern := "%\"" + topic + "\"%"
	var total int

	rows, err := db.QueryContext(r.Context(), `
		SELECT (SELECT COUNT(*) FROM posts WHERE (? = '' OR tags LIKE ?)), p.id, p.user_id, p.content, p.media_type, COALESCE(p.media_url, ''), p.created_at, COALESCE(p.tags, '[]'), COALESCE(NULLIF('/uploads/media/' || v.playback,'/uploads/media/'),''), COALESCE(NULLIF('/uploads/media/' || v.poster,'/uploads/media/'),''),
		       (SELECT COUNT(*) FROM post_likes l WHERE l.post_id=p.id),
	       EXISTS(SELECT 1 FROM post_likes l WHERE l.post_id=p.id AND l.user_id=?),
	       (SELECT COUNT(*) FROM post_comments c WHERE c.post_id=p.id),
		       u.id, COALESCE(u.username, ''), COALESCE(u.display_name, ''), COALESCE(u.native_name, ''), COALESCE(u.avatar_url, ''), COALESCE(u.bio, ''), COALESCE(u.dialect, ''),
		       COALESCE(u.native_speaker,0), COALESCE(u.role,'')
		FROM posts p
		LEFT JOIN feed_videos v ON v.post_id=p.id
 LEFT JOIN users u ON p.user_id = u.id
		WHERE (? = '' OR p.tags LIKE ?)
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT ? OFFSET ?
	`, topic, topicPattern, viewerID, topic, topicPattern, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load the feed.")
		return
	}
	defer rows.Close()

	posts := make([]PostResponse, 0)
	for rows.Next() {
		var (
			p          PostResponse
			u          User
			createdStr sql.NullString
			authorID   sql.NullString
			tagsJSON   string
		)
		err := rows.Scan(
			&total, &p.ID, &p.UserID, &p.Content, &p.MediaType, &p.MediaURL, &createdStr, &tagsJSON, &p.PlaybackURL, &p.PosterURL,
			&p.LikeCount, &p.Liked, &p.CommentCount,
			&authorID, &u.Username, &u.DisplayName, &u.NativeName, &u.AvatarURL, &u.Bio, &u.Dialect,
			&u.NativeSpeaker, &u.Role,
		)
		if err != nil {
			writeError(w, 500, "Could not read the feed.")
			return
		}
		_ = json.Unmarshal([]byte(tagsJSON), &p.Tags)
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if authorID.Valid {
			u.ID = authorID.String
			p.Author = &u
		}
		p.CreatedAt = parseDBTime(createdStr.String)
		posts = append(posts, p)
	}

	if err := rows.Err(); err != nil {
		writeError(w, 503, "Could not finish loading the feed.")
		return
	}
	if len(posts) == 0 && offset > 0 {
		if err := db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM posts WHERE (? = '' OR tags LIKE ?)`, topic, topicPattern).Scan(&total); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not load the feed.")
			return
		}

	}
	writeJSON(w, http.StatusOK, PostsListResponse{Posts: posts, Total: total, Page: page, Limit: limit})
}

func handleCreatePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}

	author := currentUser(r)

	if author == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to post.")
		return
	}
	if !allowRate(w, r, "post:"+author.ID, 30, time.Hour) {
		return
	}

	var upload *postUpload
	var content, mediaType, mediaURL string
	var tags []string

	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxLibraryUpload+(1<<20))
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Could not read that upload.")
			return
		}
		content = r.FormValue("content")
		mediaType = r.FormValue("media_type")
		mediaURL = r.FormValue("media_url")
		if raw := r.FormValue("tags"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &tags)
		}

		defer r.MultipartForm.RemoveAll()
		if len(r.MultipartForm.File["media_file"]) > 0 {
			upload = readPostUpload(w, r, mediaType)
			if upload == nil {
				return
			}
			mediaURL = upload.url()
		}
	} else {
		var req struct {
			Content   string   `json:"content"`
			MediaType string   `json:"media_type"`
			MediaURL  string   `json:"media_url"`
			Tags      []string `json:"tags"`
		}
		if err := decodeJSON(w, r, &req, 32<<10); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body.")
			return
		}
		content = req.Content
		mediaType = req.MediaType
		mediaURL = req.MediaURL
		tags = req.Tags
	}

	content = strings.TrimSpace(content)
	if content == "" && (mediaURL == "" || mediaType == "" || mediaType == "text") {
		writeError(w, http.StatusBadRequest, "Write something or attach media before posting.")
		return
	}
	if len(content) > 2000 {
		writeError(w, http.StatusBadRequest, "Posts must be 2000 characters or fewer.")
		return
	}

	if mediaType == "" {
		mediaType = "text"
	}
	validTypes := map[string]bool{"text": true, "image": true, "audio": true, "video": true}
	if !validTypes[mediaType] {
		writeError(w, http.StatusBadRequest, "media_type must be text, image, audio, or video.")
		return
	}
	if !safeMediaURL(mediaURL) {
		writeError(w, http.StatusBadRequest, "media_url must be an http(s) URL or an uploaded file.")
		return
	}
	tags = sanitizePostTags(tags)
	tagsJSON, _ := json.Marshal(tags)

	postID := uuid.New().String()
	now := time.Now()
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, 503, "Storage unavailable.")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO posts (id, user_id, content, media_type, media_url, created_at, tags)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, postID, author.ID, content, mediaType, mediaURL, now, string(tagsJSON)); err != nil {
		writeError(w, 500, "Could not save that post.")
		return
	}
	if upload != nil {
		if err := queueFeedVideo(r.Context(), tx, postID, upload); err != nil {
			writeError(w, 503, "Could not queue the attachment.")
			return
		}
		if err := upload.save(r.Context(), tx, postID); err != nil {
			writeError(w, 503, "Could not save the attachment.")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, 503, "Could not confirm post storage.")
		return
	}

	if upload != nil && mediaType == "video" {
		wakeFeedVideoWorker()
	}
	writeJSON(w, http.StatusCreated, PostResponse{
		ID:        postID,
		UserID:    author.ID,
		Author:    author,
		Content:   content,
		MediaType: mediaType,
		MediaURL:  mediaURL,
		Tags:      tags,
		CreatedAt: now,
	})
}

func handleDeletePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		methodNotAllowed(w, http.MethodDelete)
		return
	}
	viewer := currentUser(r)
	if viewer == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/posts/")
	id = strings.Trim(id, "/")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}

	res, err := db.Exec(`
		DELETE FROM posts WHERE id = ? AND (user_id = ? OR ? IN ('curator', 'admin'))
	`, id, viewer.ID, viewer.Role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not delete that post.")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "That post does not exist, or it is not yours.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var postTopics = map[string]bool{"greetings": true, "dialects": true, "proverbs": true, "music": true, "oral-history": true, "culture": true}

func normalizePostTopic(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if postTopics[value] {
		return value
	}
	return ""
}

func sanitizePostTags(values []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		tag := normalizePostTopic(value)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			result = append(result, tag)
		}
	}
	if len(result) > 3 {
		result = result[:3]
	}
	return result
}

func handlePostEngagement(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/posts/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}
	postID := parts[0]
	switch parts[1] {
	case "likes":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		var req struct {
			Liked bool `json:"liked"`
		}
		if err := decodeJSON(w, r, &req, 4<<10); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid like request.")
			return
		}
		user := currentUser(r)
		var postExists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM posts WHERE id=?`, postID).Scan(&postExists); err != nil || postExists == 0 {
			writeError(w, http.StatusNotFound, "Post not found.")
			return
		}
		if req.Liked {
			_, err := db.Exec(`INSERT INTO post_likes(post_id,user_id) SELECT id, ? FROM posts WHERE id=? ON CONFLICT(post_id,user_id) DO NOTHING`, user.ID, postID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Could not like this post.")
				return
			}
		} else if _, err := db.Exec(`DELETE FROM post_likes WHERE post_id=? AND user_id=?`, postID, user.ID); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not update your reaction.")
			return
		}
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM post_likes WHERE post_id=?`, postID).Scan(&count); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not load reactions.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"liked": req.Liked, "like_count": count})
	case "comments":
		switch r.Method {
		case http.MethodGet:
			rows, err := db.Query(`SELECT c.id,c.post_id,c.user_id,u.display_name,c.body,c.created_at FROM post_comments c JOIN users u ON u.id=c.user_id WHERE c.post_id=? ORDER BY c.created_at ASC LIMIT 100`, postID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Could not load comments.")
				return
			}
			defer rows.Close()
			comments := make([]PostComment, 0)
			for rows.Next() {
				var c PostComment
				var created string
				if err := rows.Scan(&c.ID, &c.PostID, &c.UserID, &c.Author, &c.Body, &created); err != nil {
					continue
				}
				c.CreatedAt = parseDBTime(created)
				comments = append(comments, c)
			}
			writeJSON(w, http.StatusOK, map[string]any{"comments": comments})
		case http.MethodPost:
			var req struct {
				Body string `json:"body"`
			}
			if err := decodeJSON(w, r, &req, 8<<10); err != nil {
				writeError(w, http.StatusBadRequest, "Invalid comment.")
				return
			}
			body := strings.TrimSpace(req.Body)
			if body == "" || len(body) > 1000 {
				writeError(w, http.StatusBadRequest, "Comments must be between 1 and 1000 characters.")
				return
			}
			user := currentUser(r)
			if !allowRate(w, r, "comment:"+user.ID, 100, time.Hour) {
				return
			}
			id := uuid.New().String()
			result, err := db.Exec(`INSERT INTO post_comments(id,post_id,user_id,body) SELECT ?,id,?,? FROM posts WHERE id=?`, id, user.ID, body, postID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Could not add comment.")
				return
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				writeError(w, http.StatusNotFound, "Post not found.")
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"comment": PostComment{ID: id, PostID: postID, UserID: user.ID, Author: user.DisplayName, Body: body, CreatedAt: time.Now()}})
		default:
			methodNotAllowed(w, "GET, POST")
		}
	default:
		writeError(w, http.StatusNotFound, "Not found.")
	}
}

func handleFeedPrompt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	prompts := []string{
		"Share a greeting elders use in your community.",
		"What Idoma word or phrase do you want the next generation to remember?",
		"Share a song, proverb, or story and tell us where you learned it.",
		"How does your family preserve an oral history?",
	}
	day := time.Now().UTC().YearDay()
	writeJSON(w, http.StatusOK, map[string]string{"prompt": prompts[(day-1)%len(prompts)]})
}

type SavedItem struct {
	Type      string    `json:"item_type"`
	ID        string    `json:"item_id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func handleSavedItems(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to manage saved items.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query(`SELECT item_type,item_id,title,body,created_at FROM saved_items WHERE user_id=? ORDER BY created_at DESC LIMIT 200`, user.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not load saved items.")
			return
		}
		defer rows.Close()
		items := make([]SavedItem, 0)
		for rows.Next() {
			var item SavedItem
			var created string
			if err := rows.Scan(&item.Type, &item.ID, &item.Title, &item.Body, &created); err != nil {
				continue
			}
			item.CreatedAt = parseDBTime(created)
			items = append(items, item)
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	case http.MethodPost:
		var item SavedItem
		if err := decodeJSON(w, r, &item, 64<<10); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid saved item.")
			return
		}
		item.Type = strings.TrimSpace(item.Type)
		item.ID = strings.TrimSpace(item.ID)
		item.Title = strings.TrimSpace(item.Title)
		item.Body = strings.TrimSpace(item.Body)
		if (item.Type != "translation" && item.Type != "post") || item.ID == "" || len(item.ID) > 200 || len(item.Title) > 300 || len(item.Body) > 32<<10 {
			writeError(w, http.StatusBadRequest, "Saved item is invalid or too large.")
			return
		}
		if item.Type == "post" {
			var exists int
			if err := db.QueryRow(`SELECT COUNT(*) FROM posts WHERE id=?`, item.ID).Scan(&exists); err != nil || exists == 0 {
				writeError(w, http.StatusNotFound, "Post not found.")
				return
			}
		}
		_, err := db.Exec(`INSERT INTO saved_items(user_id,item_type,item_id,title,body) VALUES (?,?,?,?,?) ON CONFLICT(user_id,item_type,item_id) DO UPDATE SET title=excluded.title,body=excluded.body`, user.ID, item.Type, item.ID, item.Title, item.Body)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not save this item.")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"saved": true})
	case http.MethodDelete:
		kind := r.URL.Query().Get("item_type")
		id := r.URL.Query().Get("item_id")
		if kind != "translation" && kind != "post" {
			writeError(w, http.StatusBadRequest, "Invalid saved item type.")
			return
		}
		_, err := db.Exec(`DELETE FROM saved_items WHERE user_id=? AND item_type=? AND item_id=?`, user.ID, kind, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not remove saved item.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": false})
	default:
		methodNotAllowed(w, "GET, POST, DELETE")
	}
}

// --- Profile Engine Routing ---

type ProfileResponse struct {
	User                User             `json:"user"`
	IsOwner             bool             `json:"is_owner"`
	Visible             bool             `json:"visible"`
	ConnectionStatus    string           `json:"connection_status"`
	ConnectionDirection string           `json:"connection_direction"`
	LearningProfile     *LearningProfile `json:"learning_profile"`
	Posts               []PostResponse   `json:"posts"`
	ConnectionCount     int              `json:"connection_count"`
}

func handleProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}

	targetID := strings.TrimSpace(r.URL.Query().Get("id"))
	if targetID == "" {
		path := strings.Trim(r.URL.Path, "/")
		parts := strings.Split(path, "/")
		for i, part := range parts {
			if part == "profile" && i+1 < len(parts) {
				targetID = parts[i+1]
				break
			}
		}
	}
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "Target user id required.")
		return
	}

	viewer := currentUser(r)
	viewerID := ""
	if viewer != nil {
		viewerID = viewer.ID
	}

	target, err := getUserByID(targetID)
	if err != nil {
		writeError(w, http.StatusNotFound, "That profile does not exist.")
		return
	}
	if target.Status != "" && target.Status != "active" && target.ID != viewerID {
		writeError(w, http.StatusNotFound, "That profile does not exist.")
		return
	}

	// A block hides the profile in both directions.
	if blocked, _ := isBlocked(viewerID, target.ID); blocked {
		writeError(w, http.StatusNotFound, "That profile does not exist.")
		return
	}

	isOwner := viewerID != "" && viewerID == target.ID
	visible := visibleTo(target, viewerID)

	// Never leak contact details or the hash.
	target.Email = ""
	target.PasswordHash = ""
	target.Status = ""

	status, direction, _ := getConnectionStatus(viewerID, target.ID)

	resp := ProfileResponse{
		User:                *target,
		IsOwner:             isOwner,
		Visible:             visible,
		ConnectionStatus:    status,
		ConnectionDirection: direction,
		Posts:               []PostResponse{},
	}

	if visible {
		var connCount int
		db.QueryRow(`
			SELECT COUNT(*) FROM connections
			WHERE (requester_id = ? OR receiver_id = ?) AND status = 'connected'
		`, target.ID, target.ID).Scan(&connCount)
		resp.ConnectionCount = connCount

		if profile, err := getLearningProfile(target.ID); err == nil {
			resp.LearningProfile = profile
		}

		rows, err := db.Query(`
			SELECT id, user_id, content, media_type, media_url, created_at
			FROM posts WHERE user_id = ?
			ORDER BY created_at DESC
			LIMIT 20
		`, target.ID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var p PostResponse
				var cStr sql.NullString
				if err := rows.Scan(&p.ID, &p.UserID, &p.Content, &p.MediaType, &p.MediaURL, &cStr); err == nil {
					p.CreatedAt = parseDBTime(cStr.String)
					p.Author = target
					resp.Posts = append(resp.Posts, p)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// --- Connections Handlers ---

type ConnectionUserItem struct {
	User         User   `json:"user"`
	ConnectionID string `json:"connection_id"`
	CreatedAt    string `json:"created_at"`
}

func handleGetConnections(w http.ResponseWriter, r *http.Request, viewer *User) {
	// 1. Connected mutual friends
	connRows, err := db.Query(`
		SELECT u.id, u.username, u.display_name, u.native_name, u.avatar_url, u.bio, u.dialect, u.region, u.native_speaker, u.role, c.id, c.updated_at
		FROM connections c
		JOIN users u ON (u.id = CASE WHEN c.requester_id = ? THEN c.receiver_id ELSE c.requester_id END)
		WHERE (c.requester_id = ? OR c.receiver_id = ?) AND c.status = 'connected' AND (u.status = 'active' OR u.status = '' OR u.status IS NULL)
		ORDER BY c.updated_at DESC
	`, viewer.ID, viewer.ID, viewer.ID)

	connected := make([]ConnectionUserItem, 0)
	if err == nil {
		defer connRows.Close()
		for connRows.Next() {
			var it ConnectionUserItem
			var upStr sql.NullString
			if err := connRows.Scan(&it.User.ID, &it.User.Username, &it.User.DisplayName, &it.User.NativeName,
				&it.User.AvatarURL, &it.User.Bio, &it.User.Dialect, &it.User.Region, &it.User.NativeSpeaker, &it.User.Role,
				&it.ConnectionID, &upStr); err == nil {
				it.CreatedAt = upStr.String
				connected = append(connected, it)
			}
		}
	}

	// 2. Incoming friend requests (waiting for viewer to accept)
	incRows, err := db.Query(`
		SELECT u.id, u.username, u.display_name, u.native_name, u.avatar_url, u.bio, u.dialect, u.region, u.native_speaker, u.role, c.id, c.created_at
		FROM connections c
		JOIN users u ON u.id = c.requester_id
		WHERE c.receiver_id = ? AND c.status = 'pending' AND (u.status = 'active' OR u.status = '' OR u.status IS NULL)
		ORDER BY c.created_at DESC
	`, viewer.ID)

	incoming := make([]ConnectionUserItem, 0)
	if err == nil {
		defer incRows.Close()
		for incRows.Next() {
			var it ConnectionUserItem
			var crStr sql.NullString
			if err := incRows.Scan(&it.User.ID, &it.User.Username, &it.User.DisplayName, &it.User.NativeName,
				&it.User.AvatarURL, &it.User.Bio, &it.User.Dialect, &it.User.Region, &it.User.NativeSpeaker, &it.User.Role,
				&it.ConnectionID, &crStr); err == nil {
				it.CreatedAt = crStr.String
				incoming = append(incoming, it)
			}
		}
	}

	// 3. Outgoing friend requests (sent by viewer, pending friend's acceptance)
	outRows, err := db.Query(`
		SELECT u.id, u.username, u.display_name, u.native_name, u.avatar_url, u.bio, u.dialect, u.region, u.native_speaker, u.role, c.id, c.created_at
		FROM connections c
		JOIN users u ON u.id = c.receiver_id
		WHERE c.requester_id = ? AND c.status = 'pending' AND (u.status = 'active' OR u.status = '' OR u.status IS NULL)
		ORDER BY c.created_at DESC
	`, viewer.ID)

	outgoing := make([]ConnectionUserItem, 0)
	if err == nil {
		defer outRows.Close()
		for outRows.Next() {
			var it ConnectionUserItem
			var crStr sql.NullString
			if err := outRows.Scan(&it.User.ID, &it.User.Username, &it.User.DisplayName, &it.User.NativeName,
				&it.User.AvatarURL, &it.User.Bio, &it.User.Dialect, &it.User.Region, &it.User.NativeSpeaker, &it.User.Role,
				&it.ConnectionID, &crStr); err == nil {
				it.CreatedAt = crStr.String
				outgoing = append(outgoing, it)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"connected": connected,
		"incoming":  incoming,
		"outgoing":  outgoing,
	})
}

func handleConnections(w http.ResponseWriter, r *http.Request) {
	viewer := currentUser(r)
	if viewer == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to manage connections.")
		return
	}

	if r.Method == http.MethodGet {
		handleGetConnections(w, r, viewer)
		return
	}

	if r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, POST")
		return
	}

	var req struct {
		TargetID string `json:"target_id"`
		Action   string `json:"action"`
		// Legacy field names are accepted for the action target only. The
		// requester is always the authenticated user.
		ReceiverID string `json:"receiver_id"`
	}
	if err := decodeJSON(w, r, &req, 8<<10); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}

	targetID := strings.TrimSpace(req.TargetID)
	if targetID == "" {
		targetID = strings.TrimSpace(req.ReceiverID)
	}
	if targetID == "" || targetID == viewer.ID {
		writeError(w, http.StatusBadRequest, "Choose someone else to connect with.")
		return
	}

	target, err := getUserByID(targetID)
	if err != nil || (target.Status != "" && target.Status != "active") {
		writeError(w, http.StatusNotFound, "That user does not exist.")
		return
	}

	existing, err := findConnection(viewer.ID, targetID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not check that connection.")
		return
	}

	switch req.Action {
	case "connect":
		handleConnect(w, viewer, targetID, existing)
	case "accept":
		handleAccept(w, viewer, targetID, existing)
	case "block":
		handleBlock(w, viewer, targetID, existing)
	case "unblock":
		handleUnblock(w, viewer, targetID, existing)
	case "reject", "disconnect":
		handleDisconnect(w, viewer, targetID, existing)
	default:
		writeError(w, http.StatusBadRequest, "action must be connect, accept, reject, disconnect, block or unblock.")
	}
}

type connectionRow struct {
	ID          string
	RequesterID string
	ReceiverID  string
	Status      string
}

func findConnection(userA, userB string) (*connectionRow, error) {
	var c connectionRow
	err := db.QueryRow(`
		SELECT id, requester_id, receiver_id, status FROM connections
		WHERE pair_key = ?
		ORDER BY updated_at DESC LIMIT 1
	`, pairKey(userA, userB)).Scan(&c.ID, &c.RequesterID, &c.ReceiverID, &c.Status)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func handleConnect(w http.ResponseWriter, viewer *User, targetID string, existing *connectionRow) {
	if existing != nil {
		switch existing.Status {
		case string(ConnectionBlocked):
			// Blocking is terminal until the person who blocked undoes it.
			writeError(w, http.StatusForbidden, "You cannot connect with this user.")
			return
		case string(ConnectionConnected):
			writeJSON(w, http.StatusOK, map[string]any{"status": "connected", "message": "Already connected."})
			return
		case string(ConnectionPending):
			if existing.RequesterID == targetID {
				// They already asked; this is the accept path.
				if err := setConnectionStatus(existing.ID, string(ConnectionConnected)); err != nil {
					writeError(w, http.StatusInternalServerError, "Could not accept the request.")
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"status": "connected", "message": "Connection accepted."})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "message": "Request already pending."})
			return
		}
	}

	if err := insertConnection(viewer.ID, targetID, string(ConnectionPending)); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not send the request.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "message": "Connection request sent."})
}

func handleAccept(w http.ResponseWriter, viewer *User, targetID string, existing *connectionRow) {
	// Only the receiver of a pending request may accept it. This is the fix
	// for the old "insert a connected row for any pair" hole.
	if existing == nil || existing.Status != string(ConnectionPending) || existing.ReceiverID != viewer.ID {
		writeError(w, http.StatusNotFound, "There is no pending request from that user.")
		return
	}
	if err := setConnectionStatus(existing.ID, string(ConnectionConnected)); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not accept the request.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "connected", "message": "Connection accepted."})
}

func handleBlock(w http.ResponseWriter, viewer *User, targetID string, existing *connectionRow) {
	// Re-blocking replaces the row's direction so `unblock` is owned by the
	// person who blocked.
	if existing != nil {
		_, err := db.Exec(`
			UPDATE connections SET requester_id = ?, receiver_id = ?, status = 'blocked',
			                       updated_at = ? WHERE id = ?
		`, viewer.ID, targetID, time.Now(), existing.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not block that user.")
			return
		}
	} else if err := insertConnection(viewer.ID, targetID, string(ConnectionBlocked)); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not block that user.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "blocked", "message": "User blocked."})
}

func handleUnblock(w http.ResponseWriter, viewer *User, targetID string, existing *connectionRow) {
	if existing == nil || existing.Status != string(ConnectionBlocked) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none", "message": "Nothing to unblock."})
		return
	}
	if existing.RequesterID != viewer.ID && viewer.Role != "admin" {
		writeError(w, http.StatusForbidden, "Only the person who blocked can undo it.")
		return
	}
	if _, err := db.Exec(`DELETE FROM connections WHERE id = ?`, existing.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not unblock that user.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "none", "message": "User unblocked."})
}

func handleDisconnect(w http.ResponseWriter, viewer *User, targetID string, existing *connectionRow) {
	if existing == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none", "message": "Not connected."})
		return
	}
	if existing.Status == string(ConnectionBlocked) {
		writeError(w, http.StatusForbidden, "Unblock this user first.")
		return
	}
	if existing.RequesterID != viewer.ID && existing.ReceiverID != viewer.ID {
		writeError(w, http.StatusForbidden, "You cannot change that connection.")
		return
	}
	if _, err := db.Exec(`DELETE FROM connections WHERE id = ?`, existing.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not remove the connection.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "none", "message": "Connection removed."})
}

func insertConnection(requester, receiver, status string) error {
	_, err := db.Exec(`
		INSERT INTO connections (id, requester_id, receiver_id, status, pair_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(pair_key) DO UPDATE SET
			status = excluded.status,
			updated_at = excluded.updated_at
	`, uuid.New().String(), requester, receiver, status, pairKey(requester, receiver), time.Now(), time.Now())
	return err
}

func setConnectionStatus(id, status string) error {
	_, err := db.Exec(`UPDATE connections SET status = ?, updated_at = ? WHERE id = ?`, status, time.Now(), id)
	return err
}

// pairKey is the canonical, order-independent key for a pair of users. It is
// what the UNIQUE index enforces, so a pair can never have two rows.
func pairKey(a, b string) string {
	if a < b {
		return a + "|" + b
	}
	return b + "|" + a
}

// --- Connected Messaging Guard (DM Gateway Policy) ---

type DirectMessageResponse struct {
	Pinned     bool      `json:"pinned"`
	Deleted    bool      `json:"deleted"`
	Edited     bool      `json:"edited"`
	Revision   int64     `json:"revision"`
	ID         string    `json:"id"`
	SenderID   string    `json:"sender_id"`
	ReceiverID string    `json:"receiver_id"`
	Body       string    `json:"body"`
	IsRead     bool      `json:"is_read"`
	CreatedAt  time.Time `json:"created_at"`
}

func handleMessages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if currentUser(r) == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		return
	}
	switch r.Method {
	case http.MethodPost:
		sendMessage(w, r)
	case http.MethodGet:
		readMessages(w, r)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func sendMessage(w http.ResponseWriter, r *http.Request) {
	sender := currentUser(r)

	var req struct {
		ClientID   string `json:"client_id"`
		ReceiverID string `json:"receiver_id"`
		Body       string `json:"body"`
	}
	if err := decodeJSON(w, r, &req, 16<<10); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}

	if sender == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to send messages.")
		return
	}
	if !allowRate(w, r, "dm:"+sender.ID, 120, time.Hour) {
		return
	}

	receiverID := strings.TrimSpace(req.ReceiverID)
	body := strings.TrimSpace(req.Body)
	if receiverID == "" || receiverID == sender.ID {
		writeError(w, http.StatusBadRequest, "Choose someone else to message.")
		return
	}
	if body == "" {
		writeError(w, http.StatusBadRequest, "Write a message first.")
		return
	}
	if len(body) > 5000 {
		writeError(w, http.StatusBadRequest, "Messages must be 5000 characters or fewer.")
		return
	}

	receiver, err := getUserByID(receiverID)
	if err != nil {
		writeError(w, http.StatusNotFound, "That user does not exist.")
		return
	}

	connected, blocked, err := messagePeerAccess(sender.ID, receiverID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not verify messaging access.")
		return
	}
	if blocked {
		writeError(w, http.StatusForbidden, "You cannot message this user.")
		return
	}
	if receiver.DMPolicy == "nobody" {
		writeError(w, http.StatusForbidden, "This user is not accepting direct messages.")
		return
	}

	// CORE RULE 1: The DM Gateway Policy. Direct messaging is restricted to
	// active connected peers. Enforced here, before any mutation.
	if !connected {
		writeError(w, http.StatusForbidden,
			"Direct messaging is restricted to active connected peers.")
		return
	}

	var clientID any
	if req.ClientID != "" {
		key, err := uuid.Parse(req.ClientID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "client_id must be a UUID.")
			return
		}
		clientID = key.String()
	}
	msgID := uuid.New().String()
	now := time.Now().UTC()
	result, err := db.ExecContext(r.Context(), `
		INSERT INTO messages (id, sender_id, receiver_id, body, is_read, created_at, client_id)
		VALUES (?, ?, ?, ?, 0, ?, ?)
		ON CONFLICT(sender_id, client_id) DO NOTHING
	`, msgID, sender.ID, receiverID, body, now, clientID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not store that message.")
		return
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not verify message delivery.")
		return
	}
	if inserted == 0 {
		var saved DirectMessageResponse
		var created string
		err := db.QueryRowContext(r.Context(), `SELECT id, sender_id, receiver_id, body, is_read, created_at
			FROM messages WHERE sender_id = ? AND client_id = ?`, sender.ID, clientID).
			Scan(&saved.ID, &saved.SenderID, &saved.ReceiverID, &saved.Body, &saved.IsRead, &created)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not verify message delivery.")
			return
		}
		if saved.ReceiverID != receiverID || saved.Body != body {
			writeError(w, http.StatusConflict, "This send attempt already belongs to another message.")
			return
		}
		saved.CreatedAt = parseDBTime(created)
		writeJSON(w, http.StatusOK, saved)
		return
	}
	writeJSON(w, http.StatusCreated, DirectMessageResponse{
		ID: msgID, SenderID: sender.ID, ReceiverID: receiverID,
		Body: body, IsRead: false, CreatedAt: now,
	})
}

func readMessages(w http.ResponseWriter, r *http.Request) {
	viewer := currentUser(r)
	if viewer == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to read messages.")
		return
	}

	peerID := strings.TrimSpace(r.URL.Query().Get("peer_id"))
	if peerID == "" {
		writeError(w, http.StatusBadRequest, "peer_id is required.")
		return
	}
	afterID := strings.TrimSpace(r.URL.Query().Get("after_id"))
	beforeID := strings.TrimSpace(r.URL.Query().Get("before_id"))
	if afterID != "" && beforeID != "" {
		writeError(w, http.StatusBadRequest, "Use only one message cursor at a time.")
		return
	}

	connected, blocked, err := messagePeerAccess(viewer.ID, peerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not verify messaging access.")
		return
	}
	if blocked {
		writeError(w, http.StatusForbidden, "Messaging history is unavailable.")
		return
	}
	if !connected {
		writeError(w, http.StatusForbidden, "Messaging history is restricted to connected peers.")
		return
	}

	const pageSize = 100
	query := `SELECT id, sender_id, receiver_id, body, is_read, created_at,pinned,deleted,edited,revision
		FROM messages
		WHERE ((sender_id = ? AND receiver_id = ?) OR (sender_id = ? AND receiver_id = ?))`
	args := []any{viewer.ID, peerID, peerID, viewer.ID}
	descending := false
	if afterID != "" || beforeID != "" {
		cursorID := afterID
		if beforeID != "" {
			cursorID = beforeID
			descending = true
		}
		var cursorTime string
		err := db.QueryRow(`SELECT CAST(created_at AS TEXT) FROM messages WHERE id = ? AND
			((sender_id = ? AND receiver_id = ?) OR (sender_id = ? AND receiver_id = ?))`,
			cursorID, viewer.ID, peerID, peerID, viewer.ID).Scan(&cursorTime)
		if err != nil {
			writeError(w, http.StatusBadRequest, "The message cursor is invalid for this conversation.")
			return
		}
		operator := ">"
		if descending {
			operator = "<"
		}
		query += ` AND (created_at ` + operator + ` ? OR (created_at = ? AND id ` + operator + ` ?))`
		args = append(args, cursorTime, cursorTime, cursorID)
	}
	changes := r.URL.Query().Get("changes_after")
	if r.URL.Query().Get("pinned") == "1" {
		query += " AND pinned=1 AND deleted=0"
	}
	if changes != "" {
		version, err := strconv.ParseInt(changes, 10, 64)
		if err != nil || version < 0 {
			writeError(w, 400, "Invalid change cursor.")
			return
		}
		query += " AND revision>? ORDER BY revision LIMIT ?"
		args = append(args, version)
	} else if descending || afterID == "" {
		query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	} else {
		query += ` ORDER BY created_at ASC, id ASC LIMIT ?`
	}
	args = append(args, pageSize)
	rows, err := db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load messages.")
		return
	}
	defer rows.Close()

	messages := make([]DirectMessageResponse, 0)
	for rows.Next() {
		var m DirectMessageResponse
		var cStr sql.NullString
		if err := rows.Scan(&m.ID, &m.SenderID, &m.ReceiverID, &m.Body, &m.IsRead, &cStr, &m.Pinned, &m.Deleted, &m.Edited, &m.Revision); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not read messages.")
			return
		}
		m.CreatedAt = parseDBTime(cStr.String)
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "Could not read messages.")
		return
	}
	if changes == "" && (descending || afterID == "") {
		for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
			messages[left], messages[right] = messages[right], messages[left]
		}
	}

	writeJSON(w, http.StatusOK, messages)
}

// handleMarkMessagesRead is a mutation, so it is a POST rather than a side
// effect of GET (which also let a reader flip the sender's unread flags).
func handleMarkMessagesRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	viewer := currentUser(r)
	if viewer == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		return
	}

	var req struct {
		PeerID string `json:"peer_id"`
	}
	if err := decodeJSON(w, r, &req, 4<<10); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	peerID := strings.TrimSpace(req.PeerID)
	if peerID == "" {
		writeError(w, http.StatusBadRequest, "peer_id is required.")
		return
	}
	connected, blocked, err := messagePeerAccess(viewer.ID, peerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not verify messaging access.")
		return
	}
	if blocked || !connected {
		writeError(w, http.StatusForbidden, "Read receipts are restricted to connected peers.")
		return
	}

	res, err := db.Exec(`
		UPDATE messages SET is_read = 1
		WHERE sender_id = ? AND receiver_id = ? AND is_read = 0
	`, peerID, viewer.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not update read state.")
		return
	}
	n, _ := res.RowsAffected()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "marked": n})
}

// --- Gamified Learning Tracks API ---

type CompleteTrackRequest struct {
	Revision int               `json:"revision"`
	TrackID  string            `json:"track_id"`
	Answers  map[string]string `json:"answers"`
}

type CompleteTrackResponse struct {
	Success         bool             `json:"success"`
	Message         string           `json:"message"`
	LearningProfile *LearningProfile `json:"learning_profile"`
	XPEarned        int              `json:"xp_earned"`
	NewTier         FluencyTier      `json:"new_tier"`
	Tracks          []LearningTrack  `json:"tracks"`
}

func handleGetLearningTracks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}

	user := currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to see your learning tracks.")
		return
	}

	profile, err := getLearningProfile(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load your progress.")
		return
	}

	units, err := readCourse(r.Context())
	if err != nil {
		writeError(w, 503, "Could not load the curriculum.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": profile,
		"tracks":  tracksWithStatus(courseTracks(units), profile.CompletedTracks),
	})
}

func tracksWithStatus(tracks []LearningTrack, completed []string) []LearningTrack {
	completedMap := make(map[string]bool, len(completed))
	for _, id := range completed {
		completedMap[id] = true
	}

	foundActive := false
	for i := range tracks {
		switch {
		case completedMap[tracks[i].ID]:
			tracks[i].Status = "completed"
		case !foundActive:
			tracks[i].Status = "active"
			foundActive = true
		default:
			tracks[i].Status = "locked"
		}
	}
	return tracks
}

func handleCompleteLearningTrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}

	var req CompleteTrackRequest
	if err := decodeJSON(w, r, &req, 32<<10); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}

	user := currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to record progress.")
		return
	}

	if req.TrackID == "" {
		writeError(w, http.StatusBadRequest, "track_id is required.")
		return
	}
	units, err := readCourse(r.Context())
	if err != nil {
		writeError(w, 503, "Could not load curriculum.")
		return
	}
	tracks := courseTracks(units)
	targetIndex := -1
	for i := range tracks {
		if tracks[i].ID == req.TrackID {
			targetIndex = i
			break
		}
	}
	if targetIndex == -1 {
		writeError(w, http.StatusNotFound, "That track does not exist.")
		return
	}
	targetTrack := tracks[targetIndex]

	profile, err := getLearningProfile(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load your progress.")
		return
	}

	completedMap := make(map[string]bool, len(profile.CompletedTracks))
	for _, id := range profile.CompletedTracks {
		completedMap[id] = true
	}

	lesson := units[targetIndex].Lesson
	if req.Revision != lesson.Revision && !(req.Revision == 0 && lesson.Revision == 1) {
		writeError(w, 409, "This lesson changed. Reopen it to continue.")
		return
	}
	answerKey := map[string]string{}
	for _, q := range lesson.Questions {
		answerKey[q.ID] = q.CorrectAnswer
	}
	if len(answerKey) == 0 || len(req.Answers) != len(answerKey) {
		writeError(w, http.StatusUnprocessableEntity, "Submit all answers for the linked lesson.")
		return
	}
	correct := 0
	for questionID, expected := range answerKey {
		if strings.EqualFold(strings.TrimSpace(req.Answers[questionID]), expected) {
			correct++
		}
	}
	if correct*100/len(answerKey) < 80 {
		writeError(w, http.StatusUnprocessableEntity, "Score at least 80% to pass this lesson and earn track XP.")
		return
	}

	// CORE RULE 3: Linear progression is only advanced after the linked lesson passes.
	for i := 0; i < targetIndex; i++ {
		if !completedMap[tracks[i].ID] {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":   fmt.Sprintf("Complete '%s' before unlocking '%s'.", tracks[i].Title, targetTrack.Title),
				"status":  400,
				"blocked": true,
			})
			return
		}
	}

	if completedMap[targetTrack.ID] {
		writeJSON(w, http.StatusOK, CompleteTrackResponse{
			Success: true, Message: "Track was already completed",
			LearningProfile: profile, XPEarned: 0, NewTier: profile.FluencyTier,
			Tracks: tracksWithStatus(courseTracks(units), profile.CompletedTracks),
		})
		return
	}

	previousXP := profile.XPPoints
	profile.CompletedTracks = append(profile.CompletedTracks, targetTrack.ID)
	profile.XPPoints += targetTrack.XPReward
	profile.FluencyTier = calculateFluencyTier(profile.XPPoints)
	profile.UpdatedAt = time.Now()

	tracksJSON, _ := json.Marshal(profile.CompletedTracks)
	// XP only increases on track completion. Reject a write based on stale progress.
	result, err := db.ExecContext(r.Context(), `
		UPDATE learning_profiles
		SET completed_tracks = ?, xp_points = ?, fluency_tier = ?, updated_at = ?
		WHERE user_id = ? AND xp_points = ? AND EXISTS (SELECT 1 FROM course_units WHERE track_id=? AND version=?)
	`, string(tracksJSON), profile.XPPoints, string(profile.FluencyTier), profile.UpdatedAt, profile.UserID, previousXP, targetTrack.ID, lesson.Revision)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not save your progress.")
		return
	}

	changed, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not verify your progress.")
		return
	}
	if changed == 0 {
		current, err := getLearningProfile(user.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not reload your progress.")
			return
		}
		for _, id := range current.CompletedTracks {
			if id == targetTrack.ID {
				writeJSON(w, http.StatusOK, CompleteTrackResponse{
					Success: true, Message: "Track was already completed",
					LearningProfile: current, NewTier: current.FluencyTier,
					Tracks: tracksWithStatus(courseTracks(units), current.CompletedTracks),
				})
				return
			}
		}
		writeError(w, http.StatusConflict, "Progress changed. Reload the track and try again.")
		return
	}

	writeJSON(w, http.StatusOK, CompleteTrackResponse{
		Success:         true,
		Message:         fmt.Sprintf("Completed %s (+%d XP)", targetTrack.Title, targetTrack.XPReward),
		LearningProfile: profile,
		XPEarned:        targetTrack.XPReward,
		NewTier:         profile.FluencyTier,
		Tracks:          tracksWithStatus(courseTracks(units), profile.CompletedTracks),
	})
}

type DailyPracticeResponse struct {
	Date      string `json:"date"`
	Category  string `json:"category"`
	Prompt    string `json:"prompt"`
	Answer    string `json:"answer"`
	Example   string `json:"example,omitempty"`
	Completed bool   `json:"completed"`
	Streak    int    `json:"streak"`
}

func handleGetDailyPractice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	user := currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to practice.")
		return
	}
	date := time.Now().UTC().Format("2006-01-02")
	english, entry, ok := dailyPracticeEntry(date)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "Daily practice content is unavailable.")
		return
	}
	completed, streak, err := practiceSummary(r.Context(), user.ID, date)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load your practice streak.")
		return
	}
	writeJSON(w, http.StatusOK, DailyPracticeResponse{Date: date, Category: "Greetings", Prompt: english, Answer: entry.Idoma, Example: entry.Example, Completed: completed, Streak: streak})
}

func handleCompleteDailyPractice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	user := currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sign in to record practice.")
		return
	}
	var req struct {
		Date   string `json:"date"`
		Answer string `json:"answer"`
	}
	if err := decodeJSON(w, r, &req, 4<<10); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid practice request.")
		return
	}
	date := time.Now().UTC().Format("2006-01-02")
	if req.Date != date {
		writeError(w, http.StatusConflict, "This daily practice has expired. Load today's practice and try again.")
		return
	}
	_, expected, ok := dailyPracticeEntry(date)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "Daily practice content is unavailable.")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Answer), strings.TrimSpace(expected.Idoma)) {
		writeError(w, http.StatusUnprocessableEntity, "Answer today's prompt correctly before recording practice.")
		return
	}
	_, err := db.ExecContext(r.Context(), `INSERT INTO learning_activity(user_id, activity_date) VALUES (?, ?) ON CONFLICT(user_id, activity_date) DO NOTHING`, user.ID, date)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not save your practice.")
		return
	}
	_, streak, err := practiceSummary(r.Context(), user.ID, date)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not update your streak.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"completed": true, "streak": streak})
}

func dailyPracticeEntry(date string) (string, WordEntry, bool) {
	entries := make([]string, 0, len(dict["greetings"]))
	for english, entry := range dict["greetings"] {
		if strings.TrimSpace(entry.Idoma) != "" {
			entries = append(entries, english)
		}
	}
	if len(entries) == 0 {
		return "", WordEntry{}, false
	}
	sort.Strings(entries)
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return "", WordEntry{}, false
	}
	english := entries[(day.YearDay()-1)%len(entries)]
	return english, dict["greetings"][english], true
}

// Read both values in one snapshot. A nested query would wait forever while
// the outer cursor owns the only connection in the configured pool.
func practiceSummary(ctx context.Context, userID, date string) (bool, int, error) {
	const query = `WITH RECURSIVE streak(day) AS (
		SELECT MAX(activity_date) FROM learning_activity
		WHERE user_id = ?1 AND activity_date BETWEEN date(?2, '-1 day') AND ?2
		UNION ALL
		SELECT a.activity_date FROM streak s JOIN learning_activity a
		  ON a.user_id = ?1 AND a.activity_date = date(s.day, '-1 day')
	)
	SELECT COALESCE(MAX(day) = ?2, 0), COUNT(day) FROM streak`
	var completed bool
	var length int
	err := db.QueryRowContext(ctx, query, userID, date).Scan(&completed, &length)
	return completed, length, err
}

// --- Media helpers ----------------------------------------------------------

var allowedUploadExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".mp3": true, ".ogg": true, ".wav": true, ".m4a": true,
	".mp4": true, ".webm": true,
}

func detectMediaMime(data []byte) (mime, ext string, ok bool) {
	detected := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(detected, "image/jpeg"):
		return "image/jpeg", ".jpg", true
	case strings.HasPrefix(detected, "image/png"):
		return "image/png", ".png", true
	case detected == "image/webp":
		return "image/webp", ".webp", true
	case detected == "audio/mpeg":
		return "audio/mpeg", ".mp3", true
	case detected == "audio/ogg", detected == "application/ogg":
		return "audio/ogg", ".ogg", true
	case detected == "audio/wave", detected == "audio/wav":
		return "audio/wav", ".wav", true
	case detected == "audio/mp4":
		return "audio/mp4", ".m4a", true
	case detected == "video/mp4":
		return "video/mp4", ".mp4", true
	case detected == "video/webm":
		return "video/webm", ".webm", true
	}
	return "", "", false
}

func safeMediaURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	if strings.HasPrefix(raw, "/uploads/") {
		return !strings.Contains(raw, "..")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
