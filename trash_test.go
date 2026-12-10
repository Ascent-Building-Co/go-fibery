package fibery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TrashedEntity asks the trash for one entity's delete and returns it.
func TestTrashedEntity(t *testing.T) {
	var asked map[string]any
	answer := `{"items":[{"id":"2364422","action":"fibery.entity/delete","date":"2026-12-10T01:33:03.803Z","sequenceId":"363848",
		"type":{"id":"t1","name":"Bridge Test/Test Record"},"entity":{"id":"e1","name":"a record","exist":false,"publicId":"59","capabilities":{"restore":true}}}],
		"nextPage":{"hasNext":false,"sinceItem":""}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/history/v2/trash-bin" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &asked)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	got, err := c.TrashedEntity(context.Background(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "2364422" || got.Date != "2026-12-10T01:33:03.803Z" || got.SequenceID != "363848" || got.Entity.ID != "e1" || got.Entity.PublicID != "59" {
		t.Errorf("got %+v", got)
	}
	where, _ := asked["where"].([]any)
	if len(where) != 1 || asked["limit"] != float64(1) || asked["flags"] == nil {
		t.Fatalf("asked %v", asked)
	}
	clause, _ := where[0].(map[string]any)
	ids, _ := clause["value"].([]any)
	if clause["field"] != "entityId" || clause["operator"] != "in" || len(ids) != 1 || ids[0] != "e1" {
		t.Errorf("where %v", clause)
	}

	// An entity the trash doesn't hold.
	answer = `{"items":[],"nextPage":{"hasNext":false,"sinceItem":""}}`
	if _, err := c.TrashedEntity(context.Background(), "e2"); !errors.Is(err, ErrNotInTrash) {
		t.Errorf("err = %v, want ErrNotInTrash", err)
	}
	// An answer about another entity is not taken for this one's.
	answer = `{"items":[{"id":"1","date":"d","entity":{"id":"other"}}]}`
	if _, err := c.TrashedEntity(context.Background(), "e2"); !errors.Is(err, ErrNotInTrash) {
		t.Errorf("another entity's delete: err = %v, want ErrNotInTrash", err)
	}
}

// Undelete names each delete by its id and date.
func TestUndelete(t *testing.T) {
	var sent string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/undo/v1/undelete" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"1 Entity was restored"}`))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	del := HistoryChange{ID: "2364422", Date: "2026-12-10T01:33:03.803Z", SequenceID: "363848", Entity: HistoryRef{ID: "e1"}}
	if err := c.Undelete(context.Background(), del); err != nil {
		t.Fatal(err)
	}
	if want := `{"historyLogItems":[{"id":"2364422","date":"2026-12-10T01:33:03.803Z"}]}`; sent != want {
		t.Errorf("sent %s, want %s", sent, want)
	}
	status = http.StatusBadRequest
	var apiErr *APIError
	if err := c.Undelete(context.Background(), del); !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		t.Errorf("a refused undelete: %v", err)
	}
	sent = ""
	if err := c.Undelete(context.Background()); err != nil || sent != "" {
		t.Errorf("nothing to undelete: %v, sent %q", err, sent)
	}
}
