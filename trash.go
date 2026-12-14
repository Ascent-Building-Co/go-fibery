package fibery

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The trash and its undelete are NOT part of Fibery's public API. They are
// the addresses Fibery's own trash page calls, observed on 2026-12-09, and
// may change without notice. An API token is accepted by both.
const (
	trashPath    = "/api/history/v2/trash-bin"
	undeletePath = "/api/undo/v1/undelete"
)

// ErrNotInTrash: the trash holds no delete of the entity. It was never
// deleted, was deleted for good, or an entity has since been created under
// its id, which takes the deleted one's place.
var ErrNotInTrash = errors.New("fibery: entity is not in the trash")

// TrashedEntity returns the delete of the entity with the given fibery/id
// as the trash holds it: a HistoryChange whose ID and Date are what Undelete
// needs. Its SequenceID is the sequenceId of the webhook delivery that
// reported the delete, which is not the ID. The trash holds one delete for
// each fibery/id. Undocumented: see trashPath.
func (c *Client) TrashedEntity(ctx context.Context, entityID string) (*HistoryChange, error) {
	req := struct {
		Where []HistoryFilter `json:"where"`
		Limit int             `json:"limit"`
		Flags struct{}        `json:"flags"`
	}{Where: []HistoryFilter{{Field: "entityId", Operator: "in", Value: []string{entityID}}}, Limit: 1}
	var out HistoryPage
	if err := c.do(ctx, "POST", trashPath, req, &out); err != nil {
		return nil, err
	}
	for i := range out.Items {
		if out.Items[i].Entity.ID == entityID {
			return &out.Items[i], nil
		}
	}
	return nil, ErrNotInTrash
}

// Undelete restores the entities the given deletes removed, each as it
// was: its fibery/id, its public id and its fields. A delete is one
// TrashedEntity returned. One whose entity is back already is answered
// with a 400 that says so, and one Fibery doesn't know with a 500, which
// is tried again like any other. Undocumented: see trashPath.
func (c *Client) Undelete(ctx context.Context, deletes ...HistoryChange) error {
	if len(deletes) == 0 {
		return nil
	}
	type item struct {
		ID   string `json:"id"`
		Date string `json:"date"`
	}
	req := struct {
		Items []item `json:"historyLogItems"`
	}{}
	for _, d := range deletes {
		req.Items = append(req.Items, item{ID: d.ID, Date: d.Date})
	}
	return c.do(ctx, "POST", undeletePath, req, nil)
}

// Trashed returns the deletes of one type's entities made at or after
// since that the trash still holds, newest first: an entity restored since
// has none. typeID is the type's fibery/id. The trash takes a date as a
// filter and applies none, so the pages are read from the newest until
// one holds a delete older than since. Undocumented: see trashPath.
func (c *Client) Trashed(ctx context.Context, typeID string, since time.Time) ([]HistoryChange, error) {
	type page struct {
		SinceItem string `json:"sinceItem"`
	}
	req := struct {
		Where []HistoryFilter `json:"where"`
		Limit int             `json:"limit"`
		Flags struct{}        `json:"flags"`
		Page  *page           `json:"page,omitempty"`
	}{Where: []HistoryFilter{{Field: "typeId", Operator: "in", Value: []string{typeID}}}, Limit: trashPageSize}
	var found []HistoryChange
	for {
		var out HistoryPage
		if err := c.do(ctx, "POST", trashPath, req, &out); err != nil {
			return nil, err
		}
		for _, item := range out.Items {
			at, err := time.Parse(time.RFC3339Nano, item.Date)
			if err != nil {
				return nil, fmt.Errorf("fibery: the trash gave a delete of %s the date %q: %w", item.Entity.ID, item.Date, err)
			}
			if at.Before(since) {
				return found, nil
			}
			if item.Type.ID == typeID {
				found = append(found, item)
			}
		}
		next := out.NextPage.SinceItem
		if !out.NextPage.HasNext || next == "" || (req.Page != nil && next == req.Page.SinceItem) {
			return found, nil
		}
		req.Page = &page{SinceItem: next}
	}
}

// trashPageSize is how many deletes a page of the trash is asked for: what
// Fibery's own trash page asks.
const trashPageSize = 50
