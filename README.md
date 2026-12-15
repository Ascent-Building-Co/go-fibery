# go-fibery

A Go SDK for the [Fibery.io](https://fibery.io) HTTP API.

It implements the documented core API — **Schema, Entities, Views, Webhooks, and
History** — plus undocumented-but-observable endpoints for **Automation Rules &
Buttons**, triggering **External Integration syncs**, and the **trash**. Endpoints that are not
part of Fibery's public API are marked clearly in their doc comments and may
change without notice.

```go
import "github.com/ascent-building-co/go-fibery"

c := fibery.New("myco.fibery.io", os.Getenv("FIBERY_API_KEY"))
```

`New` takes an API key, sent as `Authorization: Token <key>`;
`NewWithTokenSource` takes OAuth tokens (below). Both accept options:
`WithHTTPClient`, `WithBaseURL` (point at a test server), `WithDelay` (fixed
pre-request pause), `WithRetries`, and `WithRateLimiter` / `WithNoRateLimiting`.

### OAuth

Register an application under **Settings → OAuth Applications** (it works only
in that workspace), then use `fibery.OAuthEndpoint` with `golang.org/x/oauth2`.
Ask for `fibery.ScopeOffline` to get a refresh token. Access tokens are sent as
`Authorization: Bearer <token>`, with the permissions of the user who authorized
them.

```go
conf := &oauth2.Config{
    ClientID:     id,
    ClientSecret: secret,
    RedirectURL:  "https://example.com/fibery/callback",
    Scopes:       []string{fibery.ScopeOffline},
    Endpoint:     fibery.OAuthEndpoint,
}
tok, err := conf.Exchange(ctx, code)
c := fibery.NewWithTokenSource("myco.fibery.io", conf.TokenSource(ctx, tok))
```

On a `401`, the client asks the token source again and, if it hands over a new
token (one that expired in between), sends the request once more.

### Rate limits

Fibery allows 3 requests per second per token and 7 per workspace. A client
paces itself to `fibery.DefaultRateLimit` (3/s); clients sharing a workspace can
share one limiter to stay under 7/s together:

```go
workspace := rate.NewLimiter(7, 1)
a := fibery.New(domain, keyA, fibery.WithRateLimiter(workspace))
b := fibery.New(domain, keyB, fibery.WithRateLimiter(workspace))
```

`429`/`5xx` responses are still retried with exponential backoff, or after the
`Retry-After` a `429` gives.

## Errors

- **`*APIError`** — a non-200 HTTP response (`Status`, `Method`, `Path`, `Body`).
- **`*CommandError`** — an individual `/api/commands` command reported
  `success:false` while the HTTP status was 200 (`Command`, `Index`, `Result`).
- **`*RPCError`** — a JSON-RPC error from the Views endpoint.

## Schema

```go
schema, err := c.Schema(ctx)
flower := schema.TypeByName("Garden/Flower")
name := flower.Field("Garden/Name")
_ = name.Required() // metadata helpers: Readonly/Required/Collection/Secured, etc.

// Fibery has no spaces/apps endpoint — spaces and user databases are derived
// from the schema:
spaces := schema.Spaces()      // distinct space names
dbs := schema.Databases()      // domain, non-platform, non-deleted types
```

## Schema mutation (creating databases & fields)

Create databases and fields via typed builders — the batch/enum/relation/UUID
mechanics are handled for you (`schema.type/create`, `schema.field/create`,
`schema.enum/create`, wrapped in `fibery.schema/batch` / `fibery.command/batch`).

```go
// Create a database (the space must already exist):
err := c.CreateDatabase(ctx, fibery.DatabaseSpec{
    Name:  "Garden/Flower",
    Color: "#4CAF50",
    Fields: []fibery.FieldSpec{fibery.TextField("Garden/Species")},
})

// Add fields of any kind:
err = c.AddFields(ctx, "Garden/Flower",
    fibery.DecimalField("Garden/Budget", fibery.MoneyFormat("USD", 2)),
    fibery.CheckboxField("Garden/Done"),
    fibery.SingleSelectField("Garden/Priority",
        []fibery.SelectOption{{Name: "Low", Color: "#4CAF50"}, {Name: "High", Color: "#F44336"}},
        fibery.DefaultOption("Low"), fibery.Required()),
    fibery.MultiSelectField("Garden/Tags", []fibery.SelectOption{{Name: "A"}, {Name: "B"}}),
    fibery.RelationField("Garden/Regions", "Garden/Region", fibery.OneToMany, "Garden/Flower"),
    fibery.RichTextField("Garden/Bio"),
    fibery.FilesField("Garden/Photos"),
)
```

Field constructors: `TextField` (with `UIType("email"|"url"|"phone")`), `IntField`,
`DecimalField` (`MoneyFormat`/`PercentFormat`/`NumberUnit`/`ThousandSeparator`),
`CheckboxField`, `DateField`/`DateTimeField`/`DateRangeField`/`DateTimeRangeField`,
`LocationField`, `EmojiField`, `JSONField`, `SingleSelectField`/`MultiSelectField`,
`RelationField` (`OneToOne`/`OneToMany`/`ManyToOne`/`ManyToMany`), `RichTextField`,
`FilesField`. Common options: `Required()`, `ReadOnly()`, `Unique()`, `Title()`,
`DefaultValue()`, `Describe()`, `WithMeta(key, val)` (escape hatch).

A database is made whole in one request: relations (to itself too), rich text,
files and `Mixins` go in the same `fibery.schema/batch` as the database, which
Fibery applies whole or not at all. Only a select can't, since its options are
entities. `CheckboxField` is false by default and required, as one made in
Fibery's UI is, so it is never empty.

`EnsureDatabase` makes only what is missing, so it can be called at every start:

```go
spec := fibery.DatabaseSpec{
    Name:   "Garden/Bed",
    Mixins: []string{fibery.MixinRank},
    Fields: []fibery.FieldSpec{
        fibery.TextField("Garden/Soil"),
        fibery.CheckboxField("Garden/Raised"),
        fibery.RelationField("Garden/Parent", "Garden/Bed", fibery.ManyToOne, "Garden/Children"),
    },
}
plan, err := c.EnsureDatabase(ctx, spec) // reads the schema, makes what it lacks
// plan.Create, plan.Fields, plan.Mixins: what was made.
// plan.Differs: fields that are there as another type. They are never changed.

plan, err = spec.Plan(schema) // the same comparison, sending nothing
```

Admin: `RenameType`, `DeleteType`, `RenameField`, `DeleteField`, `SetFieldMeta`,
`InstallMixins(map[string][]string{"Garden/Flower": {fibery.MixinRank}})`.

### Formula fields (undocumented)

```go
// A formula field: the expression is Fibery's query DSL, with literals as params.
err = c.CreateFormulaField(ctx, "Garden/Flower", "Garden/Loud Name", fibery.FieldText,
    fibery.Formula{
        Expression: []any{"q/concat", []any{"Garden/Name"}, "$formulaParam1"},
        Params:     map[string]any{"$formulaParam1": "!"},
    }, fibery.Describe("the name, louder"))

// Reading one back: nil for a field that is not a formula.
schema, _ := c.Schema(ctx)
f := schema.TypeByName("Garden/Flower").Field("Garden/Loud Name")
formula, lookup := f.Formula(), f.Lookup()
```

Fibery's schema commands refuse a formula, so this posts to the address the
web app uses (`/api/field-creator/field`), which is not part of the public API.
An expression may name fields by name; the schema gives it back in field ids.
Fibery does not check the expression against the field's type: a mismatch
leaves the field empty. The surest way to an expression is to make the formula
by hand once and read it with `Field.Formula`. Delete one with `DeleteField`.

### Auto-linked relations (link rules)

A relation can be made **auto-linked**: Fibery keeps it in sync by matching field
values instead of manual linking (the relation becomes read-only). Match fields are
given by name and resolved to ids via the schema.

> **Match text ids, not UUIDs.** Link rules compare scalar, type-compatible fields
> and reject `fibery/uuid` operands — including the built-in `fibery/id` (Fibery
> silently disables such a rule with reason `rule-condition-types-mismatch`). To
> match a related entity by identifier, target a **text** id field:
> `fibery/sync-id` (what the sync engine matches on, holding the external id as
> text) where present, otherwise `fibery/public-id` or a custom text field. The
> helpers error if a match resolves to a uuid field.

```go
schema, _ := c.Schema(ctx)

// Add auto-linking to an EXISTING relation (matching a text id):
err := c.EnableAutoLink(ctx, schema, fibery.AutoLink{
    HolderType:  "QuickBooks Online/Time Activity",
    FieldName:   "QuickBooks Online/Duration Time Activity",
    RelatedType: "Mirrors/Duration Time Activity",
    Matches:     []fibery.LinkMatch{{From: "QuickBooks Online/Linked Duration Id", To: "fibery/public-id"}},
    ReverseHolderType: "Mirrors/Duration Time Activity", // also mark reverse read-only
    ReverseFieldName:  "QuickBooks Online/Time Activity",
})

// Or create a relation AND auto-link it in one atomic batch:
rel := fibery.RelationField("A/Order", "B/Line", fibery.OneToMany, "B/Order")
err = c.CreateAutoLinkedRelation(ctx, schema, "A/Order", rel,
    []fibery.LinkMatch{{From: "A/Line Ref", To: "fibery/sync-id"}})

// Turn it back off:
err = c.DisableAutoLink(ctx, "A/Order", "A/Order")
```

**Opt-in validation** — check against the live schema before sending (holder exists,
no duplicate field, relation target exists, legal names). Off by default:

```go
err := c.ValidateAndAddFields(ctx, "Garden/Flower", fields...)   // fetch schema, validate, add
err := c.ValidateAndCreateDatabase(ctx, spec)
// or validate a spec you already have against a schema you already fetched:
err := spec.Validate(schema)
err := fibery.TextField("Garden/X").Validate(schema, "Garden/Flower")
```

## Access

What the token's user may do in a database. The command is named in
Fibery's docs with no answer shown; the shape is as read from a workspace:

```go
me, err := c.Me(ctx) // the id of the token's user
sources, err := c.CapabilitySources(ctx, "Garden/Flower") // by user id
caps := fibery.Capabilities(sources[me]) // "entity.read", "entity.update", ...
ok := slices.Contains(caps, fibery.CapUpdate)
```

Each user has several sources: one carries the capabilities, the others
say how the access came about (a group and its access template). A
database that isn't there answers with no users and no error.

## Entities

Entities are dynamic maps (`fibery.Entity = map[string]any`) keyed by
fully-qualified field name. Use `QueryInto[T]` for typed decoding.

```go
rows, err := c.QueryEntities(ctx, fibery.Query{
    From:   "Garden/Flower",
    Select: []any{"fibery/id", "Garden/Name"},
    Where:  []any{">", []any{"Garden/Height"}, "$h"},
    Limit:  100,
}, map[string]any{"$h": "1.5"})

// Typed:
type Flower struct {
    ID   string `json:"fibery/id"`
    Name string `json:"Garden/Name"`
}
typed, err := fibery.QueryInto[Flower](ctx, c, q, nil)

// Paginate a large result set:
all, err := c.QueryAll(ctx, q, nil, 1000)

// CRUD + batch + upsert:
created, err := c.CreateEntity(ctx, "Garden/Flower", fibery.Entity{"Garden/Name": "Rose"})
_, err = c.UpdateEntity(ctx, "Garden/Flower", fibery.Entity{"fibery/id": id, "Garden/Name": "Daisy"})
err = c.DeleteEntity(ctx, "Garden/Flower", id)
_, err = c.CreateEntities(ctx, "Garden/Flower", batch)
_, err = c.UpsertEntities(ctx, "Garden/Flower", "Garden/Name", fibery.ConflictUpdateLatest, batch)
```

Collection and rich-text fields cannot be set at create time — update them after
creation.

## History

```go
page, err := c.SearchHistory(ctx, fibery.HistorySearch{
    Where: []fibery.HistoryFilter{{Field: "typeId", Operator: "=", Value: dbID}},
    Limit: 50,
})
// Or follow the cursor to the end:
all, err := c.SearchHistoryAll(ctx, fibery.HistorySearch{Limit: 50})
```

### Trash (undocumented)

```go
del, err := c.TrashedEntity(ctx, entityID) // fibery.ErrNotInTrash if it holds none
err = c.Undelete(ctx, *del)                // the entity is back as it was
```

These are the addresses Fibery's own trash page calls, not part of its public
API. An entity created under a deleted entity's id takes its place in the trash.

## Notifications

```go
err := c.NotifyUsers(ctx, "Sales/Invoice", entityID, []string{userID}, "Send was not done", "The invoice has no billing email.")
```

Fibery's own notification about one entity, in each user's inbox. It is the
`notifyUsers` mutation of the space's GraphQL API (`c.GraphQL` sends any query
to it). GraphQL names a database by a plural of Fibery's making, so the name is
found once from the space's schema. The token's own user is notified too.

## Views

```go
views, err := c.QueryViews(ctx, fibery.ViewFilter{})
_, err = c.CreateViews(ctx, []fibery.View{{Name: "Board", Type: "board"}})
err = c.UpdateViews(ctx, []fibery.ViewUpdate{{ID: id, Values: map[string]any{"fibery/name": "New"}}})
err = c.DeleteViews(ctx, []string{id})
// Escape hatch for unmodeled methods:
raw, err := c.ViewsCall(ctx, "some-method", params)
```

## Webhooks

```go
hooks, err := c.ListWebhooks(ctx)
wh, err := c.CreateWebhook(ctx, "https://example.com/hook", "Garden/Flower")
err = c.DeleteWebhook(ctx, wh.ID)

// Parse an incoming delivery in your own handler:
payload, err := fibery.ParseWebhookPayload(bodyBytes)
```

A listing carries each webhook's latest deliveries, 50 at most, as
`Runs`: the status the receiver answered, how long it took and when.
Fibery does not send a refused delivery again, so a run that `Failed()`
is a change the receiver never took:

```go
for _, wh := range hooks {
    for _, run := range wh.Runs {
        if run.Failed() { /* run.HTTPStatus at run.RequestTime */ }
    }
}
```

To recognize your own writes when their webhook arrives, give the requests a
correlation id. Every write command sent with the context carries it as
`correlationId`, and Fibery echoes it as `payload.Command.CorrelationID`.
It must be a UUID, and queries go without it, since Fibery refuses a read
that carries one:

```go
ctx = fibery.WithCorrelationID(ctx, "0b0d1ec7-5a2f-4c1e-9d3b-7e8f6a4c2b10")
_, err = c.UpdateEntities(ctx, "Garden/Flower", changes)
```

A collection change (`fibery.entity/add-collection-items`) carries `Field` and
`Items` instead of `Values`.

## Automations (undocumented)

```go
rules, err := c.ListAutomations(ctx, fibery.Rules, typeID)
btn, err := c.CreateButton(ctx, typeID, fibery.Automation{Name: "Do it", Actions: acts})
rule, err := c.CreateRule(ctx, typeID, fibery.Automation{Name: "On change", Triggers: trigs, Actions: acts})
_, err = c.UpdateAutomation(ctx, fibery.Rules, rule)
err = c.SetEnabled(ctx, fibery.Rules, rule.ID, false)
err = c.DeleteAutomation(ctx, fibery.Rules, rule.ID) // SPECULATIVE endpoint — see doc comment
```

Script rules and triggers:

```go
// A rule that runs a script when an entity is created:
rule, err := c.CreateRule(ctx, typeID, fibery.Automation{
    Name:     "On create",
    Enabled:  true,
    Triggers: []fibery.Trigger{fibery.CreatedTrigger()},   // or UpdatedTrigger(fieldIDs...), DeletedTrigger()
    Actions:  []fibery.Action{fibery.ScriptAction(typeID, "const fibery = context.getService('fibery'); /* ... */")},
})

// Edit an existing script in place (fetch → edit → update). Set Enabled from the
// fetched value so the update doesn't flip it:
list, _ := c.ListAutomations(ctx, fibery.Rules, typeID)
r := list[0]
for i := range r.Actions {
    if _, ok := r.Actions[i].Script(); ok {
        r.Actions[i].SetScript("// new source\n")
    }
}
_, err = c.UpdateAutomation(ctx, fibery.Rules, r)
```

Conditional triggers take a raw filter (Fibery's query DSL, passed through untyped):
`fibery.CreatedTrigger().WithFilter(map[string]any{"filterExpression": …, "params": …})`.

## External Integration sync (undocumented)

Sync sources are discovered from the schema — every synced database carries its
source in `Type.SyncSource()`:

```go
schema, _ := c.Schema(ctx)
for _, src := range schema.SyncSources() { // distinct sources + the DBs they feed
    fmt.Println(src.ID, src.AppName, src.Types)
}

// Trigger a run (the source id is all that's needed), then poll for completion:
_, err := c.TriggerSync(ctx, src.ID, fibery.SyncOptions{ForceFullSync: false})
status, err := c.GetSyncStatus(ctx, src.ID) // status.State, status.Message, status.Stats

// Optional: inspect the vizydrop source object (target Fibery app, account, etc.)
detail, _ := c.GetSyncSource(ctx, src.ID)
_ = detail.FiberyAppRef() // target Fibery app id — informational only
```

> **Note (undocumented):** these endpoints are observed from the web app, not
> part of the public API. `TriggerSync` returns only the initial `State`; poll
> `GetSyncStatus`. `vizydrop` is Fibery's internal sync engine. The web app also
> sends an `app` object in the trigger body, but it is ignored — verified by
> probing — so this SDK omits it and keys the run off the source id alone.

## Testing

Unit and fixture tests run with no network:

```sh
go test ./...
```

Live integration tests run against a real (throwaway) workspace behind the
`integration` build tag:

```sh
FIBERY_DOMAIN=myco.fibery.io FIBERY_API_KEY=xxx FIBERY_TEST_TYPE=Testing/Task \
  go test -tags=integration -run Integration -v
```

See `integration_test.go` for the full list of supported environment variables.
