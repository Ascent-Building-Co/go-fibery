package fibery

import "context"

// historyPath is the entity change-history search endpoint.
const historyPath = "/api/history/v2/search"

// HistoryFilter is one clause of a history search `where` (clauses are ANDed).
// Common fields are "typeId", "entityId", and "action"; operators include "=",
// "in", etc.
type HistoryFilter struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

// Timeframe bounds a history search to an ISO 8601 datetime range (max 1 year).
type Timeframe struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Automatic-change categories accepted by HistorySearch.ExcludeAutomaticChanges.
const (
	ChangeAutomations  = "automations"
	ChangeIntegrations = "integrations"
	ChangeFormulas     = "formulas"
	ChangeAutoLinking  = "auto-linking"
)

// HistorySearch is the request body for SearchHistory. Limit is required. Because
// the API may return fewer than Limit items even when more pages exist, always
// drive pagination off NextPage.HasNext / SinceItem rather than the page length.
type HistorySearch struct {
	Where                   []HistoryFilter `json:"where,omitempty"`
	Timeframe               *Timeframe      `json:"timeframe,omitempty"`
	ExcludeAutomaticChanges []string        `json:"excludeAutomaticChanges,omitempty"`
	Limit                   int             `json:"limit"`
	SinceItem               string          `json:"sinceItem,omitempty"`
}

// HistoryRef is the compact reference shape shared by a change's type, entity,
// and author.
type HistoryRef struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Exist       bool   `json:"exist,omitempty"`
	SoftDeleted bool   `json:"softDeleted,omitempty"`
	PublicID    string `json:"publicId,omitempty"`
}

// ChangedValue is one field change within a HistoryChange.
type ChangedValue struct {
	Field         HistoryRef `json:"field"`
	CurrentValue  any        `json:"currentValue"`
	PreviousValue any        `json:"previousValue"`
}

// HistoryChange is one audit record.
type HistoryChange struct {
	ID            string         `json:"id"`
	Action        string         `json:"action"`
	Date          string         `json:"date"`
	SchemaVersion int            `json:"schemaVersion,omitempty"`
	SequenceID    string         `json:"sequenceId,omitempty"`
	Type          HistoryRef     `json:"type"`
	Entity        HistoryRef     `json:"entity"`
	Author        HistoryRef     `json:"author"`
	ChangedValues []ChangedValue `json:"changedValues,omitempty"`
}

// NextPage is the pagination cursor returned by a history search.
type NextPage struct {
	HasNext   bool   `json:"hasNext"`
	SinceItem string `json:"sinceItem"`
}

// HistoryPage is one page of history search results.
type HistoryPage struct {
	Items    []HistoryChange `json:"items"`
	NextPage NextPage        `json:"nextPage"`
}

// SearchHistory reads one page of entity change history.
func (c *Client) SearchHistory(ctx context.Context, req HistorySearch) (*HistoryPage, error) {
	var out HistoryPage
	if err := c.do(ctx, "POST", historyPath, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchHistoryAll pages through a history search (following NextPage.SinceItem
// until HasNext is false) and returns every change. req.SinceItem seeds the first
// page. Guard the timeframe/where clauses to bound the result set.
func (c *Client) SearchHistoryAll(ctx context.Context, req HistorySearch) ([]HistoryChange, error) {
	var all []HistoryChange
	for {
		page, err := c.SearchHistory(ctx, req)
		if err != nil {
			return all, err
		}
		all = append(all, page.Items...)
		if !page.NextPage.HasNext {
			return all, nil
		}
		req.SinceItem = page.NextPage.SinceItem
	}
}
