package fibery

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
)

// Entity is a single Fibery entity. Because fields are workspace-defined, an
// entity is represented as a dynamic map keyed by fully-qualified field name
// (e.g. "Garden/Name", "fibery/id"). Use QueryInto for typed decoding.
type Entity = map[string]any

// NoLimit is the sentinel accepted by q/limit to request every matching row in a
// single response (no pagination). Prefer a bounded Limit + QueryAll for large
// datasets.
const NoLimit = "q/no-limit"

// Query is a fibery.entity/query. The Select, Where, OrderBy and Limit fields are
// typed as any so callers can pass either the simple list forms or the nested
// map forms the query DSL supports:
//
//	Query{
//	    From:    "Garden/Flower",
//	    Select:  []any{"fibery/id", "Garden/Name"},
//	    Where:   []any{">", []any{"Garden/Height"}, "$h"},
//	    OrderBy: []any{[]any{[]any{"Garden/Name"}, "q/asc"}},
//	    Limit:   100,
//	}
type Query struct {
	From    string `json:"q/from"`
	Select  any    `json:"q/select,omitempty"`
	Where   any    `json:"q/where,omitempty"`
	OrderBy any    `json:"q/order-by,omitempty"`
	Limit   any    `json:"q/limit,omitempty"`
	Offset  int    `json:"q/offset,omitempty"`
}

type queryArgs struct {
	Query  Query          `json:"query"`
	Params map[string]any `json:"params,omitempty"`
}

func queryCommand(q Query, params map[string]any) Command {
	return Command{Command: CmdEntityQuery, Args: queryArgs{Query: q, Params: params}}
}

// QueryEntities runs a fibery.entity/query and returns the matching entities.
// params supplies values for $-placeholders referenced in the query (may be nil).
func (c *Client) QueryEntities(ctx context.Context, q Query, params map[string]any) ([]Entity, error) {
	return QueryInto[Entity](ctx, c, q, params)
}

// QueryInto runs a fibery.entity/query and decodes each result row into T. Use it
// when the shape of the selected fields is known, e.g.:
//
//	type flower struct {
//	    ID   string `json:"fibery/id"`
//	    Name string `json:"Garden/Name"`
//	}
//	rows, err := fibery.QueryInto[flower](ctx, c, q, nil)
func QueryInto[T any](ctx context.Context, c *Client, q Query, params map[string]any) ([]T, error) {
	res, err := c.runCommand(ctx, queryCommand(q, params))
	if err != nil {
		return nil, err
	}
	var out []T
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, fmt.Errorf("fibery: decode query result: %w", err)
	}
	return out, nil
}

// QueryAll pages through a query using q/offset, requesting pageSize rows at a
// time until a short page is returned, and returns the concatenated results. Any
// Limit/Offset set on q is overridden. A pageSize <= 0 defaults to 1000.
func (c *Client) QueryAll(ctx context.Context, q Query, params map[string]any, pageSize int) ([]Entity, error) {
	if pageSize <= 0 {
		pageSize = 1000
	}
	var all []Entity
	q.Limit = pageSize
	for offset := 0; ; offset += pageSize {
		q.Offset = offset
		page, err := c.QueryEntities(ctx, q, params)
		if err != nil {
			return all, err
		}
		all = append(all, page...)
		if len(page) < pageSize {
			return all, nil
		}
	}
}

type entityArgs struct {
	Type   string `json:"type"`
	Entity Entity `json:"entity"`
}

func createCommand(typeName string, e Entity) Command {
	return Command{Command: CmdEntityCreate, Args: entityArgs{Type: typeName, Entity: e}}
}

func updateCommand(typeName string, e Entity) Command {
	return Command{Command: CmdEntityUpdate, Args: entityArgs{Type: typeName, Entity: e}}
}

func deleteCommand(typeName, id string) Command {
	return Command{Command: CmdEntityDelete, Args: entityArgs{Type: typeName, Entity: Entity{"fibery/id": id}}}
}

// CreateEntity creates one entity of the given type and returns the created
// entity (including its assigned "fibery/id"). Collection and rich-text fields
// cannot be set here; update them after creation.
func (c *Client) CreateEntity(ctx context.Context, typeName string, e Entity) (Entity, error) {
	return decodeEntity(c.runCommand(ctx, createCommand(typeName, e)))
}

// UpdateEntity updates one entity. e must include "fibery/id".
func (c *Client) UpdateEntity(ctx context.Context, typeName string, e Entity) (Entity, error) {
	if _, ok := e["fibery/id"]; !ok {
		return nil, fmt.Errorf("fibery: UpdateEntity requires entity[\"fibery/id\"]")
	}
	return decodeEntity(c.runCommand(ctx, updateCommand(typeName, e)))
}

// DeleteEntity deletes the entity of the given type by id.
func (c *Client) DeleteEntity(ctx context.Context, typeName, id string) error {
	_, err := c.runCommand(ctx, deleteCommand(typeName, id))
	return err
}

// CreateEntities creates many entities of one type in a single batched request,
// returning the created entities in order.
func (c *Client) CreateEntities(ctx context.Context, typeName string, entities []Entity) ([]Entity, error) {
	cmds := make([]Command, len(entities))
	for i, e := range entities {
		cmds[i] = createCommand(typeName, e)
	}
	return c.runEntityBatch(ctx, cmds)
}

// UpdateEntities updates many entities of one type in a single batched request.
// Each entity must include "fibery/id".
func (c *Client) UpdateEntities(ctx context.Context, typeName string, entities []Entity) ([]Entity, error) {
	cmds := make([]Command, len(entities))
	for i, e := range entities {
		if _, ok := e["fibery/id"]; !ok {
			return nil, fmt.Errorf("fibery: UpdateEntities: entity %d missing \"fibery/id\"", i)
		}
		cmds[i] = updateCommand(typeName, e)
	}
	return c.runEntityBatch(ctx, cmds)
}

// DeleteEntities deletes many entities of one type by id in a single batched request.
func (c *Client) DeleteEntities(ctx context.Context, typeName string, ids []string) error {
	cmds := make([]Command, len(ids))
	for i, id := range ids {
		cmds[i] = deleteCommand(typeName, id)
	}
	_, err := c.runCommands(ctx, cmds...)
	return err
}

func (c *Client) runEntityBatch(ctx context.Context, cmds []Command) ([]Entity, error) {
	results, err := c.runCommands(ctx, cmds...)
	if err != nil {
		return nil, err
	}
	out := make([]Entity, len(results))
	for i, res := range results {
		if err := json.Unmarshal(res, &out[i]); err != nil {
			return nil, fmt.Errorf("fibery: decode batch entity %d: %w", i, err)
		}
	}
	return out, nil
}

// Conflict actions for UpsertEntities.
const (
	ConflictSkipCreate   = "skip-create"
	ConflictUpdateLatest = "update-latest"
)

type upsertArgs struct {
	Type           string   `json:"type"`
	Entities       []Entity `json:"entities"`
	ConflictField  string   `json:"conflict-field"`
	ConflictAction string   `json:"conflict-action"`
}

// UpsertEntities inserts or updates a batch of entities of one type, matching on
// conflictField, which must be a text, integer or date field: Fibery
// refuses "fibery/id" there
// (create-or-update-conflict-field-not-supported). conflictAction is
// ConflictSkipCreate or ConflictUpdateLatest. Uses
// fibery.entity.batch/create-or-update.
//
// Fibery refuses any entity without a "fibery/id", so each one that lacks it
// is sent with a new random id; the caller's entities are left unchanged. The
// id is used only if the entity is created: one that matches keeps its own.
func (c *Client) UpsertEntities(ctx context.Context, typeName, conflictField, conflictAction string, entities []Entity) ([]Entity, error) {
	withIDs := make([]Entity, len(entities))
	for i, e := range entities {
		if _, ok := e["fibery/id"]; ok {
			withIDs[i] = e
			continue
		}
		id, err := uuidV4()
		if err != nil {
			return nil, err
		}
		withIDs[i] = maps.Clone(e)
		withIDs[i]["fibery/id"] = id
	}
	cmd := Command{
		Command: CmdEntityBatchUpsert,
		Args: upsertArgs{
			Type:           typeName,
			Entities:       withIDs,
			ConflictField:  conflictField,
			ConflictAction: conflictAction,
		},
	}
	res, err := c.runCommand(ctx, cmd)
	if err != nil {
		return nil, err
	}
	var out []Entity
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, fmt.Errorf("fibery: decode upsert result: %w", err)
	}
	return out, nil
}

func decodeEntity(res json.RawMessage, err error) (Entity, error) {
	if err != nil {
		return nil, err
	}
	var out Entity
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, fmt.Errorf("fibery: decode entity result: %w", err)
	}
	return out, nil
}
