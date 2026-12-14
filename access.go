package fibery

import (
	"context"
	"errors"
	"slices"
)

// CmdQueryCapabilitySources is the command behind CapabilitySources. The
// docs name it and show no answer; the shape here is as it was read from
// a workspace on 2026-12-14.
const CmdQueryCapabilitySources = "fibery.type/query-capability-sources"

// SourceType is the Source of the CapabilitySource that carries what a
// user may do in the whole database.
const SourceType = "source/type"

// What a user may do with a database's records, as a CapabilitySource
// names it. There are more: these are the ones a program that reads and
// writes records needs.
const (
	CapRead   = "entity.read"
	CapCreate = "entity.create"
	CapUpdate = "entity.update"
	CapDelete = "entity.delete"
)

// CapabilitySource is one way a user came by access to a database. The
// one whose Source is SourceType carries Capabilities, what the user may
// do in the database; the others say how: a group and its access
// template, for one.
type CapabilitySource struct {
	Source         string   `json:"source"`
	Capabilities   []string `json:"capabilities,omitempty"`
	AccessTemplate string   `json:"access-template,omitempty"`
	GroupType      string   `json:"group-type,omitempty"`
	UserGroupType  string   `json:"user-group-type,omitempty"`
	UserGroupID    string   `json:"user-group-id,omitempty"`
}

// Me returns the id of the user the client's token belongs to. It asks
// for the user whose id is "$my-id", a parameter Fibery fills in itself.
func (c *Client) Me(ctx context.Context) (string, error) {
	type user struct {
		ID string `json:"fibery/id"`
	}
	q := Query{From: "fibery/user", Select: []string{"fibery/id"}, Where: []any{"=", []string{"fibery/id"}, "$my-id"}, Limit: 1}
	users, err := QueryInto[user](ctx, c, q, nil)
	if err != nil {
		return "", err
	}
	if len(users) == 0 || users[0].ID == "" {
		return "", errors.New("fibery: the token's user was not found")
	}
	return users[0].ID, nil
}

// CapabilitySources says, for each user with access to the database, by
// their id, how they came by it. A database that isn't there has no
// users, and is no error.
func (c *Client) CapabilitySources(ctx context.Context, database string) (map[string][]CapabilitySource, error) {
	var out map[string][]CapabilitySource
	cmd := Command{Command: CmdQueryCapabilitySources, Args: map[string]any{"type": database}}
	if err := c.decodeInto(ctx, cmd, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Capabilities is what a user with these sources may do in the whole
// database, sorted: the capabilities of the sources whose Source is
// SourceType.
func Capabilities(sources []CapabilitySource) []string {
	var caps []string
	for _, s := range sources {
		if s.Source == SourceType {
			caps = append(caps, s.Capabilities...)
		}
	}
	slices.Sort(caps)
	return slices.Compact(caps)
}
