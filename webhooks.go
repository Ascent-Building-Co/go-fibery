package fibery

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// webhooksPath is the v2 webhooks management endpoint. Managing webhooks requires
// Architect access to the target Space or Database.
const webhooksPath = "/api/webhooks/v2"

// Webhook is a registered webhook. Type is the database ("Space/Database") whose
// entity changes trigger delivery. Runs are its latest deliveries, 50 at most,
// as a listing gives them.
//
// ID and Version are numbers. The docs show Version as a string ("2"), which
// json.Number also accepts.
type Webhook struct {
	ID      json.Number  `json:"id,omitempty"`
	URL     string       `json:"url"`
	Type    string       `json:"type"`
	State   string       `json:"state,omitempty"`
	Version json.Number  `json:"version,omitempty"`
	Runs    []WebhookRun `json:"runs,omitempty"`
}

// WebhookRun is one delivery of a webhook: what the receiver answered, how
// long it took and when it was sent. Fibery does not send a refused delivery
// again, so a run that failed is a change the receiver never took.
//
// The docs name the three fields and not their types. Each is read whether
// it comes as a number or in a string, and one that can't be read is zero.
type WebhookRun struct {
	HTTPStatus  int       // the receiver's answer, 0 if there was none
	ElapsedTime float64   // as Fibery gives it
	RequestTime time.Time // zero if Fibery gave none that could be read
}

// Failed reports whether the receiver did not take the delivery: it
// answered with anything but a 2xx status, or not at all.
func (r WebhookRun) Failed() bool { return r.HTTPStatus < 200 || r.HTTPStatus > 299 }

func (r *WebhookRun) UnmarshalJSON(b []byte) error {
	var raw struct {
		HTTPStatus  any `json:"http_status"`
		ElapsedTime any `json:"elapsed_time"`
		RequestTime any `json:"request_time"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	number := func(v any) float64 {
		switch v := v.(type) {
		case float64:
			return v
		case string:
			f, _ := strconv.ParseFloat(v, 64)
			return f
		}
		return 0
	}
	*r = WebhookRun{HTTPStatus: int(number(raw.HTTPStatus)), ElapsedTime: number(raw.ElapsedTime)}
	if s, ok := raw.RequestTime.(string); ok {
		r.RequestTime, _ = time.Parse(time.RFC3339, s)
	}
	return nil
}

// ListWebhooks returns all webhooks (each including its latest runs).
func (c *Client) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	var out []Webhook
	if err := c.do(ctx, "GET", webhooksPath, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateWebhook registers a webhook that POSTs to url when entities of the given
// database type change.
func (c *Client) CreateWebhook(ctx context.Context, url, dbType string) (*Webhook, error) {
	body := map[string]string{"url": url, "type": dbType}
	var out Webhook
	if err := c.do(ctx, "POST", webhooksPath, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteWebhook removes a webhook by id.
func (c *Client) DeleteWebhook(ctx context.Context, id json.Number) error {
	return c.do(ctx, "DELETE", webhooksPath+"/"+id.String(), nil, nil)
}

// WebhookPayload is the JSON body Fibery POSTs to a webhook's URL when a change
// occurs. Use it to parse incoming deliveries in your own HTTP handler; it is not
// used for any outbound request. Rich-text field changes are not delivered.
type WebhookPayload struct {
	SequenceID   any    `json:"sequenceId,omitempty"`
	AuthorID     string `json:"authorId,omitempty"`
	CreationDate string `json:"creationDate,omitempty"`
	Command      struct {
		CorrelationID string `json:"correlationId,omitempty"`
	} `json:"command,omitempty"`
	Effects []WebhookEffect `json:"effects,omitempty"`
}

// WebhookEffect is one change within a WebhookPayload. Effect is the operation
// (e.g. "fibery.entity/create", "fibery.entity/update", "fibery.entity/delete",
// "fibery.entity/add-collection-items"). A collection change names its Field and
// the Items added or removed, each {"fibery/id": ...}, instead of Values.
type WebhookEffect struct {
	Effect       string           `json:"effect"`
	ID           string           `json:"id"`
	Type         string           `json:"type"`
	Values       map[string]any   `json:"values,omitempty"`
	ValuesBefore map[string]any   `json:"valuesBefore,omitempty"`
	Field        string           `json:"field,omitempty"`
	Items        []map[string]any `json:"items,omitempty"`
}

// ParseWebhookPayload decodes a raw webhook delivery body into a WebhookPayload.
func ParseWebhookPayload(body []byte) (*WebhookPayload, error) {
	var p WebhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("fibery: parse webhook payload: %w", err)
	}
	return &p, nil
}
