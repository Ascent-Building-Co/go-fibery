package fibery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// viewsPath is the Views JSON-RPC 2.0 endpoint.
const viewsPath = "/api/views/json-rpc"

// Views JSON-RPC method names.
const (
	MethodQueryViews  = "query-views"
	MethodCreateViews = "create-views"
	MethodUpdateViews = "update-views"
	MethodDeleteViews = "delete-views"
)

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error returned by the Views endpoint.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("fibery: views rpc error %d: %s", e.Code, e.Message)
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// ViewsCall invokes a raw Views JSON-RPC method and returns the raw result. It is
// the escape hatch for view operations this SDK does not model directly.
func (c *Client) ViewsCall(ctx context.Context, method string, params any) (json.RawMessage, error) {
	req := rpcRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params}
	var resp rpcResponse
	if err := c.do(ctx, "POST", viewsPath, req, &resp); err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	return resp.Result, nil
}

// ViewContainer identifies the app/entity a view belongs to.
type ViewContainer struct {
	ID string `json:"fibery/id"`
}

// View is a Fibery view definition. Meta holds the view-type-specific
// configuration blob.
type View struct {
	ID           string         `json:"fibery/id,omitempty"`
	Name         string         `json:"fibery/name,omitempty"`
	Type         string         `json:"fibery/type,omitempty"`
	Meta         map[string]any `json:"fibery/meta,omitempty"`
	ContainerApp *ViewContainer `json:"fibery/container-app,omitempty"`
}

// ViewFilter narrows a QueryViews call. All fields are optional; a zero filter
// returns all views.
type ViewFilter struct {
	IDs       []string             `json:"ids,omitempty"`
	PublicIDs []string             `json:"publicIds,omitempty"`
	IsPrivate *bool                `json:"isPrivate,omitempty"`
	Container *ViewContainerFilter `json:"container,omitempty"`
}

// ViewContainerFilter restricts QueryViews to a container (e.g. an entity type).
type ViewContainerFilter struct {
	Type      string   `json:"type,omitempty"`
	TypeID    string   `json:"typeId,omitempty"`
	PublicIDs []string `json:"publicIds,omitempty"`
}

// QueryViews returns the views matching filter. The endpoint may wrap the result
// either as a bare array or as {"views":[...]}; both are handled.
func (c *Client) QueryViews(ctx context.Context, filter ViewFilter) ([]View, error) {
	res, err := c.ViewsCall(ctx, MethodQueryViews, map[string]any{"filter": filter})
	if err != nil {
		return nil, err
	}
	return decodeViews(res)
}

// CreateViews creates the given views and returns the created definitions.
func (c *Client) CreateViews(ctx context.Context, views []View) ([]View, error) {
	res, err := c.ViewsCall(ctx, MethodCreateViews, map[string]any{"views": views})
	if err != nil {
		return nil, err
	}
	return decodeViews(res)
}

// ViewUpdate is one entry of an UpdateViews call: the view id plus the fields to
// change.
type ViewUpdate struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"values"`
}

// UpdateViews applies partial updates to existing views.
func (c *Client) UpdateViews(ctx context.Context, updates []ViewUpdate) error {
	_, err := c.ViewsCall(ctx, MethodUpdateViews, map[string]any{"updates": updates})
	return err
}

// DeleteViews deletes views by id.
func (c *Client) DeleteViews(ctx context.Context, ids []string) error {
	_, err := c.ViewsCall(ctx, MethodDeleteViews, map[string]any{"ids": ids})
	return err
}

// decodeViews accepts either a bare array of views or a {"views":[...]} wrapper.
func decodeViews(res json.RawMessage) ([]View, error) {
	trimmed := bytes.TrimSpace(res)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var out []View
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return nil, fmt.Errorf("fibery: decode views: %w", err)
		}
		return out, nil
	}
	var wrapper struct {
		Views []View `json:"views"`
	}
	if err := json.Unmarshal(trimmed, &wrapper); err != nil {
		return nil, fmt.Errorf("fibery: decode views wrapper: %w", err)
	}
	return wrapper.Views, nil
}
