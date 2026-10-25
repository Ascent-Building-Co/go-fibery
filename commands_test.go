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

// commandServer returns a test server that decodes the posted command batch and
// replies with the given raw JSON response body. The decoded batch is captured
// into *got for assertions.
func commandServer(t *testing.T, respBody string, got *[]Command) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != commandsPath {
			t.Errorf("path = %q, want %q", r.URL.Path, commandsPath)
		}
		body, _ := io.ReadAll(r.Body)
		if got != nil {
			if err := json.Unmarshal(body, got); err != nil {
				t.Errorf("decode request batch: %v (body=%s)", err, body)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(respBody))
	}))
}

func TestRunCommandsSuccess(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":{"a":1}},{"success":true,"result":[1,2,3]}]`, &batch)
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	results, err := c.runCommands(context.Background(),
		Command{Command: "cmd.one"},
		Command{Command: "cmd.two", Args: map[string]any{"k": "v"}},
	)
	if err != nil {
		t.Fatalf("runCommands: %v", err)
	}
	if len(batch) != 2 || batch[0].Command != "cmd.one" || batch[1].Command != "cmd.two" {
		t.Fatalf("server saw batch = %+v", batch)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %d", len(results))
	}
	if string(results[0]) != `{"a":1}` {
		t.Errorf("result[0] = %s", results[0])
	}
	if string(results[1]) != `[1,2,3]` {
		t.Errorf("result[1] = %s", results[1])
	}
}

func TestRunCommandsCommandFailure(t *testing.T) {
	// Second command fails with success:false — HTTP is still 200.
	srv := commandServer(t, `[{"success":true,"result":{}},{"success":false,"result":{"name":"boom"}}]`, nil)
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	_, err := c.runCommands(context.Background(),
		Command{Command: "ok.cmd"},
		Command{Command: "bad.cmd"},
	)
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) {
		t.Fatalf("want *CommandError, got %T: %v", err, err)
	}
	if cmdErr.Command != "bad.cmd" || cmdErr.Index != 1 {
		t.Errorf("CommandError = %+v", cmdErr)
	}
	if string(cmdErr.Result) != `{"name":"boom"}` {
		t.Errorf("CommandError.Result = %s", cmdErr.Result)
	}
}

func TestRunCommandsArityMismatch(t *testing.T) {
	srv := commandServer(t, `[{"success":true,"result":{}}]`, nil)
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	_, err := c.runCommands(context.Background(),
		Command{Command: "one"},
		Command{Command: "two"},
	)
	if err == nil {
		t.Fatal("want arity-mismatch error, got nil")
	}
	if _, ok := err.(*CommandError); ok {
		t.Errorf("arity mismatch should not be a CommandError: %v", err)
	}
}

func TestDecodeInto(t *testing.T) {
	srv := commandServer(t, `[{"success":true,"result":{"n":42,"s":"hi"}}]`, nil)
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	var out struct {
		N int    `json:"n"`
		S string `json:"s"`
	}
	if err := c.decodeInto(context.Background(), Command{Command: "q"}, &out); err != nil {
		t.Fatalf("decodeInto: %v", err)
	}
	if out.N != 42 || out.S != "hi" {
		t.Errorf("decoded = %+v", out)
	}
}

// The context's correlation id goes on every command that has none, through the
// typed layer and the raw escape hatch alike, without changing the caller's
// commands.
func TestCommandsCarryTheContextsCorrelationID(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":{}},{"success":true,"result":{}}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := WithCorrelationID(context.Background(), "corr-1")

	cmds := []Command{{Command: "cmd.one"}, {Command: "cmd.two", CorrelationID: "mine"}}
	if _, err := c.runCommands(ctx, cmds...); err != nil {
		t.Fatalf("runCommands: %v", err)
	}
	if batch[0].CorrelationID != "corr-1" || batch[1].CorrelationID != "mine" {
		t.Errorf("server saw correlation ids %q, %q", batch[0].CorrelationID, batch[1].CorrelationID)
	}
	if cmds[0].CorrelationID != "" {
		t.Errorf("the caller's command was changed: %+v", cmds[0])
	}

	if _, err := c.Commands(ctx, Command{Command: "cmd.raw"}); err != nil {
		t.Fatalf("Commands: %v", err)
	}
	if batch[0].CorrelationID != "corr-1" {
		t.Errorf("Commands sent correlation id %q", batch[0].CorrelationID)
	}
	if got := CorrelationID(ctx); got != "corr-1" {
		t.Errorf("CorrelationID(ctx) = %q", got)
	}
}

// Fibery refuses a read with a correlation id, so reads go without one.
func TestQueriesLeaveTheCorrelationIDOut(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":[]},{"success":true,"result":{}},{"success":true,"result":[]}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := WithCorrelationID(context.Background(), "corr-1")

	if _, err := c.runCommands(ctx, Command{Command: CmdEntityQuery}, Command{Command: CmdSchemaQuery}, Command{Command: CmdEntityBatchUpsert}); err != nil {
		t.Fatalf("runCommands: %v", err)
	}
	if batch[0].CorrelationID != "" || batch[1].CorrelationID != "" {
		t.Errorf("queries carried correlation ids %q, %q", batch[0].CorrelationID, batch[1].CorrelationID)
	}
	if batch[2].CorrelationID != "corr-1" {
		t.Errorf("the upsert carried %q", batch[2].CorrelationID)
	}
}

func TestCommandsWithoutACorrelationIDLeaveItOut(t *testing.T) {
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`[{"success":true,"result":{}}]`))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	if _, err := c.runCommands(context.Background(), Command{Command: "cmd.one"}); err != nil {
		t.Fatalf("runCommands: %v", err)
	}
	if string(raw) != `[{"command":"cmd.one"}]` {
		t.Errorf("request body = %s", raw)
	}
}
