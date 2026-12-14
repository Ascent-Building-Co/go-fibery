package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// answering serves /api/commands with answer, and keeps what was asked.
func answering(t *testing.T, answer *string, asked *[]map[string]any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*asked = nil
		_ = json.Unmarshal(body, asked)
		_, _ = w.Write([]byte(*answer))
	}))
	t.Cleanup(srv.Close)
	return New("x", "secret", WithBaseURL(srv.URL))
}

// Me asks for the user whose id is "$my-id", a parameter Fibery fills in
// itself: none is sent.
func TestMe(t *testing.T) {
	answer := `[{"success":true,"result":[{"fibery/id":"u-1"}]}]`
	var asked []map[string]any
	c := answering(t, &answer, &asked)
	id, err := c.Me(context.Background())
	if err != nil || id != "u-1" {
		t.Fatalf("Me = %q, %v", id, err)
	}
	sent, _ := json.Marshal(asked)
	if !strings.Contains(string(sent), `"q/from":"fibery/user"`) || !strings.Contains(string(sent), `"q/where":["=",["fibery/id"],"$my-id"]`) || strings.Contains(string(sent), `"params"`) {
		t.Errorf("asked %s", sent)
	}
	answer = `[{"success":true,"result":[]}]`
	if id, err := c.Me(context.Background()); err == nil {
		t.Errorf("no user: Me = %q, want an error", id)
	}
}

// CapabilitySources decodes each user's sources, and Capabilities is what
// a user holds on the whole database.
func TestCapabilitySources(t *testing.T) {
	answer := `[{"success":true,"result":{
		"u-1":[{"source":"source/type","capabilities":["entity.read","entity.update"]},
		       {"source":"source/app-via-user-group","user-group-type":"fibery/user-group","group-type":"user-group/admin","user-group-id":"g-1","access-template":"app.access/architect+"}],
		"u-2":[{"source":"source/other","capabilities":["entity.delete"]},{"source":"source/type","capabilities":["entity.read"]}]}}]`
	var asked []map[string]any
	c := answering(t, &answer, &asked)
	got, err := c.CapabilitySources(context.Background(), "Garden/Flower")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	args, _ := asked[0]["args"].(map[string]any)
	if asked[0]["command"] != "fibery.type/query-capability-sources" || args["type"] != "Garden/Flower" {
		t.Errorf("asked %v", asked)
	}
	how := got["u-1"][1]
	if how.Source != "source/app-via-user-group" || how.AccessTemplate != "app.access/architect+" || how.GroupType != "user-group/admin" || how.UserGroupID != "g-1" {
		t.Errorf("how u-1 came by it: %+v", how)
	}
	if caps := Capabilities(got["u-1"]); !slices.Equal(caps, []string{CapRead, CapUpdate}) {
		t.Errorf("u-1 holds %v", caps)
	}
	// Only what is held on the whole database counts.
	if caps := Capabilities(got["u-2"]); !slices.Equal(caps, []string{CapRead}) {
		t.Errorf("u-2 holds %v", caps)
	}
	if caps := Capabilities(got["nobody"]); len(caps) != 0 {
		t.Errorf("nobody holds %v", caps)
	}
	// A database that isn't there answers with nobody, and no error.
	answer = `[{"success":true,"result":{}}]`
	if got, err := c.CapabilitySources(context.Background(), "Garden/None"); err != nil || len(got) != 0 {
		t.Errorf("no database: %v, %v", got, err)
	}
}

// A webhook's runs are typed, whether Fibery gives a number as one or in
// a string.
func TestWebhookRuns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":7,"url":"https://x/hook","type":"Garden/Flower","state":"active","runs":[
			{"http_status":"500","elapsed_time":"0.25","request_time":"2026-12-13T10:00:00.000Z"},
			{"http_status":200,"elapsed_time":12,"request_time":"2026-12-13T09:00:00Z"},
			{"http_status":null,"elapsed_time":"19","request_time":"not a time","error":"Web hook trigger failed."}]},
			{"id":8,"url":"https://y/hook","type":"Garden/Seed"}]`))
	}))
	defer srv.Close()
	list, err := New("x", "secret", WithBaseURL(srv.URL)).ListWebhooks(context.Background())
	if err != nil || len(list) != 2 || len(list[0].Runs) != 3 || len(list[1].Runs) != 0 {
		t.Fatalf("list %+v, %v", list, err)
	}
	runs := list[0].Runs
	if runs[0].HTTPStatus != 500 || runs[0].ElapsedTime != 0.25 || !runs[0].RequestTime.Equal(time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("first run %+v", runs[0])
	}
	if runs[1].HTTPStatus != 200 || runs[1].ElapsedTime != 12 || runs[1].RequestTime.Hour() != 9 {
		t.Errorf("second run %+v", runs[1])
	}
	if runs[2].HTTPStatus != 0 || !runs[2].RequestTime.IsZero() || runs[2].ElapsedTime != 19 || runs[2].Error != "Web hook trigger failed." || runs[0].Error != "" {
		t.Errorf("a run with nothing readable: %+v", runs[2])
	}
	if runs[0].Failed() != true || runs[1].Failed() != false || runs[2].Failed() != true {
		t.Errorf("failed: %v %v %v", runs[0].Failed(), runs[1].Failed(), runs[2].Failed())
	}
}
