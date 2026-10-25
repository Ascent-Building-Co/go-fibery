package fibery

import (
	"context"
	"encoding/json"
	"fmt"
)

// webhooksPath is the v2 webhooks management endpoint. Managing webhooks requires
// Architect access to the target Space or Database.
const webhooksPath = "/api/webhooks/v2"

// Webhook is a registered webhook. Type is the database ("Space/Database") whose
// entity changes trigger delivery. Runs carries the latest runs as returned by
// the API (shape left raw); decode it when needed.
//
// ID and Version are numbers. The docs show Version as a string ("2"), which
// json.Number also accepts.
type Webhook struct {
	ID      json.Number     `json:"id,omitempty"`
	URL     string          `json:"url"`
	Type    string          `json:"type"`
	State   string          `json:"state,omitempty"`
	Version json.Number     `json:"version,omitempty"`
	Runs    json.RawMessage `json:"runs,omitempty"`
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
