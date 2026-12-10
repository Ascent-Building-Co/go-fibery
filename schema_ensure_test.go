package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// A checkbox made in Fibery's UI is false by default and required, which is
// why one is never empty. CheckboxField sends the same unless told otherwise.
func TestCheckboxFieldDefaults(t *testing.T) {
	meta := CheckboxField("Garden/Done").fieldObject()["fibery/meta"].(map[string]any)
	if meta["fibery/default-value"] != false || meta["fibery/required?"] != true {
		t.Errorf("meta = %v, want a default of false and required", meta)
	}
	meta = CheckboxField("Garden/Done", DefaultValue(true), WithMeta("fibery/required?", false)).fieldObject()["fibery/meta"].(map[string]any)
	if meta["fibery/default-value"] != true || meta["fibery/required?"] != false {
		t.Errorf("options did not override: %v", meta)
	}
}

// A database is made whole in one schema batch: its relations, rich text and
// mixins with it, so that a refusal leaves nothing behind.
func TestCreateDatabaseWholeInOneBatch(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	err := c.CreateDatabase(context.Background(), DatabaseSpec{
		Name: "Garden/Bed",
		Fields: []FieldSpec{
			TextField("Garden/Soil"),
			RelationField("Garden/Parent", "Garden/Bed", ManyToOne, "Garden/Children"),
			RichTextField("Garden/Notes"),
		},
		Mixins: []string{MixinRank},
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch[0].Command != CmdSchemaBatch {
		t.Errorf("outer command %q", batch[0].Command)
	}
	cmds := innerCommands(t, batch)
	var got []string
	for _, cmd := range cmds {
		a := cmdArgs(t, cmd)
		name, _ := a["fibery/name"].(string)
		got = append(got, cmd["command"].(string)+" "+name)
	}
	want := []string{CmdTypeCreate + " Garden/Bed", CmdFieldCreate + " Garden/Parent", CmdFieldCreate + " Garden/Children",
		CmdFieldCreate + " Garden/Notes", CmdInstallMixins + " "}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands = %q\nwant %q", got, want)
	}
	if n := len(cmdArgs(t, cmds[0])["fibery/fields"].([]any)); n != 6 {
		t.Errorf("%d inline fields, want the five base fields and Soil", n)
	}
	if types := cmdArgs(t, cmds[4])["types"]; !reflect.DeepEqual(types, map[string]any{"Garden/Bed": []any{MixinRank}}) {
		t.Errorf("mixins = %v", types)
	}
	// A select's options are entities, which no schema batch makes.
	err = c.CreateDatabase(context.Background(), DatabaseSpec{Name: "Garden/Bed",
		Fields: []FieldSpec{SingleSelectField("Garden/Size", []SelectOption{{Name: "S"}})}})
	if err == nil || !strings.Contains(err.Error(), "AddFields") {
		t.Errorf("a select inline: %v", err)
	}
}

func TestPlanForAMissingDatabase(t *testing.T) {
	s := loadFixtureSchema(t)
	spec := DatabaseSpec{Name: "Garden/Bed", Mixins: []string{MixinRank}, Fields: []FieldSpec{
		TextField("Garden/Soil"), RelationField("Garden/Parent", "Garden/Bed", ManyToOne, "Garden/Children"),
	}}
	plan, err := spec.Plan(s)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Create || len(plan.Fields) != 2 || len(plan.Differs) != 0 || !reflect.DeepEqual(plan.Mixins, []string{MixinRank}) {
		t.Errorf("plan = %+v", plan)
	}
	if plan.Empty() {
		t.Error("a plan that creates is not empty")
	}
	for name, bad := range map[string]DatabaseSpec{
		"a bad name":               {Name: "Bed"},
		"a space that is absent":   {Name: "Orchard/Bed"},
		"a field in another space": {Name: "Garden/Bed", Fields: []FieldSpec{TextField("Jira/Soil")}},
		"a relation to nothing":    {Name: "Garden/Bed", Fields: []FieldSpec{RelationField("Garden/Kin", "Garden/Ghost", ManyToOne, "Garden/Back")}},
	} {
		if _, err := bad.Plan(s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// Against a database that exists, a plan has what is missing and names what
// is there as something else. Nothing that exists is ever changed.
func TestPlanForAnExistingDatabase(t *testing.T) {
	s := loadFixtureSchema(t)
	// The fixture's Regions field points at a database the fixture leaves out.
	s.Types = append(s.Types, Type{Name: "Garden/Region"})
	spec := DatabaseSpec{Name: "Garden/Flower", Mixins: []string{MixinRank}, Fields: []FieldSpec{
		TextField("Garden/Name"), // there already
		TextField("Garden/Season"),
		RelationField("Garden/Regions", "Garden/Region", OneToMany, "Garden/Flower"), // there already
		RelationField("Garden/Seedlings", "Garden/Flower", OneToMany, "Garden/Stock"),
	}}
	plan, err := spec.Plan(s)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, f := range plan.Fields {
		missing = append(missing, f.Name)
	}
	if plan.Create || !reflect.DeepEqual(missing, []string{"Garden/Season", "Garden/Seedlings"}) || len(plan.Differs) != 0 ||
		!reflect.DeepEqual(plan.Mixins, []string{MixinRank}) {
		t.Errorf("plan = %+v", plan)
	}

	spec.Fields = []FieldSpec{
		DecimalField("Garden/Name"),
		RelationField("Garden/Regions", "Garden/Region", ManyToOne, "Garden/Flower"),
		// Its other end is there, so it is half a relation: not made.
		RelationField("Garden/Kin", "Garden/Flower", ManyToOne, "Garden/Regions"),
	}
	plan, err = spec.Plan(s)
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldDiff{
		{Name: "Garden/Name", Have: "fibery/text", Want: "fibery/decimal"},
		{Name: "Garden/Regions", Have: "Garden/Region (collection)", Want: "Garden/Region"},
		{Name: "Garden/Kin", Have: `nothing, though its other end "Garden/Regions" is on "Garden/Flower"`, Want: "Garden/Flower"},
	}
	if len(plan.Fields) != 0 || !reflect.DeepEqual(plan.Differs, want) {
		t.Errorf("fields %v, differs %+v", plan.Fields, plan.Differs)
	}
	// With nothing to make, a plan is empty whatever differs.
	spec.Mixins = nil
	if plan, _ = spec.Plan(s); !plan.Empty() {
		t.Errorf("plan = %+v, want empty", plan)
	}
}

// ensureServer answers a schema query with the fixture and keeps every other
// request's commands.
func ensureServer(t *testing.T, sent *[][]Command) *httptest.Server {
	t.Helper()
	fixture := readFixture(t, "schema_query_result.json")
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var cmds []Command
		if err := json.Unmarshal(body, &cmds); err != nil {
			t.Errorf("decode: %v", err)
		}
		if len(cmds) == 1 && cmds[0].Command == CmdSchemaQuery {
			_, _ = w.Write([]byte(`[{"success":true,"result":` + string(fixture) + `}]`))
			return
		}
		*sent = append(*sent, cmds)
		_, _ = w.Write([]byte(`[{"success":true,"result":"ok"}]`))
	}))
}

func TestEnsureDatabase(t *testing.T) {
	var sent [][]Command
	srv := ensureServer(t, &sent)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	// What is missing of a database that exists goes in one schema batch.
	plan, err := c.EnsureDatabase(ctx, DatabaseSpec{Name: "Garden/Flower", Mixins: []string{MixinRank},
		Fields: []FieldSpec{TextField("Garden/Name"), CheckboxField("Garden/Tall"), DecimalField("Garden/Regions")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(plan.Fields) != 1 || len(plan.Differs) != 1 {
		t.Fatalf("%d requests, plan %+v", len(sent), plan)
	}
	cmds := innerCommands(t, sent[0])
	if len(cmds) != 2 || cmds[0]["command"] != CmdFieldCreate || cmdArgs(t, cmds[0])["fibery/name"] != "Garden/Tall" ||
		cmdArgs(t, cmds[0])["fibery/holder-type"] != "Garden/Flower" || cmds[1]["command"] != CmdInstallMixins {
		t.Errorf("commands = %v", cmds)
	}

	// Nothing missing: nothing is sent.
	sent = nil
	if plan, err = c.EnsureDatabase(ctx, DatabaseSpec{Name: "Garden/Flower", Fields: []FieldSpec{TextField("Garden/Name")}}); err != nil || len(sent) != 0 || !plan.Empty() {
		t.Errorf("nothing missing: %d requests, plan %+v, %v", len(sent), plan, err)
	}

	// A database that is missing is made whole.
	if plan, err = c.EnsureDatabase(ctx, DatabaseSpec{Name: "Garden/Bed", Fields: []FieldSpec{TextField("Garden/Soil")}}); err != nil || !plan.Create || len(sent) != 1 {
		t.Fatalf("a missing database: %d requests, plan %+v, %v", len(sent), plan, err)
	}
	if cmds = innerCommands(t, sent[0]); len(cmds) != 1 || cmds[0]["command"] != CmdTypeCreate {
		t.Errorf("commands = %v", cmds)
	}

	// A select goes after, the way AddFields sends one.
	sent = nil
	if _, err = c.EnsureDatabase(ctx, DatabaseSpec{Name: "Garden/Flower", Fields: []FieldSpec{
		TextField("Garden/Season"), SingleSelectField("Garden/Size", []SelectOption{{Name: "S"}})}}); err != nil || len(sent) != 2 {
		t.Fatalf("with a select: %d requests, %v", len(sent), err)
	}
	if sent[0][0].Command != CmdSchemaBatch || sent[1][0].Command != CmdCommandBatch {
		t.Errorf("sent %q then %q", sent[0][0].Command, sent[1][0].Command)
	}
}
