package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueryCommandShape(t *testing.T) {
	q := Query{
		From:    "Garden/Flower",
		Select:  []any{"fibery/id", "Garden/Name"},
		Where:   []any{">", []any{"Garden/Height"}, "$h"},
		OrderBy: []any{[]any{[]any{"Garden/Name"}, "q/asc"}},
		Limit:   100,
		Offset:  10,
	}
	cmd := queryCommand(q, map[string]any{"$h": "1.5"})
	b, err := json.Marshal(cmd)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	if got["command"] != CmdEntityQuery {
		t.Errorf("command = %v", got["command"])
	}
	args := got["args"].(map[string]any)
	query := args["query"].(map[string]any)
	if query["q/from"] != "Garden/Flower" {
		t.Errorf("q/from = %v", query["q/from"])
	}
	if query["q/limit"].(float64) != 100 || query["q/offset"].(float64) != 10 {
		t.Errorf("limit/offset = %v/%v", query["q/limit"], query["q/offset"])
	}
	params := args["params"].(map[string]any)
	if params["$h"] != "1.5" {
		t.Errorf("params = %v", params)
	}
}

func TestQueryEntitiesAndInto(t *testing.T) {
	result := `[{"fibery/id":"1","Garden/Name":"Rose"},{"fibery/id":"2","Garden/Name":"Tulip"}]`
	srv := commandServer(t, `[{"success":true,"result":`+result+`}]`, nil)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	ents, err := c.QueryEntities(context.Background(), Query{From: "Garden/Flower", Limit: 10}, nil)
	if err != nil {
		t.Fatalf("QueryEntities: %v", err)
	}
	if len(ents) != 2 || ents[0]["Garden/Name"] != "Rose" {
		t.Errorf("ents = %+v", ents)
	}

	type flower struct {
		ID   string `json:"fibery/id"`
		Name string `json:"Garden/Name"`
	}
	rows, err := QueryInto[flower](context.Background(), c, Query{From: "Garden/Flower", Limit: 10}, nil)
	if err != nil {
		t.Fatalf("QueryInto: %v", err)
	}
	if len(rows) != 2 || rows[1].Name != "Tulip" || rows[1].ID != "2" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestCreateUpdateDeleteEntity(t *testing.T) {
	var reqBodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reqBodies = append(reqBodies, body)
		var batch []Command
		_ = json.Unmarshal(body, &batch)
		switch batch[0].Command {
		case CmdEntityCreate:
			_, _ = w.Write([]byte(`[{"success":true,"result":{"fibery/id":"new-id","Garden/Name":"Rose"}}]`))
		case CmdEntityUpdate:
			_, _ = w.Write([]byte(`[{"success":true,"result":{"fibery/id":"new-id","Garden/Name":"Daisy"}}]`))
		case CmdEntityDelete:
			_, _ = w.Write([]byte(`[{"success":true,"result":null}]`))
		default:
			t.Errorf("unexpected command %q", batch[0].Command)
		}
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	created, err := c.CreateEntity(ctx, "Garden/Flower", Entity{"Garden/Name": "Rose"})
	if err != nil {
		t.Fatalf("CreateEntity: %v", err)
	}
	if created["fibery/id"] != "new-id" {
		t.Errorf("created = %+v", created)
	}

	updated, err := c.UpdateEntity(ctx, "Garden/Flower", Entity{"fibery/id": "new-id", "Garden/Name": "Daisy"})
	if err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}
	if updated["Garden/Name"] != "Daisy" {
		t.Errorf("updated = %+v", updated)
	}

	if err := c.DeleteEntity(ctx, "Garden/Flower", "new-id"); err != nil {
		t.Fatalf("DeleteEntity: %v", err)
	}
}

func TestUpdateEntityRequiresID(t *testing.T) {
	c := New("x", "secret")
	if _, err := c.UpdateEntity(context.Background(), "T", Entity{"Garden/Name": "x"}); err == nil {
		t.Fatal("want error when fibery/id missing")
	}
}

func TestBatchEntities(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":{"fibery/id":"a"}},{"success":true,"result":{"fibery/id":"b"}}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	created, err := c.CreateEntities(context.Background(), "Garden/Flower", []Entity{
		{"Garden/Name": "A"}, {"Garden/Name": "B"},
	})
	if err != nil {
		t.Fatalf("CreateEntities: %v", err)
	}
	if len(batch) != 2 || batch[0].Command != CmdEntityCreate {
		t.Fatalf("batch = %+v", batch)
	}
	if len(created) != 2 || created[0]["fibery/id"] != "a" || created[1]["fibery/id"] != "b" {
		t.Errorf("created = %+v", created)
	}
}

func TestQueryAllPaginates(t *testing.T) {
	// pageSize 2: first call returns 2 (full page), second returns 1 (short → stop).
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var batch []Command
		_ = json.Unmarshal(body, &batch)
		args := batch[0].Args.(map[string]any)
		query := args["query"].(map[string]any)
		offset := query["q/offset"]
		calls++
		if offset == nil || offset.(float64) == 0 {
			_, _ = w.Write([]byte(`[{"success":true,"result":[{"fibery/id":"1"},{"fibery/id":"2"}]}]`))
		} else {
			_, _ = w.Write([]byte(`[{"success":true,"result":[{"fibery/id":"3"}]}]`))
		}
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	all, err := c.QueryAll(context.Background(), Query{From: "Garden/Flower"}, nil, 2)
	if err != nil {
		t.Fatalf("QueryAll: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("want 3 entities, got %d", len(all))
	}
	if calls != 2 {
		t.Errorf("want 2 calls, got %d", calls)
	}
}

func TestUpsertEntities(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":[{"fibery/id":"a"}]}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	out, err := c.UpsertEntities(context.Background(), "Garden/Flower", "Garden/Name", ConflictUpdateLatest,
		[]Entity{{"Garden/Name": "Rose"}})
	if err != nil {
		t.Fatalf("UpsertEntities: %v", err)
	}
	if len(batch) != 1 || batch[0].Command != CmdEntityBatchUpsert {
		t.Fatalf("batch = %+v", batch)
	}
	if len(out) != 1 || out[0]["fibery/id"] != "a" {
		t.Errorf("out = %+v", out)
	}
}

// Fibery refuses an upserted entity without a "fibery/id", so one is added
// where missing, without touching the caller's entities.
func TestUpsertEntitiesSendsIDs(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":[]}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	entities := []Entity{{"Garden/Name": "Rose"}, {"Garden/Name": "Tulip", "fibery/id": "given"}}
	if _, err := c.UpsertEntities(context.Background(), "Garden/Flower", "Garden/Name", ConflictUpdateLatest, entities); err != nil {
		t.Fatalf("UpsertEntities: %v", err)
	}
	if _, ok := entities[0]["fibery/id"]; ok {
		t.Error("the caller's entity was changed")
	}
	sent := batch[0].Args.(map[string]any)["entities"].([]any)
	generated, _ := sent[0].(map[string]any)["fibery/id"].(string)
	if len(generated) != 36 || generated[14] != '4' {
		t.Errorf("want a generated v4 UUID, got %q", generated)
	}
	if id := sent[1].(map[string]any)["fibery/id"]; id != "given" {
		t.Errorf("the caller's id should be kept, got %v", id)
	}
}
