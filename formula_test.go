package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CreateFormulaField posts the field as the web app does: a read-only
// formula field with its expression and params, and a description that is
// there even when empty.
func TestCreateFormulaField(t *testing.T) {
	var asked map[string]any
	status, answer := http.StatusOK, `{"createdSynced":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/field-creator/field" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		asked = nil
		_ = json.Unmarshal(body, &asked)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	formula := Formula{Expression: []any{"q/concat", []any{"Garden/Name"}, "$formulaParam1"}, Params: map[string]any{"$formulaParam1": "!"}}
	if err := c.CreateFormulaField(ctx, "Garden/Flower", "Garden/Loud Name", FieldText, formula); err != nil {
		t.Fatal(err)
	}
	field, _ := asked["fieldObject"].(map[string]any)
	meta, _ := field["fibery/meta"].(map[string]any)
	sent, _ := meta["formula/formula"].(map[string]any)
	if field["fibery/holder-type"] != "Garden/Flower" || field["fibery/name"] != "Garden/Loud Name" || field["fibery/type"] != "fibery/text" {
		t.Errorf("field = %v", field)
	}
	if desc, has := field["fibery/description"]; !has || desc != nil {
		t.Errorf("description = %v, %v: want it there and null", desc, has)
	}
	if meta["fibery/readonly?"] != true || meta["formula/formula?"] != true {
		t.Errorf("meta = %v", meta)
	}
	expr, _ := sent["expression"].([]any)
	params, _ := sent["params"].(map[string]any)
	if len(expr) != 3 || expr[0] != "q/concat" || params["$formulaParam1"] != "!" {
		t.Errorf("formula = %v", sent)
	}

	// Options are a field's own, and a formula with no params sends an
	// empty object, as the web app does.
	err := c.CreateFormulaField(ctx, "Garden/Flower", "Garden/Cost", FieldDecimal, Formula{Expression: []any{"Garden/Budget"}},
		Describe("what it costs"), MoneyFormat("USD", 2))
	if err != nil {
		t.Fatal(err)
	}
	field, _ = asked["fieldObject"].(map[string]any)
	meta, _ = field["fibery/meta"].(map[string]any)
	sent, _ = meta["formula/formula"].(map[string]any)
	if params, ok := sent["params"].(map[string]any); !ok || len(params) != 0 {
		t.Errorf("params = %#v, want {}", sent["params"])
	}
	if field["fibery/description"] != "what it costs" || meta["ui/number-format"] != "Money" || meta["formula/formula?"] != true {
		t.Errorf("field = %v", field)
	}

	// What Fibery refuses is an error that says why.
	status, answer = http.StatusBadRequest, `{"message":"\"Garden/Cost\" field for \"Garden/Flower\" database already exists."}`
	if err := c.CreateFormulaField(ctx, "Garden/Flower", "Garden/Cost", FieldDecimal, formula); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("refused: err = %v", err)
	}
	status = http.StatusOK
	if err := c.CreateFormulaField(ctx, "Garden/Flower", "Garden/Cost", FieldDecimal, formula); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a message with a 200: err = %v", err)
	}

	// Nothing is sent for a field with no database, name, type or expression.
	asked = nil
	for _, call := range []func() error{
		func() error { return c.CreateFormulaField(ctx, "", "Garden/A", FieldText, formula) },
		func() error { return c.CreateFormulaField(ctx, "Garden/Flower", "", FieldText, formula) },
		func() error { return c.CreateFormulaField(ctx, "Garden/Flower", "Garden/A", "", formula) },
		func() error { return c.CreateFormulaField(ctx, "Garden/Flower", "Garden/A", FieldText, Formula{}) },
	} {
		if err := call(); err == nil || asked != nil {
			t.Errorf("err = %v, asked = %v", err, asked)
		}
	}
}

// A schema's field says whether it is a formula or a lookup, and gives the
// formula as Fibery stores it: written in field ids.
func TestFieldFormula(t *testing.T) {
	var typ Type
	raw := `{"fibery/name":"Garden/Flower","fibery/fields":[
		{"fibery/name":"Garden/Name","fibery/type":"fibery/text","fibery/meta":{}},
		{"fibery/name":"Garden/Loud","fibery/type":"fibery/text","fibery/meta":{"fibery/readonly?":true,"formula/formula?":true,
			"formula/formula":{"expression":["q/concat",["48517a6b"],"$formulaParam1"],"params":{"$formulaParam1":"!"}}}},
		{"fibery/name":"Garden/Owners","fibery/type":"fibery/user","fibery/meta":{"formula/formula?":true,"formula/lookup?":true,
			"formula/formula":{"expression":{"q/from":["a"],"q/select":{"fibery/id":["b","c"]}},"params":{}}}}]}`
	if err := json.Unmarshal([]byte(raw), &typ); err != nil {
		t.Fatal(err)
	}
	if f := typ.Field("Garden/Name"); f.Formula() != nil || f.Lookup() {
		t.Errorf("a plain field: %v, %v", f.Formula(), f.Lookup())
	}
	loud := typ.Field("Garden/Loud")
	got := loud.Formula()
	if got == nil || loud.Lookup() {
		t.Fatalf("a formula: %v, %v", got, loud.Lookup())
	}
	if expr, _ := got.Expression.([]any); len(expr) != 3 || expr[0] != "q/concat" || got.Params["$formulaParam1"] != "!" {
		t.Errorf("formula = %+v", got)
	}
	if f := typ.Field("Garden/Owners"); f.Formula() == nil || !f.Lookup() {
		t.Errorf("a lookup: %v, %v", f.Formula(), f.Lookup())
	}
	// The flag says whether a field is a formula, not what else its meta holds.
	off := Field{Meta: map[string]any{"formula/formula?": false, "formula/formula": map[string]any{"expression": "x", "params": map[string]any{}}}}
	if off.Formula() != nil {
		t.Errorf("a field whose flag is off: %v", off.Formula())
	}
}
