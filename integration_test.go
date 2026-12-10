//go:build integration

// Package fibery integration tests exercise the SDK against a real Fibery
// workspace. They are excluded from the default `go test` run and require the
// `integration` build tag plus environment configuration:
//
//	FIBERY_DOMAIN      workspace host, e.g. "myco.fibery.io"   (required)
//	FIBERY_API_KEY     API token                                (required)
//	FIBERY_TEST_TYPE   an existing DB name, e.g. "Testing/Task" (required for entity/automation subtests)
//	FIBERY_TEST_FIELD  a writable text field on that DB          (optional; e.g. "Testing/Name")
//	FIBERY_SYNC_TYPE   a synced DB name to discover a source from (optional; enables the sync subtests)
//	FIBERY_SYNC_PROBE  set to 1 to enable TestSyncAppFieldExperiment (fires real syncs)
//	FIBERY_SCHEMA_SPACE an existing throwaway space name (enables TestSchemaMutation)
//
// Run against a THROWAWAY space (the entity subtest creates and deletes data):
//
//	FIBERY_DOMAIN=myco.fibery.io FIBERY_API_KEY=xxx FIBERY_TEST_TYPE=Testing/Task \
//	  go test -tags=integration -run Integration -v
package fibery

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func newIntegrationClient(t *testing.T) *Client {
	t.Helper()
	domain := os.Getenv("FIBERY_DOMAIN")
	key := os.Getenv("FIBERY_API_KEY")
	if domain == "" || key == "" {
		t.Skip("set FIBERY_DOMAIN and FIBERY_API_KEY to run integration tests")
	}
	// A small delay keeps us comfortably under the 3 req/s per-token limit.
	return New(domain, key, WithDelay(350*time.Millisecond), WithRetries(3))
}

func mustEnv(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("set %s to run this subtest", key)
	}
	return v
}

func TestIntegration(t *testing.T) {
	c := newIntegrationClient(t)
	ctx := context.Background()

	var schema *Schema

	t.Run("Schema", func(t *testing.T) {
		s, err := c.Schema(ctx)
		if err != nil {
			t.Fatalf("Schema: %v", err)
		}
		if len(s.Types) == 0 {
			t.Fatal("schema returned no types")
		}
		schema = s
		t.Logf("schema: %d types", len(s.Types))
	})

	t.Run("SpacesAndDatabases", func(t *testing.T) {
		if schema == nil {
			t.Skip("schema unavailable")
		}
		spaces := schema.Spaces()
		if len(spaces) == 0 {
			t.Fatal("no spaces derived from schema")
		}
		t.Logf("spaces: %d, databases: %d", len(spaces), len(schema.Databases()))
	})

	t.Run("EntityCRUD", func(t *testing.T) {
		typeName := mustEnv(t, "FIBERY_TEST_TYPE")
		field := os.Getenv("FIBERY_TEST_FIELD")

		newEntity := Entity{}
		if field != "" {
			newEntity[field] = "go-fibery integration " + time.Now().UTC().Format(time.RFC3339)
		}
		created, err := c.CreateEntity(ctx, typeName, newEntity)
		if err != nil {
			t.Fatalf("CreateEntity: %v", err)
		}
		id, _ := created["fibery/id"].(string)
		if id == "" {
			t.Fatalf("created entity has no fibery/id: %+v", created)
		}
		t.Logf("created %s", id)

		// Always clean up.
		defer func() {
			if err := c.DeleteEntity(ctx, typeName, id); err != nil {
				t.Errorf("DeleteEntity: %v", err)
			}
		}()

		sel := []any{"fibery/id"}
		if field != "" {
			sel = append(sel, field)
		}
		rows, err := c.QueryEntities(ctx, Query{
			From:   typeName,
			Select: sel,
			Where:  []any{"=", []any{"fibery/id"}, "$id"},
			Limit:  10,
		}, map[string]any{"$id": id})
		if err != nil {
			t.Fatalf("QueryEntities: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("want 1 row for id %s, got %d", id, len(rows))
		}

		if field != "" {
			if _, err := c.UpdateEntity(ctx, typeName, Entity{
				"fibery/id": id,
				field:       "updated " + time.Now().UTC().Format(time.RFC3339),
			}); err != nil {
				t.Fatalf("UpdateEntity: %v", err)
			}
		}
	})

	t.Run("ListAutomations", func(t *testing.T) {
		typeName := mustEnv(t, "FIBERY_TEST_TYPE")
		if schema == nil {
			t.Skip("schema unavailable")
		}
		tp := schema.TypeByName(typeName)
		if tp == nil {
			t.Fatalf("type %q not found in schema", typeName)
		}
		for _, kind := range []AutomationKind{Rules, Buttons} {
			list, err := c.ListAutomations(ctx, kind, tp.ID)
			if err != nil {
				t.Fatalf("ListAutomations(%s): %v", kind, err)
			}
			t.Logf("%s: %d automations", kind, len(list))
		}
	})

	t.Run("Sync", func(t *testing.T) {
		syncType := mustEnv(t, "FIBERY_SYNC_TYPE")
		if schema == nil {
			t.Skip("schema unavailable")
		}
		tp := schema.TypeByName(syncType)
		if tp == nil {
			t.Fatalf("type %q not found", syncType)
		}
		// Find the discovered source that feeds this database.
		var info *SyncSourceInfo
		for _, s := range schema.SyncSources() {
			for _, n := range s.Types {
				if n == syncType {
					s := s
					info = &s
				}
			}
		}
		if info == nil {
			t.Fatalf("no sync source feeds %q", syncType)
		}
		t.Logf("source id=%s space=%s app=%s(%s)", info.ID, info.Space(), info.AppName, info.AppID)

		// Inspect the vizydrop object and read status (both non-mutating).
		detail, err := c.GetSyncSource(ctx, info.ID)
		if err != nil {
			t.Fatalf("GetSyncSource: %v", err)
		}
		t.Logf("fibery/app ref=%q types=%v", detail.FiberyAppRef(), detail.Types)

		st, err := c.GetSyncStatus(ctx, info.ID)
		if err != nil {
			t.Fatalf("GetSyncStatus: %v", err)
		}
		t.Logf("status state=%q message=%q", st.State, st.Message)

		// Trigger — the source id alone is sufficient (app block is server-ignored).
		run, err := c.TriggerSync(ctx, info.ID, SyncOptions{ForceFullSync: false})
		if err != nil {
			t.Fatalf("TriggerSync: %v", err)
		}
		t.Logf("trigger state=%q", run.State)
	})
}

// TestSchemaMutation creates a throwaway database, adds one field of each kind,
// reads the schema back to confirm the created shapes (this is what pins the
// inferred multi-select/files/system-field behavior), then deletes the database.
// Gated on FIBERY_SCHEMA_SPACE = an existing space to create the DB in.
//
//	FIBERY_SCHEMA_SPACE=Testing FIBERY_DOMAIN=... FIBERY_API_KEY=... \
//	  go test -tags=integration -run SchemaMutation -v
func TestSchemaMutation(t *testing.T) {
	c := newIntegrationClient(t)
	ctx := context.Background()
	space := mustEnv(t, "FIBERY_SCHEMA_SPACE")

	db := fmt.Sprintf("%s/GoFiberyTest %d", space, time.Now().Unix())
	q := func(field string) string { return space + "/" + field }

	if err := c.CreateDatabase(ctx, DatabaseSpec{
		Name:   db,
		Color:  "#4CAF50",
		Fields: []FieldSpec{TextField(q("Notes")), IntField(q("Count"))},
	}); err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}
	t.Logf("created database %q", db)
	defer func() {
		if err := c.DeleteType(ctx, db, true, true); err != nil {
			t.Errorf("DeleteType cleanup: %v", err)
		} else {
			t.Logf("deleted database %q", db)
		}
	}()

	// One field of each remaining kind (relation is a self-relation on db).
	err := c.AddFields(ctx, db,
		DecimalField(q("Budget"), MoneyFormat("USD", 2)),
		CheckboxField(q("Done")),
		DateField(q("Due")),
		SingleSelectField(q("Priority"),
			[]SelectOption{{Name: "Low", Color: "#4CAF50"}, {Name: "High", Color: "#F44336"}},
			DefaultOption("Low"), Required()),
		MultiSelectField(q("Tags"), []SelectOption{{Name: "A"}, {Name: "B"}}),
		RelationField(q("Parent"), db, ManyToOne, q("Children")),
		RichTextField(q("Body")),
		FilesField(q("Attachments")),
	)
	if err != nil {
		t.Fatalf("AddFields: %v", err)
	}

	// Read back and assert the shapes.
	schema, err := c.Schema(ctx)
	if err != nil {
		t.Fatalf("Schema readback: %v", err)
	}
	tp := schema.TypeByName(db)
	if tp == nil {
		t.Fatalf("created database %q not in schema", db)
	}

	assertField := func(name string, check func(f *Field) bool, desc string) {
		f := tp.Field(name)
		if f == nil {
			t.Errorf("field %q missing", name)
			return
		}
		if !check(f) {
			t.Errorf("field %q failed check (%s): type=%q meta=%v", name, desc, f.Type, f.Meta)
		} else {
			t.Logf("ok %-28s type=%s", name, f.Type)
		}
	}

	assertField(q("Notes"), func(f *Field) bool { return f.Type == FieldText }, "text")
	assertField(q("Budget"), func(f *Field) bool { return f.Type == FieldDecimal }, "decimal")
	assertField(q("Done"), func(f *Field) bool { return f.Type == FieldBool }, "bool")
	assertField(q("Priority"), func(f *Field) bool { return !f.Collection() && f.Type != "" }, "single-select enum")
	assertField(q("Tags"), func(f *Field) bool { return f.Collection() }, "multi-select collection")
	assertField(q("Parent"), func(f *Field) bool { return f.Type == db && f.Meta["fibery/relation"] != nil }, "relation")
	assertField(q("Children"), func(f *Field) bool { return f.Type == db && f.Collection() }, "relation reverse (collection)")
	assertField(q("Body"), func(f *Field) bool { return f.Type == FieldRichText }, "rich text")
	assertField(q("Attachments"), func(f *Field) bool { return f.Type == FieldFile && f.Collection() }, "files")
}

// TestAutoLinkRelation creates a throwaway database with a text field, creates a
// self-relation auto-linked on that text field matching the related entity's
// fibery/id (the text→UUID link the UI can't configure — case 3), reads the
// schema back to confirm the link-rule and read-only meta landed, then deletes
// the database. Gated on FIBERY_SCHEMA_SPACE.
func TestAutoLinkRelation(t *testing.T) {
	c := newIntegrationClient(t)
	ctx := context.Background()
	space := mustEnv(t, "FIBERY_SCHEMA_SPACE")

	db := fmt.Sprintf("%s/GoFiberyAutoLink %d", space, time.Now().Unix())
	q := func(field string) string { return space + "/" + field }

	if err := c.CreateDatabase(ctx, DatabaseSpec{
		Name:   db,
		Fields: []FieldSpec{TextField(q("Ref"))},
	}); err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}
	t.Logf("created database %q", db)
	defer func() {
		if err := c.DeleteType(ctx, db, true, true); err != nil {
			t.Errorf("DeleteType cleanup: %v", err)
		}
	}()

	// Fetch the schema AFTER the DB+Ref exist so match names resolve to ids.
	schema, err := c.Schema(ctx)
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}

	rel := RelationField(q("Match"), db, ManyToOne, q("MatchedBy"))
	if err := c.CreateAutoLinkedRelation(ctx, schema, db, rel,
		[]LinkMatch{{From: q("Ref"), To: "fibery/public-id"}}); err != nil {
		t.Fatalf("CreateAutoLinkedRelation (text=text): %v", err)
	}
	t.Logf("created auto-linked relation %q matching %s = fibery/public-id", q("Match"), q("Ref"))

	schema2, err := c.Schema(ctx)
	if err != nil {
		t.Fatalf("Schema readback: %v", err)
	}
	tp := schema2.TypeByName(db)
	if tp == nil {
		t.Fatalf("database %q missing after auto-link", db)
	}
	f := tp.Field(q("Match"))
	if f == nil {
		t.Fatalf("relation field %q missing", q("Match"))
	}
	if f.Meta["link-rule/link-rule?"] != true {
		t.Errorf("link-rule flag not set: meta=%v", f.Meta)
	}
	if !f.Readonly() {
		t.Errorf("auto-linked relation should be read-only: meta=%v", f.Meta)
	}
	// A valid text=text rule must not be auto-disabled by Fibery.
	if f.Meta["link-rule/disabled?"] == true {
		t.Errorf("rule was disabled by Fibery (reason=%v): meta=%v", f.Meta["link-rule/disable-reason"], f.Meta)
	}
	t.Logf("readback ok: %s readonly=%v link-rule?=%v disabled=%v",
		q("Match"), f.Readonly(), f.Meta["link-rule/link-rule?"], f.Meta["link-rule/disabled?"])
}

// waitSyncIdle polls until the source is no longer IN_PROGRESS (or times out), so
// each experiment probe starts from a settled state rather than racing a run
// already in flight.
func waitSyncIdle(t *testing.T, c *Client, id string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, err := c.GetSyncStatus(context.Background(), id)
		if err != nil {
			t.Logf("  (status poll error: %v)", err)
			return
		}
		if st.State != SyncStateInProgress {
			return
		}
		time.Sleep(time.Second)
	}
	t.Logf("  (waitSyncIdle timed out for %s)", id)
}

// TestSyncAppFieldExperiment probes whether the sync trigger body's app.name /
// app.id / app itself are actually required, by POSTing hand-crafted bodies to
// the trigger endpoint and logging which the server accepts. It mutates nothing
// permanent (each accepted probe just runs an incremental sync of the test
// integration), but it does fire several real sync runs, so it is gated behind
// FIBERY_SYNC_PROBE=1 in addition to FIBERY_SYNC_TYPE.
//
// RESULT (2026-08-01): ALL seven variants were accepted, including app omitted
// entirely — proving the app block is optional and the run is keyed solely off
// the URL sourceID. TriggerSync therefore sends no app. This test is retained as
// a reproducible regression probe.
//
//	FIBERY_SYNC_PROBE=1 FIBERY_SYNC_TYPE=Jira/Flower FIBERY_DOMAIN=... FIBERY_API_KEY=... \
//	  go test -tags=integration -run SyncAppFieldExperiment -v
func TestSyncAppFieldExperiment(t *testing.T) {
	c := newIntegrationClient(t)
	if os.Getenv("FIBERY_SYNC_PROBE") == "" {
		t.Skip("set FIBERY_SYNC_PROBE=1 to run the sync app-field experiment (fires real syncs)")
	}
	ctx := context.Background()
	syncType := mustEnv(t, "FIBERY_SYNC_TYPE")

	schema, err := c.Schema(ctx)
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	var info *SyncSourceInfo
	for _, s := range schema.SyncSources() {
		for _, n := range s.Types {
			if n == syncType {
				s := s
				info = &s
			}
		}
	}
	if info == nil {
		t.Fatalf("no sync source feeds %q", syncType)
	}
	detail, err := c.GetSyncSource(ctx, info.ID)
	if err != nil {
		t.Fatalf("GetSyncSource: %v", err)
	}
	ref := detail.FiberyAppRef()
	space := info.Space()
	path := "/api/data-sync/sync-sources/" + info.ID + "/sync"
	t.Logf("probing source=%s space=%q ref=%q", info.ID, space, ref)

	// Each probe is a distinct `app` value; omit==true drops the app key entirely.
	probes := []struct {
		desc string
		app  any
		omit bool
	}{
		{"control {name,id}", map[string]any{"name": space, "id": ref}, false},
		{"id only (no name key)", map[string]any{"id": ref}, false},
		{"empty name {name:'',id}", map[string]any{"name": "", "id": ref}, false},
		{"wrong name {name:'zzz',id}", map[string]any{"name": "zzz-not-a-space", "id": ref}, false},
		{"name only (no id key)", map[string]any{"name": space}, false},
		{"empty app {}", map[string]any{}, false},
		{"app omitted", nil, true},
	}

	for _, p := range probes {
		waitSyncIdle(t, c, info.ID, 90*time.Second)
		body := map[string]any{"options": map[string]any{"forceFullSync": false}}
		if !p.omit {
			body["app"] = p.app
		}
		var resp map[string]any
		err := c.do(ctx, "POST", path, body, &resp)
		if err != nil {
			t.Logf("%-30s => REJECTED: %v", p.desc, err)
		} else {
			t.Logf("%-30s => ACCEPTED, state=%v", p.desc, resp["state"])
		}
	}
	t.Log("interpretation: any ACCEPTED row without a valid name proves app.name is optional")
}

// TestEnsureDatabaseLive makes a throwaway database whole with EnsureDatabase
// (a checkbox, a relation to itself, the rank mixin), reads the schema back,
// ensures it again to see that nothing more is made, adds one field to the
// spec, and deletes the database. Gated on FIBERY_SCHEMA_SPACE.
//
// It is also where a checkbox's meta is checked against Fibery: that the
// default of false and required land, and that a null is then refused.
func TestEnsureDatabaseLive(t *testing.T) {
	c := newIntegrationClient(t)
	ctx := context.Background()
	space := mustEnv(t, "FIBERY_SCHEMA_SPACE")
	db := fmt.Sprintf("%s/GoFiberyEnsure %d", space, time.Now().Unix())
	q := func(field string) string { return space + "/" + field }
	spec := DatabaseSpec{Name: db, Mixins: []string{MixinRank}, Fields: []FieldSpec{
		TextField(q("Notes")),
		CheckboxField(q("Done")),
		LocationField(q("Where")),
		RelationField(q("Parent"), db, ManyToOne, q("Children")),
	}}

	plan, err := c.EnsureDatabase(ctx, spec)
	if err != nil {
		t.Fatalf("EnsureDatabase: %v", err)
	}
	defer func() {
		if err := c.DeleteType(ctx, db, true, true); err != nil {
			t.Errorf("DeleteType cleanup: %v", err)
		}
	}()
	if !plan.Create || len(plan.Fields) != 4 {
		t.Errorf("first plan = %+v", plan)
	}
	schema, err := c.Schema(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tp := schema.TypeByName(db)
	if tp == nil {
		t.Fatalf("database %q not in schema", db)
	}
	for _, name := range []string{q("Notes"), q("Done"), q("Where"), q("Parent"), q("Children"), "fibery/rank"} {
		if tp.Field(name) == nil {
			t.Errorf("field %q missing", name)
		}
	}
	if done := tp.Field(q("Done")); done != nil {
		t.Logf("checkbox meta as Fibery keeps it: %v", done.Meta)
		if done.Meta["fibery/default-value"] != false || !done.Required() {
			t.Errorf("checkbox meta = %v, want a default of false and required", done.Meta)
		}
	}

	// A record's checkbox is false when nothing is said, and refuses a null.
	made, err := c.CreateEntity(ctx, db, Entity{q("Name"): "probe"})
	if err != nil {
		t.Fatalf("CreateEntity: %v", err)
	}
	t.Logf("a new record's checkbox: %v", made[q("Done")])
	_, err = c.UpdateEntity(ctx, db, Entity{"fibery/id": made["fibery/id"], q("Done"): nil})
	t.Logf("a null written to the checkbox: %v", err)
	if err == nil {
		t.Error("a null was taken by a required checkbox")
	}

	// Again: nothing is missing, and nothing differs.
	if plan, err = c.EnsureDatabase(ctx, spec); err != nil || !plan.Empty() || len(plan.Differs) != 0 {
		t.Errorf("second plan = %+v, %v", plan, err)
	}
	// One more field, and one that is there as something else.
	spec.Fields = append(spec.Fields, DecimalField(q("Budget")), DecimalField(q("Notes")))
	if plan, err = c.EnsureDatabase(ctx, spec); err != nil || plan.Create || len(plan.Fields) != 1 || len(plan.Differs) != 1 {
		t.Errorf("third plan = %+v, %v", plan, err)
	}
}
