package fibery

import (
	"context"
	"testing"
)

// innerCommands pulls the wrapped command list out of a batch request captured by
// commandServer (batch[0] is the fibery.schema/batch or fibery.command/batch).
func innerCommands(t *testing.T, batch []Command) []map[string]any {
	t.Helper()
	if len(batch) != 1 {
		t.Fatalf("want 1 outer command, got %d", len(batch))
	}
	args, ok := batch[0].Args.(map[string]any)
	if !ok {
		t.Fatalf("outer args not an object: %#v", batch[0].Args)
	}
	raw, ok := args["commands"].([]any)
	if !ok {
		t.Fatalf("no commands array in %#v", args)
	}
	out := make([]map[string]any, len(raw))
	for i, c := range raw {
		out[i] = c.(map[string]any)
	}
	return out
}

func cmdArgs(t *testing.T, cmd map[string]any) map[string]any {
	t.Helper()
	a, ok := cmd["args"].(map[string]any)
	if !ok {
		t.Fatalf("command has no args object: %#v", cmd)
	}
	return a
}

func TestSplitName(t *testing.T) {
	cases := map[string][2]string{
		"Garden/Flower": {"Garden", "Flower"},
		"A/B":           {"A", "B"},
	}
	for in, want := range cases {
		s, n, ok := splitName(in)
		if !ok || s != want[0] || n != want[1] {
			t.Errorf("splitName(%q) = %q,%q,%v", in, s, n, ok)
		}
	}
	for _, bad := range []string{"", "NoSlash", "/Leading", "Trailing/"} {
		if _, _, ok := splitName(bad); ok {
			t.Errorf("splitName(%q) should fail", bad)
		}
	}
}

func TestCreateDatabaseCommand(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	err := c.CreateDatabase(context.Background(), DatabaseSpec{
		Name:   "Garden/Flower",
		Color:  "#F7D130",
		Fields: []FieldSpec{IntField("Garden/Height")},
	})
	if err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}
	if batch[0].Command != CmdSchemaBatch {
		t.Fatalf("outer = %q", batch[0].Command)
	}
	inner := innerCommands(t, batch)
	if len(inner) != 1 || inner[0]["command"] != CmdTypeCreate {
		t.Fatalf("inner = %#v", inner)
	}
	a := cmdArgs(t, inner[0])
	if a["fibery/name"] != "Garden/Flower" {
		t.Errorf("name = %v", a["fibery/name"])
	}
	meta := a["fibery/meta"].(map[string]any)
	if meta["fibery/domain?"] != true || meta["ui/color"] != "#F7D130" {
		t.Errorf("meta = %#v", meta)
	}
	// Base fields (Name title + id/public-id/dates) are inlined, plus the caller's
	// own field — 5 + 1 = 6. No field may carry fibery/secured? (Fibery rejects false).
	fields := a["fibery/fields"].([]any)
	if len(fields) != 6 {
		t.Fatalf("want 6 fields (5 base + 1 extra), got %d", len(fields))
	}
	var haveTitle, haveHeight bool
	for _, fa := range fields {
		fm := fa.(map[string]any)
		if m, ok := fm["fibery/meta"].(map[string]any); ok {
			if _, has := m["fibery/secured?"]; has {
				t.Errorf("field %v must not send fibery/secured?", fm["fibery/name"])
			}
		}
		switch fm["fibery/name"] {
		case "Garden/Name":
			if m, _ := fm["fibery/meta"].(map[string]any); m["ui/title?"] == true {
				haveTitle = true
			}
		case "Garden/Height":
			if fm["fibery/type"] == FieldInt {
				haveHeight = true
			}
		}
	}
	if !haveTitle || !haveHeight {
		t.Errorf("missing title(%v) or height(%v)", haveTitle, haveHeight)
	}
}

func TestCreateDatabaseIncludesBaseFields(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	if err := c.CreateDatabase(context.Background(), DatabaseSpec{Name: "Garden/Bed"}); err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}
	a := cmdArgs(t, innerCommands(t, batch)[0])
	fields := a["fibery/fields"].([]any)
	if len(fields) != 5 {
		t.Fatalf("want 5 base fields when no extras, got %d", len(fields))
	}
	names := map[string]bool{}
	for _, fa := range fields {
		names[fa.(map[string]any)["fibery/name"].(string)] = true
	}
	for _, want := range []string{"Garden/Name", "fibery/id", "fibery/public-id", "fibery/creation-date", "fibery/modification-date"} {
		if !names[want] {
			t.Errorf("missing base field %q", want)
		}
	}
}

func TestCreateDatabaseRejectsNonPrimitiveInline(t *testing.T) {
	c := New("x", "secret")
	// A non-primitive spec (kind set directly) can't be inlined.
	err := c.CreateDatabase(context.Background(), DatabaseSpec{
		Name:   "Garden/Flower",
		Fields: []FieldSpec{{Name: "Garden/Color", kind: kindSingleSelect}},
	})
	if err == nil {
		t.Fatal("want error inlining a non-primitive field")
	}
}

func TestAddFieldsPrimitives(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	err := c.AddFields(context.Background(), "Garden/Flower",
		TextField("Garden/Email", UIType("email"), Required()),
		DecimalField("Garden/Budget", MoneyFormat("USD", 2), ThousandSeparator()),
	)
	if err != nil {
		t.Fatalf("AddFields: %v", err)
	}
	if batch[0].Command != CmdSchemaBatch {
		t.Fatalf("outer = %q (want schema batch for schema-only fields)", batch[0].Command)
	}
	inner := innerCommands(t, batch)
	if len(inner) != 2 {
		t.Fatalf("want 2 field creates, got %d", len(inner))
	}
	// Field 1: email text.
	a0 := cmdArgs(t, inner[0])
	if inner[0]["command"] != CmdFieldCreate || a0["fibery/holder-type"] != "Garden/Flower" {
		t.Errorf("field0 = %#v", inner[0])
	}
	if a0["fibery/name"] != "Garden/Email" || a0["fibery/type"] != FieldText {
		t.Errorf("field0 args = %#v", a0)
	}
	m0 := a0["fibery/meta"].(map[string]any)
	if m0["ui/type"] != "email" || m0["fibery/required?"] != true {
		t.Errorf("field0 meta = %#v", m0)
	}
	// Field 2: money decimal.
	a1 := cmdArgs(t, inner[1])
	m1 := a1["fibery/meta"].(map[string]any)
	if a1["fibery/type"] != FieldDecimal || m1["ui/number-format"] != "Money" ||
		m1["ui/number-currency-code"] != "USD" || m1["ui/number-thousand-separator?"] != true {
		t.Errorf("field1 = %#v", a1)
	}
}

func TestAddFieldsRequiresHolder(t *testing.T) {
	c := New("x", "secret")
	if err := c.AddFields(context.Background(), "", TextField("A/B")); err == nil {
		t.Fatal("want error for empty holderType")
	}
}

// nestedCommands extracts the inner command list of a wrapped batch command
// (a fibery.schema/batch that itself sits inside a fibery.command/batch).
func nestedCommands(t *testing.T, cmd map[string]any) []map[string]any {
	t.Helper()
	a := cmdArgs(t, cmd)
	raw, ok := a["commands"].([]any)
	if !ok {
		t.Fatalf("no nested commands in %#v", cmd)
	}
	out := make([]map[string]any, len(raw))
	for i, c := range raw {
		out[i] = c.(map[string]any)
	}
	return out
}

func TestAddSingleSelectField(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	err := c.AddFields(context.Background(), "Garden/Flower",
		SingleSelectField("Garden/Color",
			[]SelectOption{{Name: "Red", Color: "#f00"}, {Name: "Blue"}},
			DefaultOption("Red"), Required()),
	)
	if err != nil {
		t.Fatalf("AddFields: %v", err)
	}
	// Selects interleave entity creates, so the whole op is a command batch.
	if batch[0].Command != CmdCommandBatch {
		t.Fatalf("outer = %q, want %q", batch[0].Command, CmdCommandBatch)
	}
	inner := innerCommands(t, batch)
	if len(inner) != 4 {
		t.Fatalf("want 4 inner (schema-pre, 2 entities, schema-post), got %d", len(inner))
	}

	// Pre: enum create + field create.
	if inner[0]["command"] != CmdSchemaBatch {
		t.Fatalf("pre outer = %v", inner[0]["command"])
	}
	pre := nestedCommands(t, inner[0])
	enumType := "Garden/Color_Garden/Flower"
	if pre[0]["command"] != CmdEnumCreate || cmdArgs(t, pre[0])["fibery/name"] != enumType {
		t.Errorf("enum create = %#v", pre[0])
	}
	fa := cmdArgs(t, pre[1])
	if pre[1]["command"] != CmdFieldCreate || fa["fibery/type"] != enumType || fa["fibery/holder-type"] != "Garden/Flower" {
		t.Errorf("field create = %#v", fa)
	}

	// Entities: one per option, carrying a generated id.
	redID, _ := cmdArgs(t, inner[1])["entity"].(map[string]any)["fibery/id"].(string)
	e1 := cmdArgs(t, inner[1])["entity"].(map[string]any)
	e2 := cmdArgs(t, inner[2])["entity"].(map[string]any)
	if inner[1]["command"] != CmdEntityCreate || e1["enum/name"] != "Red" || e1["enum/color"] != "#f00" || redID == "" {
		t.Errorf("option1 = %#v", e1)
	}
	if e2["enum/name"] != "Blue" {
		t.Errorf("option2 = %#v", e2)
	}

	// Post: set-meta default (pointing at Red's id) + required.
	post := nestedCommands(t, inner[3])
	var sawDefault, sawRequired bool
	for _, sm := range post {
		a := cmdArgs(t, sm)
		switch a["key"] {
		case "fibery/default-value":
			if v, _ := a["value"].(map[string]any); v["fibery/id"] == redID {
				sawDefault = true
			}
		case "fibery/required?":
			if a["value"] == true {
				sawRequired = true
			}
		}
		if a["name"] != "Garden/Color" || a["holder-type"] != "Garden/Flower" {
			t.Errorf("set-meta target wrong: %#v", a)
		}
	}
	if !sawDefault || !sawRequired {
		t.Errorf("set-meta missing default(%v) or required(%v)", sawDefault, sawRequired)
	}
}

func TestMultiSelectFieldMeta(t *testing.T) {
	pre, _, _, err := MultiSelectField("Garden/Tags", []SelectOption{{Name: "A"}}).expand("Garden/Flower")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	// pre[1] is the field create; multi-select is the enum field made a collection.
	// It must NOT send type-component? (Fibery adds that internally).
	fa, _ := pre[1].Args.(map[string]any)
	meta, _ := fa["fibery/meta"].(map[string]any)
	if meta["fibery/collection?"] != true {
		t.Errorf("multi-select must be a collection: %#v", meta)
	}
	if _, has := meta["fibery/type-component?"]; has {
		t.Errorf("multi-select must not send type-component?: %#v", meta)
	}
}

func TestSelectDefaultOptionMustExist(t *testing.T) {
	_, _, _, err := SingleSelectField("Garden/Color",
		[]SelectOption{{Name: "Red"}}, DefaultOption("Green")).expand("Garden/Flower")
	if err == nil {
		t.Fatal("want error when default option is not in the list")
	}
}

func TestRelationFieldPairing(t *testing.T) {
	// OneToMany from the holder: holder side is a collection, target side single.
	pre, _, _, err := RelationField("Garden/Regions", "Garden/Region", OneToMany, "Garden/Flower").
		expand("Garden/Flower")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(pre) != 2 {
		t.Fatalf("want 2 paired creates, got %d", len(pre))
	}
	holder := pre[0].Args.(map[string]any)
	target := pre[1].Args.(map[string]any)
	if holder["fibery/holder-type"] != "Garden/Flower" || holder["fibery/type"] != "Garden/Region" || holder["fibery/name"] != "Garden/Regions" {
		t.Errorf("holder side = %#v", holder)
	}
	if target["fibery/holder-type"] != "Garden/Region" || target["fibery/type"] != "Garden/Flower" || target["fibery/name"] != "Garden/Flower" {
		t.Errorf("target side = %#v", target)
	}
	hMeta := holder["fibery/meta"].(map[string]any)
	tMeta := target["fibery/meta"].(map[string]any)
	// Same relation id on both sides.
	if hMeta["fibery/relation"] == nil || hMeta["fibery/relation"] != tMeta["fibery/relation"] {
		t.Errorf("relation ids differ: %v vs %v", hMeta["fibery/relation"], tMeta["fibery/relation"])
	}
	// OneToMany: holder collection, target not.
	if hMeta["fibery/collection?"] != true || tMeta["fibery/collection?"] == true {
		t.Errorf("collection flags wrong: holder=%v target=%v", hMeta["fibery/collection?"], tMeta["fibery/collection?"])
	}
}

func TestRelationCardinalities(t *testing.T) {
	cases := []struct {
		card                   Cardinality
		holderColl, targetColl bool
	}{
		{OneToOne, false, false},
		{OneToMany, true, false},
		{ManyToOne, false, true},
		{ManyToMany, true, true},
	}
	for _, tc := range cases {
		pre, _, _, err := RelationField("A/rel", "B/T", tc.card, "B/back").expand("A/H")
		if err != nil {
			t.Fatalf("%s: %v", tc.card, err)
		}
		h := pre[0].Args.(map[string]any)["fibery/meta"].(map[string]any)
		tg := pre[1].Args.(map[string]any)["fibery/meta"].(map[string]any)
		if (h["fibery/collection?"] == true) != tc.holderColl || (tg["fibery/collection?"] == true) != tc.targetColl {
			t.Errorf("%s: holder=%v target=%v", tc.card, h["fibery/collection?"], tg["fibery/collection?"])
		}
	}
	if _, _, _, err := RelationField("A/r", "B/T", Cardinality("bogus"), "B/b").expand("A/H"); err == nil {
		t.Error("want error for invalid cardinality")
	}
}

func TestSchemaAdminCommands(t *testing.T) {
	ctx := context.Background()
	check := func(name string, call func(*Client) error, wantCmd string, wantArgs map[string]any) {
		t.Helper()
		var batch []Command
		srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
		defer srv.Close()
		c := New("x", "secret", WithBaseURL(srv.URL))
		if err := call(c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if batch[0].Command != CmdSchemaBatch {
			t.Fatalf("%s outer = %q", name, batch[0].Command)
		}
		inner := innerCommands(t, batch)
		if inner[0]["command"] != wantCmd {
			t.Fatalf("%s cmd = %v, want %v", name, inner[0]["command"], wantCmd)
		}
		a := cmdArgs(t, inner[0])
		for k, v := range wantArgs {
			if a[k] != v {
				t.Errorf("%s arg %q = %v, want %v", name, k, a[k], v)
			}
		}
	}

	check("RenameType", func(c *Client) error { return c.RenameType(ctx, "A/Old", "A/New") },
		CmdTypeRename, map[string]any{"from-name": "A/Old", "to-name": "A/New"})
	check("DeleteType", func(c *Client) error { return c.DeleteType(ctx, "A/T", true, false) },
		CmdTypeDelete, map[string]any{"name": "A/T", "delete-entities?": true, "delete-related-fields?": false})
	check("RenameField", func(c *Client) error { return c.RenameField(ctx, "A/T", "A/f1", "A/f2") },
		CmdFieldRename, map[string]any{"holder-type": "A/T", "from-name": "A/f1", "to-name": "A/f2"})
	check("DeleteField", func(c *Client) error { return c.DeleteField(ctx, "A/T", "A/f", true) },
		CmdFieldDelete, map[string]any{"holder-type": "A/T", "name": "A/f", "delete-values?": true})
	check("SetFieldMeta", func(c *Client) error { return c.SetFieldMeta(ctx, "A/T", "A/f", "fibery/required?", true) },
		CmdFieldSetMeta, map[string]any{"holder-type": "A/T", "name": "A/f", "key": "fibery/required?", "value": true})
}

func TestInstallMixins(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	if err := c.InstallMixins(context.Background(), map[string][]string{"A/T": {MixinRank}}); err != nil {
		t.Fatalf("InstallMixins: %v", err)
	}
	inner := innerCommands(t, batch)
	if inner[0]["command"] != CmdInstallMixins {
		t.Fatalf("cmd = %v", inner[0]["command"])
	}
	types := cmdArgs(t, inner[0])["types"].(map[string]any)
	got := types["A/T"].([]any)
	if len(got) != 1 || got[0] != MixinRank {
		t.Errorf("mixins = %#v", types)
	}
}

func TestRichTextAndFilesFields(t *testing.T) {
	rt, _, _, err := RichTextField("Garden/Bio").expand("Garden/Flower")
	if err != nil {
		t.Fatalf("richtext expand: %v", err)
	}
	ra := rt[0].Args.(map[string]any)
	if ra["fibery/type"] != FieldRichText || ra["fibery/meta"].(map[string]any)["fibery/entity-component?"] != true {
		t.Errorf("richtext = %#v", ra)
	}

	fl, _, _, err := FilesField("Garden/Photos").expand("Garden/Flower")
	if err != nil {
		t.Fatalf("files expand: %v", err)
	}
	fa := fl[0].Args.(map[string]any)
	fm := fa["fibery/meta"].(map[string]any)
	if fa["fibery/type"] != FieldFile || fm["fibery/collection?"] != true || fm["fibery/entity-component?"] != true {
		t.Errorf("files = %#v", fa)
	}
}
