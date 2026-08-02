package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSyncStatusDecode(t *testing.T) {
	var s SyncStatus
	if err := json.Unmarshal(readFixture(t, "sync_status.json"), &s); err != nil {
		t.Fatalf("decode sync status: %v", err)
	}
	if s.State != SyncStateCompleted {
		t.Errorf("state = %q", s.State)
	}
	if s.AppID == "" || s.ID == "" {
		t.Errorf("missing id/appId: %+v", s)
	}
	if _, ok := s.Stats["flower"]; !ok {
		t.Errorf("stats missing flower key: %+v", s.Stats)
	}
	if s.User == nil || s.User.Host == "" {
		t.Errorf("user not decoded: %+v", s.User)
	}
}

func TestTriggerSync(t *testing.T) {
	var method, path string
	var reqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		reqBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write(readFixture(t, "sync_status.json"))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	st, err := c.TriggerSync(context.Background(), "src123", SyncOptions{ForceFullSync: true})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if method != "POST" || path != "/api/data-sync/sync-sources/src123/sync" {
		t.Errorf("request = %s %s", method, path)
	}
	// The body carries only options — no app block (verified server-ignored).
	var raw map[string]any
	_ = json.Unmarshal(reqBody, &raw)
	if _, ok := raw["app"]; ok {
		t.Errorf("trigger body should not send app: %s", reqBody)
	}
	var body triggerSyncBody
	_ = json.Unmarshal(reqBody, &body)
	if !body.Options.ForceFullSync {
		t.Errorf("options not sent: %s", reqBody)
	}
	if st.State != SyncStateCompleted {
		t.Errorf("status state = %q", st.State)
	}
}

func TestTriggerSyncRequiresSourceID(t *testing.T) {
	c := New("x", "secret")
	if _, err := c.TriggerSync(context.Background(), "", SyncOptions{}); err == nil {
		t.Fatal("want error for empty sourceID")
	}
}

func TestGetSyncStatus(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_, _ = w.Write(readFixture(t, "sync_status.json"))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	st, err := c.GetSyncStatus(context.Background(), "src123")
	if err != nil {
		t.Fatalf("GetSyncStatus: %v", err)
	}
	if method != "GET" || path != "/api/data-sync/sync-sources/src123/status" {
		t.Errorf("request = %s %s", method, path)
	}
	if st.State != SyncStateCompleted {
		t.Errorf("state = %q", st.State)
	}
}

func TestGetSyncStatusRequiresSourceID(t *testing.T) {
	c := New("x", "secret")
	if _, err := c.GetSyncStatus(context.Background(), ""); err == nil {
		t.Fatal("want error for empty sourceID")
	}
}

func TestGetSyncSource(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_, _ = w.Write(readFixture(t, "sync_source_detail.json"))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	src, err := c.GetSyncSource(context.Background(), "6a6ce59e457e298ac599e819")
	if err != nil {
		t.Fatalf("GetSyncSource: %v", err)
	}
	if method != "GET" || path != "/api/vizydrop/api/v1/synchronization-sources/6a6ce59e457e298ac599e819" {
		t.Errorf("request = %s %s", method, path)
	}
	if src.AppID != "6a67df575c712d10c7c01ee7" || len(src.Types) != 2 {
		t.Errorf("detail fields wrong: %+v", src)
	}
	// The resolved trigger app.id: the fibery/app externalRef.
	if got := src.FiberyAppRef(); got != "0e6eecb0-89e6-11f1-ae1e-f1258c5989b1" {
		t.Errorf("FiberyAppRef = %q", got)
	}
	if src.Owner == nil || src.Owner.ExternalID == "" {
		t.Errorf("owner not decoded: %+v", src.Owner)
	}
}

func TestFiberyAppRefEmpty(t *testing.T) {
	d := SyncSourceDetail{ExternalRefs: []ExternalRef{{Ref: "x", Type: "other"}}}
	if d.FiberyAppRef() != "" {
		t.Errorf("want empty ref when no fibery/app entry")
	}
}

// Two sources of the same connector but different target spaces resolve to
// different fibery/app refs — the key distinction the captures proved.
func TestFiberyAppRefPerSpace(t *testing.T) {
	var jira, qbo SyncSourceDetail
	if err := json.Unmarshal(readFixture(t, "sync_source_detail.json"), &jira); err != nil {
		t.Fatalf("decode jira: %v", err)
	}
	if err := json.Unmarshal(readFixture(t, "sync_source_detail_qbo.json"), &qbo); err != nil {
		t.Fatalf("decode qbo: %v", err)
	}
	if jira.AppID != qbo.AppID {
		t.Errorf("same connector expected: %q vs %q", jira.AppID, qbo.AppID)
	}
	if jira.FiberyAppRef() == qbo.FiberyAppRef() {
		t.Errorf("different spaces must have different app refs, both = %q", jira.FiberyAppRef())
	}
	if qbo.FiberyAppRef() != "b11240e0-7d82-11f1-bf59-1d3c052c666f" {
		t.Errorf("qbo ref = %q", qbo.FiberyAppRef())
	}
}
