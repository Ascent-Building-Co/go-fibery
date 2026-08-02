package fibery

import (
	"context"
	"encoding/json"
	"strings"
)

// Schema is the workspace schema returned by fibery.schema/query. It is
// read-only; well-known metadata flags are exposed through helper methods on
// Type and Field, while the full metadata maps remain available for anything
// this SDK does not model directly.
type Schema struct {
	ID    string         `json:"fibery/id"`
	Types []Type         `json:"fibery/types"`
	Meta  map[string]any `json:"fibery/meta,omitempty"`
}

// Type is a database (a.k.a. "type") in the workspace. Name is the fully
// qualified "Space/Database" identifier used as q/from in entity queries.
type Type struct {
	ID      string         `json:"fibery/id"`
	Name    string         `json:"fibery/name"`
	Fields  []Field        `json:"fibery/fields"`
	Meta    map[string]any `json:"fibery/meta,omitempty"`
	Deleted bool           `json:"fibery/deleted?,omitempty"`
}

// Field is one field on a Type. Name is the fully qualified "Space/Field"
// identifier (or a "fibery/*" or "enum/*" system name); Type is the field's type
// name (e.g. "fibery/text", "fibery/decimal", or a related database name).
type Field struct {
	ID   string         `json:"fibery/id"`
	Name string         `json:"fibery/name"`
	Type string         `json:"fibery/type"`
	Meta map[string]any `json:"fibery/meta,omitempty"`
}

func metaBool(m map[string]any, key string) bool {
	v, ok := m[key].(bool)
	return ok && v
}

// IsPrimitive reports whether the type is a primitive value type (fibery/primitive?).
func (t Type) IsPrimitive() bool { return metaBool(t.Meta, "fibery/primitive?") }

// IsDomain reports whether the type is a user-facing domain database (fibery/domain?).
func (t Type) IsDomain() bool { return metaBool(t.Meta, "fibery/domain?") }

// IsEnum reports whether the type is an enumeration (single/multi-select) type.
func (t Type) IsEnum() bool { return metaBool(t.Meta, "fibery/enum?") }

// IsSecured reports whether the type is access-secured (fibery/secured?).
func (t Type) IsSecured() bool { return metaBool(t.Meta, "fibery/secured?") }

// IsPlatform reports whether the type is a built-in platform/system type
// (fibery/platform?), e.g. fibery/user. Filter these out to get user databases.
func (t Type) IsPlatform() bool { return metaBool(t.Meta, "fibery/platform?") }

// Field returns the field with the given fully-qualified name, or nil.
func (t Type) Field(name string) *Field {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return &t.Fields[i]
		}
	}
	return nil
}

// FieldByID returns the field with the given id, or nil.
func (t Type) FieldByID(id string) *Field {
	for i := range t.Fields {
		if t.Fields[i].ID == id {
			return &t.Fields[i]
		}
	}
	return nil
}

// Readonly reports whether the field cannot be written (fibery/readonly?).
func (f Field) Readonly() bool { return metaBool(f.Meta, "fibery/readonly?") }

// Required reports whether the field is required (fibery/required?).
func (f Field) Required() bool { return metaBool(f.Meta, "fibery/required?") }

// Collection reports whether the field holds a collection / to-many relation
// (fibery/collection?). Such fields cannot be set at entity-create time.
func (f Field) Collection() bool { return metaBool(f.Meta, "fibery/collection?") }

// Secured reports whether the field is access-secured (fibery/secured?).
func (f Field) Secured() bool { return metaBool(f.Meta, "fibery/secured?") }

// SyncSource describes the external-integration sync source backing a synced
// database, as recorded in a Type's "sync/source" metadata. ID is the
// sync-source id used by Client.TriggerSync / Client.GetSyncStatus; AppID is the
// connector id (e.g. "jirapp", "githubapp") or a custom-app id; AppName is the
// connector's display name; Type is the source-side entity key.
type SyncSource struct {
	ID      string `json:"id"`
	AppID   string `json:"appId"`
	Type    string `json:"type"`
	State   string `json:"state"`
	AppName string `json:"appName"`
}

// SyncSource returns the sync source backing this database, or nil if the
// database is not fed by an external integration.
func (t Type) SyncSource() *SyncSource {
	raw, ok := t.Meta["sync/source"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var ss SyncSource
	if err := json.Unmarshal(b, &ss); err != nil {
		return nil
	}
	return &ss
}

// SyncSourceInfo is a distinct sync source together with the fully-qualified
// names of the databases it populates.
type SyncSourceInfo struct {
	SyncSource
	Types []string
}

// Space returns the target space name — the namespace shared by the databases
// this source feeds. It is the value TriggerSync uses as app.name.
func (i SyncSourceInfo) Space() string {
	if len(i.Types) == 0 {
		return ""
	}
	n := i.Types[0]
	if j := strings.IndexByte(n, '/'); j >= 0 {
		return n[:j]
	}
	return n
}

// SyncSources returns the distinct external-integration sync sources in the
// workspace (deduplicated by id), each annotated with the databases it feeds.
// This is how a sync-source id is discovered for TriggerSync/GetSyncStatus.
func (s *Schema) SyncSources() []SyncSourceInfo {
	byID := map[string]*SyncSourceInfo{}
	var order []string
	for i := range s.Types {
		ss := s.Types[i].SyncSource()
		if ss == nil {
			continue
		}
		info, ok := byID[ss.ID]
		if !ok {
			info = &SyncSourceInfo{SyncSource: *ss}
			byID[ss.ID] = info
			order = append(order, ss.ID)
		}
		info.Types = append(info.Types, s.Types[i].Name)
	}
	out := make([]SyncSourceInfo, len(order))
	for i, id := range order {
		out[i] = *byID[id]
	}
	return out
}

// TypeByName returns the type with the given fully-qualified "Space/Database"
// name, or nil.
func (s *Schema) TypeByName(name string) *Type {
	for i := range s.Types {
		if s.Types[i].Name == name {
			return &s.Types[i]
		}
	}
	return nil
}

// TypeByID returns the type with the given id, or nil.
func (s *Schema) TypeByID(id string) *Type {
	for i := range s.Types {
		if s.Types[i].ID == id {
			return &s.Types[i]
		}
	}
	return nil
}

// Schema reads the full workspace schema (fibery.schema/query).
func (c *Client) Schema(ctx context.Context) (*Schema, error) {
	var out Schema
	if err := c.decodeInto(ctx, Command{Command: CmdSchemaQuery}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Databases returns the user-facing databases: domain types that are neither
// platform/system nor deleted. These are the types you query and mutate entities
// on.
func (s *Schema) Databases() []Type {
	var out []Type
	for _, t := range s.Types {
		if t.IsDomain() && !t.IsPlatform() && !t.Deleted {
			out = append(out, t)
		}
	}
	return out
}

// Spaces returns the distinct space names (the namespace prefix of database
// names) in workspace order. Fibery exposes no dedicated spaces/apps endpoint, so
// this is derived from the schema — see
// https://community.fibery.io/t/api-call-for-list-of-databases-and-spaces/8697.
func (s *Schema) Spaces() []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range s.Databases() {
		ns := t.Name
		if i := strings.IndexByte(ns, '/'); i >= 0 {
			ns = ns[:i]
		}
		if !seen[ns] {
			seen[ns] = true
			out = append(out, ns)
		}
	}
	return out
}
