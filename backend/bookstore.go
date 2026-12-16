package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func migrateBookstore(d *sql.DB) error {
	for _, col := range []struct{ name, definition string }{
		{"price_kobo", "INTEGER NOT NULL DEFAULT 0 CHECK(price_kobo>=0)"}, {"sample_text", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := addColumnIfMissing(d, "library_items", col.name, "ALTER TABLE library_items ADD COLUMN "+col.name+" "+col.definition); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS book_orders(
 reference TEXT PRIMARY KEY, book_id TEXT NOT NULL REFERENCES library_items(id),
 buyer TEXT NOT NULL REFERENCES users(id), seller TEXT NOT NULL REFERENCES users(id),
 amount INTEGER NOT NULL CHECK(amount>0), fee INTEGER NOT NULL CHECK(fee>=0 AND fee<amount),
 subaccount TEXT NOT NULL, checkout TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL CHECK(state IN ('pending','paid','closed','reversed')),
 created INTEGER NOT NULL, paid_at INTEGER)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS active_book_purchase ON book_orders(buyer,book_id) WHERE state IN ('paid','pending')`,
		`CREATE INDEX IF NOT EXISTS seller_books ON book_orders(seller,state,book_id)`,
	} {
		if _, err := d.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

const ownedSQL = `EXISTS(SELECT 1 FROM book_orders o WHERE o.book_id=library_items.id AND o.buyer=? AND o.state='paid')`

func readerID(u *User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

func (b *LibraryItem) protect(u *User) {
	if b.Price > 0 && !b.Owned && !canCurate(u) && readerID(u) != b.UploadedBy {
		b.Locked = true
		b.FileURL = ""
		b.HasFile = false
		b.ContentText = ""
	}
}

var subaccountPattern = regexp.MustCompile("^ACCT_[a-zA-Z0-9]+$")

// Only the operator can bind a verified payout account. The browser never supplies split terms.
func sellerTerms(id string) (string, int64, bool) {
	var sellers map[string]string
	pct, err := strconv.ParseInt(os.Getenv("BOOK_PLATFORM_PERCENT"), 10, 64)
	if json.Unmarshal([]byte(os.Getenv("BOOK_SELLERS_JSON")), &sellers) != nil {
		return "", pct, false
	}
	return sellers[id], pct, err == nil && pct > 0 && pct < 100 && subaccountPattern.MatchString(sellers[id]) && os.Getenv("PAYSTACK_SECRET_KEY") != ""
}

var bookClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type paymentData struct {
	URL       string `json:"authorization_url"`
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Domain    string `json:"domain"`
}

func paystack(ctx context.Context, path string, payload any) (paymentData, error) {
	var result struct {
		Status bool
		Data   paymentData
	}
	var body bytes.Buffer
	method := "GET"
	if payload != nil {
		method = "POST"
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return result.Data, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.paystack.co/"+path, &body)
	if err != nil {
		return result.Data, err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("PAYSTACK_SECRET_KEY"))
	req.Header.Set("Content-Type", "application/json")
	response, err := bookClient.Do(req)
	if err != nil {
		return result.Data, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil || !result.Status {
		return result.Data, errors.New("payment service unavailable")
	}
	return result.Data, nil
}

func bookCheckout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	u := currentUser(r)
	if !allowRate(w, r, "books:"+u.ID, 30, time.Minute) {
		return
	}
	var input struct {
		ID string `json:"id"`
	}
	if decodeJSON(w, r, &input, 2048) != nil || !emailRe.MatchString(u.Email) {
		writeError(w, 400, "A book and an account email are required.")
		return
	}
	b, err := getLibraryItem(input.ID, u)
	if err != nil || b.Status != "published" || b.Price <= 0 || b.Owned || b.UploadedBy == u.ID {
		writeError(w, 409, "This book is unavailable or already yours.")
		return
	}
	account, pct, ok := sellerTerms(b.UploadedBy)
	if !ok {
		writeError(w, 503, "Checkout is unavailable until seller payments are configured.")
		return
	}
	ref := "book-" + uuid.NewString()
	fee := b.Price * pct / 100
	ctx := r.Context()
	// Recover an interrupted initialization. Never expire a URL already delivered.
	if _, err = db.ExecContext(ctx, `UPDATE book_orders SET state='closed'
 WHERE buyer=? AND book_id=? AND state='pending' AND checkout='' AND created<?`, u.ID, b.ID, time.Now().Add(-2*time.Minute).Unix()); err != nil {
		writeError(w, 503, "Could not check existing orders.")
		return
	}
	// Reserve one purchase across double clicks, tabs and concurrent requests.
	res, err := db.ExecContext(ctx, `INSERT INTO book_orders(reference,book_id,buyer,seller,amount,fee,subaccount,state,created)
 SELECT ?,id,?,uploaded_by,price_kobo,?,?,'pending',? FROM library_items
 WHERE id=? AND status='published' AND price_kobo=? AND uploaded_by=? ON CONFLICT DO NOTHING`, ref, u.ID, fee, account, time.Now().Unix(), b.ID, b.Price, b.UploadedBy)
	if err != nil {
		writeError(w, 503, "Could not start payment.")
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		writeError(w, 503, "Could not confirm order.")
		return
	}
	if n == 0 {
		var link string
		err = db.QueryRowContext(ctx, "SELECT reference,checkout FROM book_orders WHERE book_id=? AND buyer=? AND state='pending'", b.ID, u.ID).Scan(&ref, &link)
		if err != nil || link == "" {
			writeError(w, 409, "Checkout in progress. Refresh your purchases shortly.")
			return
		}
		state, err := verifyOrder(ctx, ref, u.ID)
		if err != nil {
			writeError(w, 503, "Could not check the previous payment. Try again.")
			return
		}
		if state == "closed" || state == "reversed" {
			writeError(w, 409, "Previous checkout ended. Start a new purchase.")
			return
		}
		if state == "paid" {
			link = ""
		}
		writeJSON(w, 200, map[string]string{"url": link, "state": state})
		return
	}
	callback := os.Getenv("BOOK_CALLBACK_URL")
	if callback == "" {
		callback = "https://www.idlang.com.ng/?view=library"
	}
	data, err := paystack(ctx, "transaction/initialize", map[string]any{"email": u.Email, "amount": b.Price, "currency": "NGN", "reference": ref, "subaccount": account, "transaction_charge": fee, "bearer": "account", "callback_url": callback})
	link, e := url.Parse(data.URL)
	if err != nil || e != nil || link.Scheme != "https" || link.Host != "checkout.paystack.com" || data.Reference != ref {
		db.Exec("UPDATE book_orders SET state='closed' WHERE reference=? AND state='pending'", ref)
		writeError(w, 502, "Could not open Paystack. Please retry.")
		return
	}
	res, err = db.Exec("UPDATE book_orders SET checkout=? WHERE reference=? AND state='pending'", data.URL, ref)
	if err != nil {
		writeError(w, 503, "Could not save checkout.")
		return
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		writeError(w, 409, "Checkout changed. Please retry.")
		return
	}
	writeJSON(w, 200, map[string]string{"url": data.URL, "state": "pending"})
}

// A callback or webhook is only a hint. Check the stored order against Paystack.
func verifyOrder(ctx context.Context, ref, buyer string) (string, error) {
	var amount int64
	var state string
	err := db.QueryRowContext(ctx, `SELECT amount,state FROM book_orders WHERE reference=? AND (?='' OR buyer=?)`, ref, buyer, buyer).Scan(&amount, &state)
	if err != nil || state == "reversed" || state == "closed" {
		return state, err
	}
	data, err := paystack(ctx, "transaction/verify/"+url.PathEscape(ref), nil)
	if err != nil {
		return "", err
	}
	domain := "live"
	if strings.HasPrefix(os.Getenv("PAYSTACK_SECRET_KEY"), "sk_test_") {
		domain = "test"
	}
	if data.Reference != ref || data.Amount != amount || data.Currency != "NGN" || data.Domain != domain {
		return "", errors.New("payment mismatch")
	}
	switch data.Status {
	case "success":
		_, err = db.ExecContext(ctx, "UPDATE book_orders SET state='paid',paid_at=?,checkout='' WHERE reference=? AND state='pending'", time.Now().Unix(), ref)
	case "failed", "abandoned":
		_, err = db.ExecContext(ctx, "UPDATE book_orders SET state='closed',checkout='' WHERE reference=? AND state='pending'", ref)
	case "reversed":
		_, err = db.ExecContext(ctx, "UPDATE book_orders SET state='reversed',checkout='' WHERE reference=?", ref)
	}
	if err != nil {
		return "", err
	}
	err = db.QueryRowContext(ctx, "SELECT state FROM book_orders WHERE reference=?", ref).Scan(&state)
	return state, err
}

func bookVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	buyer := currentUser(r).ID
	if !allowRate(w, r, "book-verify:"+buyer, 30, time.Minute) {
		return
	}
	state, err := verifyOrder(r.Context(), r.URL.Query().Get("reference"), buyer)
	if err != nil {
		writeError(w, 409, "Cannot confirm this order. Check your purchases before retrying.")
		return
	}
	writeJSON(w, 200, map[string]string{"state": state})
}

func bookWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		methodNotAllowed(w, "POST")
		return
	}
	key := os.Getenv("PAYSTACK_SECRET_KEY")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	sig, e := hex.DecodeString(r.Header.Get("x-paystack-signature"))
	mac := hmac.New(sha512.New, []byte(key))
	mac.Write(body)
	if key == "" || err != nil || e != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		w.WriteHeader(401)
		return
	}
	var event struct {
		Event string
		Data  struct {
			Reference            string
			TransactionReference string `json:"transaction_reference"`
			Transaction          json.RawMessage
		}
	}
	if json.Unmarshal(body, &event) != nil {
		w.WriteHeader(400)
		return
	}
	ref := event.Data.Reference
	switch event.Event {
	case "charge.success":
	case "refund.processed", "charge.dispute.create", "charge.dispute.resolve":
		ref = event.Data.TransactionReference
		if ref == "" {
			var txn struct{ Reference string }
			if json.Unmarshal(event.Data.Transaction, &txn) == nil {
				ref = txn.Reference
			}
		}
	default:
		w.WriteHeader(200)
		return
	}
	if strings.HasPrefix(ref, "book-") {
		state, err := verifyOrder(r.Context(), ref, "")
		if (err != nil && !errors.Is(err, sql.ErrNoRows)) || state == "pending" {
			w.WriteHeader(503)
			return
		}
	}
	w.WriteHeader(200)
}
