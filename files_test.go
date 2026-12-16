package fibery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const fileAnswer = `{"fibery/id":"f1","fibery/name":"r.pdf","fibery/content-type":"application/pdf","fibery/secret":"s3cr3t","fibery/content-length":5,"fibery/checksum":"abc","fibery/rank":0,"fibery/temp?":false}`

// UploadFile sends the content as the "file" part of a form, under its
// name and type, and returns the file Fibery made.
func TestUploadFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/files" || r.Header.Get("Authorization") != "Token key" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(f)
		if string(body) != "hello" || h.Filename != `r "1".pdf` || h.Header.Get("Content-Type") != "application/pdf" {
			t.Errorf("part %q %q %q", body, h.Filename, h.Header.Get("Content-Type"))
		}
		_, _ = w.Write([]byte(fileAnswer))
	}))
	defer srv.Close()
	c := New("x", "key", WithBaseURL(srv.URL))
	got, err := c.UploadFile(context.Background(), `r "1".pdf`, "application/pdf", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (File{ID: "f1", Name: "r.pdf", ContentType: "application/pdf", Secret: "s3cr3t", ContentLength: 5, Checksum: "abc"}); got != want {
		t.Errorf("got %+v", got)
	}
	if _, err := c.UploadFile(context.Background(), "", "", strings.NewReader("x")); err == nil {
		t.Error("a file with no name was uploaded")
	}
}

// A content that fails as it is read fails the upload, and a refusal is
// an APIError.
func TestUploadFileFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
	}))
	defer srv.Close()
	c := New("x", "key", WithBaseURL(srv.URL))
	var api *APIError
	if _, err := c.UploadFile(context.Background(), "a.txt", "", strings.NewReader("x")); !errors.As(err, &api) || api.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("err = %v", err)
	}
	broken := io.MultiReader(strings.NewReader("x"), errReader{})
	if _, err := c.UploadFile(context.Background(), "a.txt", "", broken); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

// UploadFileFromURL has Fibery fetch the file itself. The address may be
// a key to the content, so no error says it.
func TestUploadFileFromURL(t *testing.T) {
	var asked map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/files/from-url" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &asked)
		if status != http.StatusOK {
			http.Error(w, "could not fetch "+asked["url"].(string), status)
			return
		}
		_, _ = w.Write([]byte(fileAnswer))
	}))
	defer srv.Close()
	c := New("x", "key", WithBaseURL(srv.URL), WithRetries(0))
	got, err := c.UploadFileFromURL(context.Background(), "https://files.example/signed?sig=KEY", "r.pdf")
	if err != nil || got.ID != "f1" || got.Secret != "s3cr3t" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if asked["url"] != "https://files.example/signed?sig=KEY" || asked["name"] != "r.pdf" || len(asked) != 2 {
		t.Errorf("asked %v", asked)
	}
	status = http.StatusBadRequest
	var api *APIError
	if _, err := c.UploadFileFromURL(context.Background(), "https://files.example/signed?sig=KEY", "r.pdf"); !errors.As(err, &api) || api.Status != http.StatusBadRequest || strings.Contains(err.Error(), "KEY") {
		t.Errorf("err = %v", err)
	}
}

// DownloadFile reads a file's content by its secret, as a stream the
// caller closes. The secret is a key to the content, so no error says it.
func TestDownloadFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Token key" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.URL.Path != "/api/files/s3cr3t" {
			http.Error(w, "Not Found "+r.URL.Path, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	c := New("x", "key", WithBaseURL(srv.URL))
	body, err := c.DownloadFile(context.Background(), "s3cr3t")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	if body.Close(); string(got) != "hello" {
		t.Errorf("got %q", got)
	}
	var api *APIError
	if _, err := c.DownloadFile(context.Background(), "0ther-s3cret"); !errors.As(err, &api) || api.Status != http.StatusNotFound || strings.Contains(err.Error(), "0ther") {
		t.Errorf("err = %v", err)
	}
	if _, err := c.DownloadFile(context.Background(), "../commands"); err == nil {
		t.Error("a secret that is a path was asked for")
	}
}
