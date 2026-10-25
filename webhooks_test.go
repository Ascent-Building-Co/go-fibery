package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebhookCRUD(t *testing.T) {
	var method, path string
	var reqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		reqBody, _ = io.ReadAll(r.Body)
		switch {
		case r.Method == "GET":
			_, _ = w.Write([]byte(`[{"id":17,"url":"https://ex.com","type":"Garden/Flower","state":"active","version":2}]`))
		case r.Method == "POST":
			_, _ = w.Write([]byte(`{"id":18,"url":"https://ex.com/hook","type":"Garden/Flower","state":"active","version":"2","runs":[]}`))
		case r.Method == "DELETE":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	list, err := c.ListWebhooks(ctx)
	if err != nil {
		t.Fatalf("ListWebhooks: %v", err)
	}
	// Fibery sends the id as a number.
	if len(list) != 1 || list[0].ID != "17" || list[0].Version != "2" || list[0].Type != "Garden/Flower" {
		t.Errorf("list = %+v", list)
	}

	wh, err := c.CreateWebhook(ctx, "https://ex.com/hook", "Garden/Flower")
	if err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}
	if wh.ID != "18" || wh.Version != "2" { // the docs give version as a string
		t.Errorf("created = %+v", wh)
	}
	var body map[string]string
	_ = json.Unmarshal(reqBody, &body)
	if body["url"] != "https://ex.com/hook" || body["type"] != "Garden/Flower" {
		t.Errorf("create body = %v", body)
	}

	if err := c.DeleteWebhook(ctx, wh.ID); err != nil {
		t.Fatalf("DeleteWebhook: %v", err)
	}
	if method != "DELETE" || path != webhooksPath+"/18" {
		t.Errorf("delete req = %s %s", method, path)
	}
}

func TestParseWebhookPayload(t *testing.T) {
	body := []byte(`{
		"sequenceId": 42,
		"authorId": "u1",
		"creationDate": "2026-07-30T00:00:00Z",
		"command": {"correlationId": "c1"},
		"effects": [
			{"effect":"fibery.entity/update","id":"e1","type":"Garden/Flower",
			 "values":{"Garden/Name":"Rose"},"valuesBefore":{"Garden/Name":"Tulip"}}
		]
	}`)
	p, err := ParseWebhookPayload(body)
	if err != nil {
		t.Fatalf("ParseWebhookPayload: %v", err)
	}
	if p.AuthorID != "u1" || p.Command.CorrelationID != "c1" {
		t.Errorf("payload header = %+v", p)
	}
	if len(p.Effects) != 1 {
		t.Fatalf("want 1 effect, got %d", len(p.Effects))
	}
	e := p.Effects[0]
	if e.Effect != "fibery.entity/update" || e.Values["Garden/Name"] != "Rose" || e.ValuesBefore["Garden/Name"] != "Tulip" {
		t.Errorf("effect = %+v", e)
	}
}

func TestParseWebhookCollectionEffect(t *testing.T) {
	body := []byte(`{
		"command": {"correlationId": "c1"},
		"effects": [
			{"effect":"fibery.entity/add-collection-items","id":"e1","type":"Cricket/Player",
			 "field":"user/Former~Teams","items":[{"fibery/id":"t1"}]}
		]
	}`)
	p, err := ParseWebhookPayload(body)
	if err != nil {
		t.Fatalf("ParseWebhookPayload: %v", err)
	}
	e := p.Effects[0]
	if e.Field != "user/Former~Teams" || len(e.Items) != 1 || e.Items[0]["fibery/id"] != "t1" {
		t.Errorf("effect = %+v", e)
	}
}
