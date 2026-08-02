package fibery

import (
	"context"
	"encoding/json"
	"testing"
)

func TestSchemaDecode(t *testing.T) {
	var s Schema
	if err := json.Unmarshal(readFixture(t, "schema_query_result.json"), &s); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	if len(s.Types) != 4 {
		t.Fatalf("want 4 types, got %d", len(s.Types))
	}

	flower := s.TypeByName("Garden/Flower")
	if flower == nil {
		t.Fatal("TypeByName(Garden/Flower) = nil")
	}
	if !flower.IsDomain() || flower.IsEnum() {
		t.Errorf("flower meta flags wrong: domain=%v enum=%v", flower.IsDomain(), flower.IsEnum())
	}
	if s.TypeByID(flower.ID) != flower {
		t.Errorf("TypeByID did not round-trip")
	}

	id := flower.Field("fibery/id")
	if id == nil || !id.Readonly() || !id.Required() {
		t.Errorf("id field flags wrong: %+v", id)
	}
	regions := flower.Field("Garden/Regions")
	if regions == nil || !regions.Collection() || regions.Type != "Garden/Region" {
		t.Errorf("regions field wrong: %+v", regions)
	}
	if flower.FieldByID(regions.ID) != regions {
		t.Errorf("FieldByID did not round-trip")
	}
	if flower.Field("nope") != nil {
		t.Errorf("Field(nope) should be nil")
	}

	color := s.TypeByName("Garden/Color")
	if color == nil || !color.IsEnum() {
		t.Errorf("color should be enum: %+v", color)
	}
}

func TestSyncSourceDiscovery(t *testing.T) {
	var s Schema
	if err := json.Unmarshal(readFixture(t, "schema_query_result.json"), &s); err != nil {
		t.Fatalf("decode schema: %v", err)
	}

	// Non-synced type has no source.
	if s.TypeByName("Garden/Flower").SyncSource() != nil {
		t.Errorf("Garden/Flower should have no sync source")
	}

	flower := s.TypeByName("Jira/Flower")
	if flower == nil {
		t.Fatal("Jira/Flower missing")
	}
	ss := flower.SyncSource()
	if ss == nil {
		t.Fatal("Jira/Flower sync source = nil")
	}
	if ss.ID != "6a6ce59e457e298ac599e819" || ss.AppID != "6a67df575c712d10c7c01ee7" {
		t.Errorf("sync source ids wrong: %+v", ss)
	}
	if ss.AppName != "Test Integration" || ss.Type != "flower" || ss.State != "enabled" {
		t.Errorf("sync source fields wrong: %+v", ss)
	}

	sources := s.SyncSources()
	if len(sources) != 1 {
		t.Fatalf("want 1 distinct source, got %d", len(sources))
	}
	if got := sources[0].Types; len(got) != 2 {
		t.Errorf("source should feed 2 types, got %v", got)
	}
	if got := sources[0].Space(); got != "Jira" {
		t.Errorf("Space() = %q, want Jira", got)
	}
}

func TestSchemaClientCall(t *testing.T) {
	fixture := readFixture(t, "schema_query_result.json")
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":`+string(fixture)+`}]`, &batch)
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	s, err := c.Schema(context.Background())
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	if len(batch) != 1 || batch[0].Command != CmdSchemaQuery {
		t.Fatalf("batch = %+v", batch)
	}
	if s.TypeByName("Garden/Flower") == nil {
		t.Errorf("schema missing Garden/Flower")
	}
}

func TestSpacesAndDatabases(t *testing.T) {
	var s Schema
	if err := json.Unmarshal(readFixture(t, "schema_query_result.json"), &s); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	// Databases: domain, non-platform, non-deleted. Garden/Color is an enum (not
	// domain) and must be excluded; the three domain types remain.
	dbs := s.Databases()
	if len(dbs) != 3 {
		t.Fatalf("want 3 databases, got %d: %v", len(dbs), dbs)
	}
	// Spaces: distinct namespaces in order.
	spaces := s.Spaces()
	if len(spaces) != 2 || spaces[0] != "Garden" || spaces[1] != "Jira" {
		t.Errorf("spaces = %v", spaces)
	}
}
