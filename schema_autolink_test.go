package fibery

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

// The link-rule value must round-trip against the exact bytes Fibery sent.
func TestLinkRuleRoundTrip(t *testing.T) {
	orig := readFixture(t, "link_rule_value.json")
	var r LinkRule
	if err := json.Unmarshal(orig, &r); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if r.LogicalOperator != "and" || len(r.Operands) != 1 {
		t.Fatalf("decoded = %+v", r)
	}
	op := r.Operands[0]
	if op.Operator != "=" || op.Expression[0] != "019fc7f1-04e8-794e-8d70-5f63aaba3980" ||
		op.RelationExpression[0] != "f7845c25-97e4-4e7a-89ba-d0b694c69523" {
		t.Errorf("operand = %+v", op)
	}
	got, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var a, b map[string]any
	_ = json.Unmarshal(orig, &a)
	_ = json.Unmarshal(got, &b)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("round-trip mismatch\n orig: %s\n  got: %s", orig, got)
	}
}

const (
	gardenNameID     = "f0000000-0000-0000-0000-000000000002"
	gardenIDFieldID  = "f0000000-0000-0000-0000-000000000001"
	gardenPublicIDID = "f0000000-0000-0000-0000-000000000004"
)

// findSetMeta returns the first set-meta command in inner with the given key.
func findSetMeta(t *testing.T, inner []map[string]any, key string) map[string]any {
	t.Helper()
	for _, cmd := range inner {
		if cmd["command"] != CmdFieldSetMeta {
			continue
		}
		a := cmdArgs(t, cmd)
		if a["key"] == key {
			return a
		}
	}
	return nil
}

func TestEnableAutoLink(t *testing.T) {
	schema := loadFixtureSchema(t)
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	err := c.EnableAutoLink(context.Background(), schema, AutoLink{
		HolderType:        "Garden/Flower",
		FieldName:         "Garden/Regions",
		RelatedType:       "Garden/Flower",
		Matches:           []LinkMatch{{From: "Garden/Name", To: "fibery/public-id"}},
		ReverseHolderType: "Garden/Flower",
		ReverseFieldName:  "Garden/Regions",
	})
	if err != nil {
		t.Fatalf("EnableAutoLink: %v", err)
	}
	if batch[0].Command != CmdSchemaBatch {
		t.Fatalf("outer = %q", batch[0].Command)
	}
	inner := innerCommands(t, batch)

	// Two readonly set-metas (holder + reverse), a link-rule flag, and the rule.
	readonlyCount := 0
	for _, cmd := range inner {
		if cmd["command"] == CmdFieldSetMeta && cmdArgs(t, cmd)["key"] == metaReadonly {
			if cmdArgs(t, cmd)["value"] != true {
				t.Errorf("readonly value = %v", cmdArgs(t, cmd)["value"])
			}
			readonlyCount++
		}
	}
	if readonlyCount != 2 {
		t.Errorf("want 2 readonly set-metas, got %d", readonlyCount)
	}

	flag := findSetMeta(t, inner, metaLinkRuleFlag)
	if flag == nil || flag["value"] != true {
		t.Errorf("link-rule flag = %v", flag)
	}

	ruleCmd := findSetMeta(t, inner, metaLinkRule)
	if ruleCmd == nil {
		t.Fatal("missing link-rule set-meta")
	}
	rule := ruleCmd["value"].(map[string]any)
	if rule["logicalOperator"] != "and" {
		t.Errorf("logicalOperator = %v", rule["logicalOperator"])
	}
	ops := rule["operands"].([]any)
	if len(ops) != 1 {
		t.Fatalf("want 1 operand, got %d", len(ops))
	}
	op := ops[0].(map[string]any)
	expr := op["expression"].([]any)
	rel := op["relationExpression"].([]any)
	// From "Garden/Name" -> its id; To "fibery/public-id" -> its id (both text).
	if expr[0] != gardenNameID {
		t.Errorf("expression = %v, want %s", expr[0], gardenNameID)
	}
	if rel[0] != gardenPublicIDID {
		t.Errorf("relationExpression = %v, want %s (public-id)", rel[0], gardenPublicIDID)
	}
	if op["operator"] != "=" {
		t.Errorf("operator = %v", op["operator"])
	}
}

func TestAutoLinkBuildRuleErrors(t *testing.T) {
	schema := loadFixtureSchema(t)
	cases := []AutoLink{
		{HolderType: "Garden/Ghost", RelatedType: "Garden/Flower", Matches: []LinkMatch{{From: "x", To: "y"}}},
		{HolderType: "Garden/Flower", RelatedType: "Garden/Ghost", Matches: []LinkMatch{{From: "Garden/Name", To: "fibery/id"}}},
		{HolderType: "Garden/Flower", RelatedType: "Garden/Flower", Matches: nil},
		{HolderType: "Garden/Flower", RelatedType: "Garden/Flower", Matches: []LinkMatch{{From: "Garden/Nope", To: "fibery/id"}}},
		{HolderType: "Garden/Flower", RelatedType: "Garden/Flower", Matches: []LinkMatch{{From: "Garden/Name", To: "Garden/Nope"}}},
	}
	for i, a := range cases {
		if _, err := a.buildRule(schema); err == nil {
			t.Errorf("case %d: want error", i)
		}
	}
}

// Matching a fibery/uuid field (incl. fibery/id) must be refused up front, since
// Fibery would disable such a rule ("rule-condition-types-mismatch").
func TestAutoLinkRejectsUUIDMatch(t *testing.T) {
	schema := loadFixtureSchema(t)
	to := AutoLink{HolderType: "Garden/Flower", RelatedType: "Garden/Flower",
		Matches: []LinkMatch{{From: "Garden/Name", To: "fibery/id"}}}
	if _, err := to.buildRule(schema); err == nil {
		t.Error("want error: To is a uuid field (fibery/id)")
	}
	from := AutoLink{HolderType: "Garden/Flower", RelatedType: "Garden/Flower",
		Matches: []LinkMatch{{From: "fibery/id", To: "fibery/public-id"}}}
	if _, err := from.buildRule(schema); err == nil {
		t.Error("want error: From is a uuid field (fibery/id)")
	}
}

func TestCreateAutoLinkedRelation(t *testing.T) {
	schema := loadFixtureSchema(t)
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	rel := RelationField("Garden/Owner", "Garden/Flower", ManyToOne, "Garden/Owned")
	err := c.CreateAutoLinkedRelation(context.Background(), schema, "Garden/Flower", rel,
		[]LinkMatch{{From: "Garden/Name", To: "fibery/public-id"}})
	if err != nil {
		t.Fatalf("CreateAutoLinkedRelation: %v", err)
	}
	inner := innerCommands(t, batch)
	// 2 field creates (relation pair) + 4 set-metas.
	if len(inner) != 6 {
		t.Fatalf("want 6 inner commands, got %d", len(inner))
	}
	if inner[0]["command"] != CmdFieldCreate || inner[1]["command"] != CmdFieldCreate {
		t.Errorf("first two should be field creates: %v %v", inner[0]["command"], inner[1]["command"])
	}
	// Shared relation id across the pair.
	r0 := cmdArgs(t, inner[0])["fibery/meta"].(map[string]any)["fibery/relation"]
	r1 := cmdArgs(t, inner[1])["fibery/meta"].(map[string]any)["fibery/relation"]
	if r0 == nil || r0 != r1 {
		t.Errorf("relation ids differ: %v vs %v", r0, r1)
	}
	if findSetMeta(t, inner, metaLinkRule) == nil || findSetMeta(t, inner, metaLinkRuleFlag) == nil {
		t.Error("missing link-rule set-metas")
	}
}

func TestDisableAutoLink(t *testing.T) {
	var batch []Command
	srv := commandServer(t, `[{"success":true,"result":"ok"}]`, &batch)
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	if err := c.DisableAutoLink(context.Background(), "Garden/Flower", "Garden/Regions"); err != nil {
		t.Fatalf("DisableAutoLink: %v", err)
	}
	a := findSetMeta(t, innerCommands(t, batch), metaLinkRuleFlag)
	if a == nil || a["value"] != false {
		t.Errorf("disable set-meta = %v", a)
	}
}
