package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type bookTransport func(*http.Request) (*http.Response, error)

func (f bookTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBookstore(t *testing.T) {
	setupTestDB(t)
	defer cleanupTestDB()
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_books")
	t.Setenv("BOOK_PLATFORM_PERCENT", "20")
	t.Setenv("BOOK_SELLERS_JSON", "{}")
	seller := &User{ID: "user_oche"}
	buyer := &User{ID: "user_ada", Email: "buyer@example.com"}
	admin := &User{ID: "user_idoko", Role: "admin"}
	request := func(u *User, h http.HandlerFunc, method, path, body string, want int) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Range", "bytes=0-5")
		if u != nil {
			r = r.WithContext(context.WithValue(r.Context(), userContextKey, u))
		}
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d expected %d: %s", path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	upload := func(rights string, want int) LibraryItem {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		for k, v := range map[string]string{"title": "Idoma stories", "author": "Oche", "description": "Short stories", "kind": "book", "price_kobo": "200000", "sample_text": "Read this sample", "license": "all-rights-reserved", "rights": rights} {
			writer.WriteField(k, v)
		}
		part, _ := writer.CreateFormFile("file", "book.txt")
		io.WriteString(part, "Secret manuscript")
		writer.Close()
		r := httptest.NewRequest("POST", "/api/library", &buf)
		r.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()
		createLibraryItem(w, r.WithContext(context.WithValue(r.Context(), userContextKey, seller)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var book LibraryItem
		json.Unmarshal(w.Body.Bytes(), &book)
		return book
	}
	upload("no", 400)
	book := upload("yes", 201)
	if book.Status != "draft" || book.Price != 200000 {
		t.Fatal(book)
	}
	path := "/api/library/" + book.ID
	request(nil, handleLibraryByID, "GET", path, "", 404)
	publish := func(want int) {
		request(admin, handleLibraryByID, "PATCH", path+"/status", `{"status":"published"}`, want)
	}
	publish(409)
	t.Setenv("BOOK_SELLERS_JSON", `{"user_oche":"ACCT_test"}`)
	publish(200)
	for _, u := range []*User{nil, buyer} {
		for _, method := range []string{"HEAD", "GET"} {
			request(u, handleLibraryByID, method, path+"/file?inline=1", "", 403)
		}
		detail := request(u, handleLibraryByID, "GET", path, "", 200)
		if strings.Contains(detail, "Secret") || strings.Contains(detail, "file_url") || !strings.Contains(detail, "Read this sample") {
			t.Fatal(detail)
		}
	}
	if strings.Contains(request(nil, handleBooks, "GET", "/api/books", "", 200), book.ID) {
		t.Fatal("legacy list exposed paid title")
	}
	if strings.Contains(request(nil, listLibrary, "GET", "/api/library?q=Secret", "", 200), book.ID) {
		t.Fatal("private search match")
	}
	var ref string
	amount := 1
	status := "success"
	calls := 0
	old := bookClient
	defer func() { bookClient = old }()
	bookClient = &http.Client{Transport: bookTransport(func(r *http.Request) (*http.Response, error) {
		reply := func(v string) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(v))}, nil
		}
		if r.Method == "POST" {
			calls++
			var data map[string]any
			json.NewDecoder(r.Body).Decode(&data)
			if data["amount"] != float64(200000) || data["transaction_charge"] != float64(40000) || data["subaccount"] != "ACCT_test" {
				t.Fatal(data)
			}
			ref = data["reference"].(string)
			return reply(fmt.Sprintf(`{"status":true,"data":{"authorization_url":"https://checkout.paystack.com/test","reference":%q}}`, ref))
		}
		return reply(fmt.Sprintf(`{"status":true,"data":{"reference":%q,"amount":%d,"status":%q,"currency":"NGN","domain":"test"}}`, ref, amount, status))
	})}
	checkout := func(want int) {
		request(buyer, bookCheckout, "POST", "/api/store/checkout", `{"id":"`+book.ID+`"}`, want)
	}
	checkout(200)
	verify := "/api/store/verify?reference=" + ref
	request(buyer, bookVerify, "POST", verify, "", 409)
	request(buyer, handleLibraryByID, "GET", path+"/file", "", 403)
	amount = 200000
	status = "pending"
	checkout(200)
	if calls != 1 {
		t.Fatal("duplicate checkout")
	}
	status = "success"
	request(seller, bookVerify, "POST", verify, "", 409)
	event := `{"event":"charge.success","data":{"reference":"` + ref + `"}}`
	request(nil, bookWebhook, "POST", "/api/store/webhook", event, 401)
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/api/store/webhook", strings.NewReader(event))
		mac := hmac.New(sha512.New, []byte("sk_test_books"))
		mac.Write([]byte(event))
		r.Header.Set("x-paystack-signature", hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		bookWebhook(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	request(buyer, bookVerify, "POST", verify, "", 200)
	checkout(409)
	if request(buyer, handleLibraryByID, "GET", path+"/file", "", 206) != "Secret" {
		t.Fatal("unreadable")
	}
	request(nil, handleLibraryByID, "GET", path+"/file", "", 403)
	if !strings.Contains(request(buyer, listLibrary, "GET", "/api/library?shelf=purchased", "", 200), book.ID) {
		t.Fatal("missing purchase")
	}
	sales := request(seller, listLibrary, "GET", "/api/library?shelf=seller", "", 200)
	if !strings.Contains(sales, `"earnings_kobo":160000`) || !strings.Contains(sales, `"sales":1`) {
		t.Fatal(sales)
	}
	status = "reversed"
	request(buyer, bookVerify, "POST", verify, "", 200)
	request(buyer, handleLibraryByID, "GET", path+"/file", "", 403)
}
