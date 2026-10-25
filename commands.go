package fibery

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// commandsPath is the multi-purpose command endpoint (schema queries, entity
// CRUD, schema mutations). It always takes a JSON array of Command and returns a
// parallel array of result envelopes.
const commandsPath = "/api/commands"

// Command is one entry in an /api/commands batch.
//
// CorrelationID comes back as command.correlationId on the webhook deliveries
// for the changes the command makes (WebhookPayload), so a caller can tell its
// own writes from other people's. Commands and the typed methods fill it in from
// the context (WithCorrelationID) when it is empty, except on reads, which
// Fibery refuses with one.
type Command struct {
	Command       string `json:"command"`
	Args          any    `json:"args,omitempty"`
	CorrelationID string `json:"correlationId,omitempty"`
}

type correlationKey struct{}

// WithCorrelationID returns a context whose /api/commands requests carry id as
// every write command's correlationId. Fibery takes only a UUID; anything else
// fails the command with "Value does not conform to specification".
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, correlationKey{}, id)
}

// CorrelationID returns the id WithCorrelationID put on ctx, or "".
func CorrelationID(ctx context.Context) string {
	id, _ := ctx.Value(correlationKey{}).(string)
	return id
}

// correlate returns cmds with ctx's correlation id on every write command
// that has none, leaving the caller's slice as it was.
func correlate(ctx context.Context, cmds []Command) []Command {
	id := CorrelationID(ctx)
	if id == "" {
		return cmds
	}
	out := make([]Command, len(cmds))
	for i, cmd := range cmds {
		if cmd.CorrelationID == "" && !readOnly(cmd.Command) {
			cmd.CorrelationID = id
		}
		out[i] = cmd
	}
	return out
}

// readOnly reports whether Fibery treats a command as a read, such as
// fibery.entity/query and fibery.schema/query. Fibery refuses a read that
// carries a correlation id ("Readonly command can't have correlation id"),
// and a read causes no webhook to correlate anyway.
func readOnly(command string) bool {
	return strings.HasSuffix(command, "/query")
}

// Common command names (from the HTTP API docs).
const (
	CmdSchemaQuery       = "fibery.schema/query"
	CmdEntityQuery       = "fibery.entity/query"
	CmdEntityCreate      = "fibery.entity/create"
	CmdEntityUpdate      = "fibery.entity/update"
	CmdEntityDelete      = "fibery.entity/delete"
	CmdEntityBatchUpsert = "fibery.entity.batch/create-or-update"
)

// commandEnvelope is one element of the /api/commands response array. Each
// command in the request produces one envelope in the response, in order. A
// command can fail (Success == false) even though the HTTP status is 200.
type commandEnvelope struct {
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
}

// CommandError is returned when an individual command in an /api/commands batch
// reports success:false (the transport succeeded but the command did not). It is
// distinct from APIError, which signals a non-200 HTTP response.
type CommandError struct {
	Command string          // the command name that failed
	Index   int             // its position in the batch
	Result  json.RawMessage // the raw failure payload the server returned
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("fibery: command %q (index %d) failed: %s", e.Command, e.Index, e.Result)
}

// Commands POSTs a batch to /api/commands and returns the raw, undecoded
// response array. It performs no per-command success checking — it is the escape
// hatch for command families this SDK does not yet model. Prefer runCommands for
// anything typed.
func (c *Client) Commands(ctx context.Context, cmds ...Command) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, "POST", commandsPath, correlate(ctx, cmds), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// runCommands POSTs a batch and returns each command's result payload, in
// request order. It returns a *CommandError for the first command whose envelope
// reports success:false, and an error if the response arity does not match the
// request.
func (c *Client) runCommands(ctx context.Context, cmds ...Command) ([]json.RawMessage, error) {
	var envs []commandEnvelope
	if err := c.do(ctx, "POST", commandsPath, correlate(ctx, cmds), &envs); err != nil {
		return nil, err
	}
	if len(envs) != len(cmds) {
		return nil, fmt.Errorf("fibery: %s: expected %d command result(s), got %d", commandsPath, len(cmds), len(envs))
	}
	results := make([]json.RawMessage, len(envs))
	for i, env := range envs {
		if !env.Success {
			return nil, &CommandError{Command: cmds[i].Command, Index: i, Result: env.Result}
		}
		results[i] = env.Result
	}
	return results, nil
}

// runCommand runs a single command and returns its result payload.
func (c *Client) runCommand(ctx context.Context, cmd Command) (json.RawMessage, error) {
	results, err := c.runCommands(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return results[0], nil
}

// decodeInto runs a single command and JSON-decodes its result into out.
func (c *Client) decodeInto(ctx context.Context, cmd Command, out any) error {
	res, err := c.runCommand(ctx, cmd)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(res, out); err != nil {
		return fmt.Errorf("fibery: decode result of %q: %w", cmd.Command, err)
	}
	return nil
}
