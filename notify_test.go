package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// graphQLServer answers a space's GraphQL endpoint: the names of its
// mutations when asked for the schema, and answer for anything else.
type graphQLServer struct {
	t       *testing.T
	paths   []string
	queries []string
	answer  string
}

func (g *graphQLServer) client() *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var in struct{ Query string }
		if err := json.Unmarshal(body, &in); err != nil || r.Method != http.MethodPost {
			g.t.Errorf("%s %s: %v in %s", r.Method, r.URL.Path, err, body)
		}
		g.paths, g.queries = append(g.paths, r.URL.Path), append(g.queries, in.Query)
		if strings.Contains(in.Query, "__schema") {
			_, _ = w.Write([]byte(`{"data":{"__schema":{"mutationType":{"fields":[
				{"name":"customerBatches","type":{"name":"BridgeTestCustomerBatchOperations"}},
				{"name":"invoiceLines","type":{"name":"BridgeTestInvoiceLineOperations"}},
				{"name":"invoices","type":{"name":"BridgeTestInvoiceOperations"}},
				{"name":"invoiceQuickBooks","type":{"name":"BridgeTestInvoiceQuickBooksOperations"}}]}}}}`))
			return
		}
		_, _ = w.Write([]byte(g.answer))
	}))
	g.t.Cleanup(srv.Close)
	return New("x", "secret", WithBaseURL(srv.URL), WithNoRateLimiting())
}

// NotifyUsers finds what GraphQL calls the database, which Fibery makes a
// plural of, by the type it answers with, and notifies the users about
// the entity, its author too. The schema is asked for once.
func TestNotifyUsers(t *testing.T) {
	g := &graphQLServer{t: t, answer: `{"data":{"invoiceLines":{"notifyUsers":{"message":"Notifications sent"}}}}`}
	c := g.client()
	ctx := context.Background()
	if err := c.NotifyUsers(ctx, "Bridge Test/Invoice Line", "e-1", []string{"u-1", "u-2"}, `Send was "not" done`, "It has no email.\nAdd one."); err != nil {
		t.Fatal(err)
	}
	want := `mutation { invoiceLines(id: {is: "e-1"}) { notifyUsers(to: {id: {in: ["u-1","u-2"]}}, subject: "Send was \"not\" done", message: "It has no email.\nAdd one.", notifyAuthor: true) { message } } }`
	if len(g.queries) != 2 || g.queries[1] != want {
		t.Fatalf("asked\n %s\nwant\n %s", strings.Join(g.queries, "\n "), want)
	}
	for _, p := range g.paths {
		if p != "/api/graphql/space/Bridge_Test" {
			t.Errorf("asked at %s", p)
		}
	}
	// A database whose name another's begins with is not taken for it.
	g.answer = `{"data":{"invoices":{"notifyUsers":{"message":"Notifications sent"}}}}`
	if err := c.NotifyUsers(ctx, "Bridge Test/Invoice", "e-2", []string{"u-1"}, "s", "m"); err != nil {
		t.Fatal(err)
	}
	if len(g.queries) != 3 || !strings.HasPrefix(g.queries[2], `mutation { invoices(id: {is: "e-2"})`) {
		t.Errorf("asked %v", g.queries[2:])
	}
}

func TestNotifyUsersFails(t *testing.T) {
	ctx := context.Background()
	g := &graphQLServer{t: t, answer: `{"errors":[{"message":"Cannot notify"}],"data":null}`}
	c := g.client()
	if err := c.NotifyUsers(ctx, "Bridge Test/Invoice", "e-1", []string{"u-1"}, "s", "m"); err == nil || !strings.Contains(err.Error(), "Cannot notify") {
		t.Errorf("an error in the answer: %v", err)
	}
	if err := c.NotifyUsers(ctx, "Bridge Test/Payment", "e-1", []string{"u-1"}, "s", "m"); err == nil || !strings.Contains(err.Error(), `no database "Bridge Test/Payment"`) {
		t.Errorf("a database GraphQL has none of: %v", err)
	}
	if err := c.NotifyUsers(ctx, "Invoice", "e-1", []string{"u-1"}, "s", "m"); err == nil {
		t.Error("a database with no space: no error")
	}
	asked := len(g.queries)
	if err := c.NotifyUsers(ctx, "Bridge Test/Invoice", "e-1", nil, "s", "m"); err == nil || len(g.queries) != asked {
		t.Errorf("nobody to notify: %v, %d requests", err, len(g.queries)-asked)
	}
	if err := c.NotifyUsers(ctx, "Bridge Test/Invoice", "", []string{"u-1"}, "s", "m"); err == nil || len(g.queries) != asked {
		t.Errorf("no entity: %v, %d requests", err, len(g.queries)-asked)
	}
}
