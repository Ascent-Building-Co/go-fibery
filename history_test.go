package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHistoryDecode(t *testing.T) {
	var page HistoryPage
	if err := json.Unmarshal(readFixture(t, "history_search_response.json"), &page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(page.Items))
	}
	it := page.Items[0]
	if it.Action != "fibery.entity/update" || it.SequenceID != "18740668" || it.SchemaVersion != 22782 {
		t.Errorf("item header wrong: %+v", it)
	}
	if it.Type.Name != "Garden/Flower" || it.Entity.Name != "Rose" || it.Author.Name != "Eugene Kisel" {
		t.Errorf("refs wrong: %+v", it)
	}
	if len(it.ChangedValues) != 1 || it.ChangedValues[0].Field.Name != "workflow/state" {
		t.Errorf("changedValues wrong: %+v", it.ChangedValues)
	}
	if !page.NextPage.HasNext || page.NextPage.SinceItem != "120550073" {
		t.Errorf("nextPage wrong: %+v", page.NextPage)
	}
}

func TestSearchHistoryAllPaginates(t *testing.T) {
	var seenSince []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != historyPath {
			t.Errorf("path = %q", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		var req HistorySearch
		_ = json.Unmarshal(body, &req)
		seenSince = append(seenSince, req.SinceItem)
		if req.SinceItem == "" {
			_, _ = w.Write([]byte(`{"items":[{"id":"1"}],"nextPage":{"hasNext":true,"sinceItem":"cursor2"}}`))
		} else {
			_, _ = w.Write([]byte(`{"items":[{"id":"2"}],"nextPage":{"hasNext":false,"sinceItem":""}}`))
		}
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	all, err := c.SearchHistoryAll(context.Background(), HistorySearch{Limit: 50})
	if err != nil {
		t.Fatalf("SearchHistoryAll: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("want 2 changes, got %d", len(all))
	}
	if len(seenSince) != 2 || seenSince[0] != "" || seenSince[1] != "cursor2" {
		t.Errorf("cursor progression = %v", seenSince)
	}
}
