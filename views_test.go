package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// viewsServer decodes the JSON-RPC request and replies with respBody. The decoded
// request is captured into *got.
func viewsServer(t *testing.T, respBody string, got *rpcRequest) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != viewsPath {
			t.Errorf("path = %q, want %q", r.URL.Path, viewsPath)
		}
		body, _ := io.ReadAll(r.Body)
		if got != nil {
			if err := json.Unmarshal(body, got); err != nil {
				t.Errorf("decode rpc request: %v", err)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(respBody))
	}))
}

func TestQueryViewsBareArray(t *testing.T) {
	var req rpcRequest
	srv := viewsServer(t, `{"jsonrpc":"2.0","id":1,"result":[{"fibery/id":"v1","fibery/name":"Board","fibery/type":"board"}]}`, &req)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	priv := true
	views, err := c.QueryViews(context.Background(), ViewFilter{IsPrivate: &priv})
	if err != nil {
		t.Fatalf("QueryViews: %v", err)
	}
	if req.Method != MethodQueryViews || req.JSONRPC != "2.0" {
		t.Errorf("rpc request = %+v", req)
	}
	if len(views) != 1 || views[0].ID != "v1" || views[0].Type != "board" {
		t.Errorf("views = %+v", views)
	}
}

func TestQueryViewsWrappedObject(t *testing.T) {
	srv := viewsServer(t, `{"jsonrpc":"2.0","id":1,"result":{"views":[{"fibery/id":"v2"}]}}`, nil)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	views, err := c.QueryViews(context.Background(), ViewFilter{})
	if err != nil {
		t.Fatalf("QueryViews: %v", err)
	}
	if len(views) != 1 || views[0].ID != "v2" {
		t.Errorf("views = %+v", views)
	}
}

func TestViewsRPCError(t *testing.T) {
	srv := viewsServer(t, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"bad params"}}`, nil)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	_, err := c.QueryViews(context.Background(), ViewFilter{})
	rpcErr, ok := err.(*RPCError)
	if !ok {
		t.Fatalf("want *RPCError, got %T: %v", err, err)
	}
	if rpcErr.Code != -32602 {
		t.Errorf("code = %d", rpcErr.Code)
	}
}

func TestUpdateAndDeleteViews(t *testing.T) {
	var req rpcRequest
	srv := viewsServer(t, `{"jsonrpc":"2.0","id":1,"result":null}`, &req)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	if err := c.UpdateViews(ctx, []ViewUpdate{{ID: "v1", Values: map[string]any{"fibery/name": "New"}}}); err != nil {
		t.Fatalf("UpdateViews: %v", err)
	}
	if req.Method != MethodUpdateViews {
		t.Errorf("method = %q", req.Method)
	}
	if err := c.DeleteViews(ctx, []string{"v1"}); err != nil {
		t.Fatalf("DeleteViews: %v", err)
	}
	if req.Method != MethodDeleteViews {
		t.Errorf("method = %q", req.Method)
	}
}
