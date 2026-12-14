package fibery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Making a formula field is NOT part of Fibery's public API. The schema
// commands refuse a formula ("demands 'setup-formula' scope"); this is the
// address Fibery's own web app posts a new field to, observed on
// 2026-12-13, and may change without notice. An API token is accepted.
const fieldCreatorPath = "/api/field-creator/field"

// Formula returns the field's formula, or nil for a field that is not one.
// A lookup is a formula too: see Lookup.
func (f Field) Formula() *Formula {
	if !metaBool(f.Meta, "formula/formula?") {
		return nil
	}
	raw, err := json.Marshal(f.Meta["formula/formula"])
	if err != nil {
		return nil
	}
	var out Formula
	if json.Unmarshal(raw, &out) != nil || out.Expression == nil {
		return nil
	}
	return &out
}

// Lookup reports whether the field is a lookup: a formula that shows a
// field of a related entity.
func (f Field) Lookup() bool { return metaBool(f.Meta, "formula/lookup?") }

// CreateFormulaField adds a formula field to a database. The formula is a
// query expression and the literal values it names as "$formulaParam1" and
// so on. An expression read from a schema names fields by their fibery/id;
// one sent may name them by name ("Space/Field") and Fibery stores the ids.
// Examples, as the web app writes them:
//
//	["q/concat", ["Garden/Name"], "$formulaParam1"]
//	{"q/from": ["Garden/Beds"], "q/select": ["q/count", ["fibery/id"]], "q/limit": "q/no-limit"}
//
// The surest way to an expression is to make the formula by hand once and
// read it from the schema with Field.Formula.
// holderType and
// name are fully qualified ("Space/Database", "Space/Field"), fieldType is
// the type of what the formula gives (FieldText, FieldDecimal, a database's
// name for a relation), and opts are the field's own, such as Describe and
// MoneyFormat. The field is read-only, as every formula is.
//
// Fibery does not check the expression against fieldType: one that gives
// another type is taken, and the field is then empty for every entity. A
// name that is taken is refused. Undocumented: see fieldCreatorPath.
func (c *Client) CreateFormulaField(ctx context.Context, holderType, name, fieldType string, formula Formula, opts ...FieldOption) error {
	switch {
	case holderType == "" || name == "" || fieldType == "":
		return errors.New("fibery: CreateFormulaField requires a holderType, a name and a fieldType")
	case formula.Expression == nil:
		return fmt.Errorf("fibery: formula field %q: no expression", name)
	}
	params := formula.Params
	if params == nil {
		// The web app sends an empty object, never no params.
		params = map[string]any{}
	}
	spec := newPrimitive(name, fieldType, opts...)
	spec.meta["fibery/readonly?"] = true
	spec.meta["formula/formula?"] = true
	spec.meta["formula/formula"] = map[string]any{"expression": formula.Expression, "params": params}
	field := spec.fieldObject()
	field["fibery/holder-type"] = holderType
	if spec.Description == "" {
		// The key must be there, or the request is refused.
		field["fibery/description"] = nil
	}
	var out struct {
		Message string `json:"message"`
	}
	if err := c.do(ctx, "POST", fieldCreatorPath, map[string]any{"fieldObject": field}, &out); err != nil {
		return err
	}
	if out.Message != "" {
		return fmt.Errorf("fibery: formula field %q: %s", name, out.Message)
	}
	return nil
}
