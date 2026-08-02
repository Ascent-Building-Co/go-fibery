package fibery

import (
	"context"
	"fmt"
)

// syncSourcesPath is the (undocumented) external-integration sync-source
// endpoint base. These endpoints are observed from the Fibery web app, not part
// of the public HTTP API, and may change without notice.
const syncSourcesPath = "/api/data-sync/sync-sources"

// vizydropSourcesPath is the vizydrop (Fibery's internal sync engine)
// sync-source object endpoint, which exposes the source's target Fibery app(s)
// via externalRefs. Undocumented.
const vizydropSourcesPath = "/api/vizydrop/api/v1/synchronization-sources"

// ExternalRef links a sync source to an external object. For type "fibery/app"
// the Ref is the target Fibery app (space) id — the value TriggerSync expects as
// its app.id.
type ExternalRef struct {
	Ref  string `json:"ref"`
	Type string `json:"type"`
}

// SyncSourceDetail is the vizydrop sync-source object
// (GET /api/vizydrop/api/v1/synchronization-sources/{id}). AppID is the connector
// id; Types are the source-side entity keys; ExternalRefs map the source to its
// target Fibery app(s). Note SpaceID is an internal vizydrop container id that is
// constant across sources — it is NOT the target Fibery space; use FiberyAppRef
// for that.
type SyncSourceDetail struct {
	ID               string         `json:"id"`
	AppID            string         `json:"appId"`
	AccountID        string         `json:"accountId,omitempty"`
	SpaceID          string         `json:"spaceId,omitempty"`
	Types            []string       `json:"types,omitempty"`
	ExternalRefs     []ExternalRef  `json:"externalRefs,omitempty"`
	AuthID           string         `json:"authId,omitempty"`
	Timezone         string         `json:"timezone,omitempty"`
	Filter           map[string]any `json:"filter,omitempty"`
	IsWebhookEnabled bool           `json:"isWebhookEnabled,omitempty"`
	CreatedOn        string         `json:"createdOn,omitempty"`
	ModifiedOn       string         `json:"modifiedOn,omitempty"`
	Owner            *SyncOwner     `json:"owner,omitempty"`
}

// SyncOwner is the account that owns a sync source.
type SyncOwner struct {
	ExternalID string `json:"externalId,omitempty"`
}

// FiberyAppRef returns the ref of the first externalRef of type "fibery/app" —
// the target Fibery app (space) id this source writes into. Informational: the
// web app puts this in the TriggerSync body's app.id, but the trigger ignores it.
// Returns "" if there is no such ref.
func (d SyncSourceDetail) FiberyAppRef() string {
	for _, r := range d.ExternalRefs {
		if r.Type == "fibery/app" {
			return r.Ref
		}
	}
	return ""
}

// GetSyncSource reads the vizydrop sync-source object, including its target
// Fibery app refs. Discover sourceID from the schema via Schema.SyncSources.
//
// UNDOCUMENTED: observed from the Fibery web app; not part of the public API.
func (c *Client) GetSyncSource(ctx context.Context, sourceID string) (*SyncSourceDetail, error) {
	if sourceID == "" {
		return nil, fmt.Errorf("fibery: GetSyncSource requires a sourceID")
	}
	var out SyncSourceDetail
	if err := c.do(ctx, "GET", vizydropSourcesPath+"/"+sourceID, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Known SyncStatus.State values. Only COMPLETED has been observed directly; the
// others are provided for convenience and may not be exhaustive.
const (
	SyncStateCompleted  = "COMPLETED"
	SyncStateInProgress = "IN_PROGRESS"
	SyncStateFailed     = "FAILED"
)

// SyncOptions controls a sync run. ForceFullSync requests a full re-sync rather
// than an incremental one.
type SyncOptions struct {
	ForceFullSync bool `json:"forceFullSync"`
}

type triggerSyncBody struct {
	Options SyncOptions `json:"options"`
}

// SyncStat is the per-entity-type sync statistic within a SyncStatus.
type SyncStat struct {
	LastSynchronizedAt string `json:"lastSynchronizedAt,omitempty"`
}

// SyncUser is the account associated with a sync source.
type SyncUser struct {
	Host   string   `json:"host,omitempty"`
	ID     string   `json:"id,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
}

// SyncStatus is the sync-source status object observed from external-integration
// syncs. Fields are best-effort from captured traffic; unknown keys are ignored.
type SyncStatus struct {
	ID            string              `json:"id,omitempty"`
	AppID         string              `json:"appId,omitempty"`
	State         string              `json:"state,omitempty"`
	Message       string              `json:"message,omitempty"`
	CreatedAt     string              `json:"createdAt,omitempty"`
	Pinged        string              `json:"pinged,omitempty"`
	SyncStartDate string              `json:"syncStartDate,omitempty"`
	SyncEndDate   string              `json:"syncEndDate,omitempty"`
	Terminated    bool                `json:"terminated,omitempty"`
	FailedRetries int                 `json:"failedRetries,omitempty"`
	Worker        string              `json:"worker,omitempty"`
	User          *SyncUser           `json:"user,omitempty"`
	Stats         map[string]SyncStat `json:"stats,omitempty"`
}

// TriggerSync starts a sync run for the given external-integration sync source
// and returns the initial run state (only State is populated on the response,
// e.g. "IN_PROGRESS"). Poll GetSyncStatus for progress and completion.
//
// UNDOCUMENTED: POST /api/data-sync/sync-sources/{sourceID}/sync. Discover
// sourceID from the schema via Schema.SyncSources / Type.SyncSource.
//
// The Fibery web app also sends an "app" object (the source's target Fibery app)
// in this body, but it is ignored: the run is keyed entirely off sourceID in the
// URL. This was verified empirically — omitting app, or sending a wrong/empty
// name or id, all trigger the run identically — so this SDK omits it.
func (c *Client) TriggerSync(ctx context.Context, sourceID string, opts SyncOptions) (*SyncStatus, error) {
	if sourceID == "" {
		return nil, fmt.Errorf("fibery: TriggerSync requires a sourceID")
	}
	body := triggerSyncBody{Options: opts}
	var out SyncStatus
	if err := c.do(ctx, "POST", syncSourcesPath+"/"+sourceID+"/sync", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSyncStatus reads the current status of a sync source
// (GET /api/data-sync/sync-sources/{sourceID}/status). Discover sourceID from the
// schema via Schema.SyncSources / Type.SyncSource.
//
// UNDOCUMENTED: observed from the Fibery web app; not part of the public API.
func (c *Client) GetSyncStatus(ctx context.Context, sourceID string) (*SyncStatus, error) {
	if sourceID == "" {
		return nil, fmt.Errorf("fibery: GetSyncStatus requires a sourceID")
	}
	var out SyncStatus
	if err := c.do(ctx, "GET", syncSourcesPath+"/"+sourceID+"/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
