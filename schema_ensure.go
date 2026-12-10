package fibery

import (
	"context"
	"fmt"
)

// SchemaPlan is what a schema lacks of a DatabaseSpec.
type SchemaPlan struct {
	Create bool        // the database does not exist
	Fields []FieldSpec // the fields to make: all of them where Create is set
	Mixins []string    // the mixins to install
	// Differs are fields that are there as something else. They are reported
	// and never changed: a plan only ever adds.
	Differs []FieldDiff
}

// FieldDiff is a field the schema has otherwise than a spec wants it.
type FieldDiff struct {
	Name string
	Have string // the type it has, with "(collection)" where it is one
	Want string
}

// Empty reports whether the plan makes nothing. Differs don't count.
func (p SchemaPlan) Empty() bool { return !p.Create && len(p.Fields) == 0 && len(p.Mixins) == 0 }

// shape is the type a field has in the schema once made, and whether it is a
// collection.
func (f FieldSpec) shape(holderType string) string {
	typ, collection := f.fieldType, f.meta["fibery/collection?"] == true
	switch f.kind {
	case kindRelation:
		typ = f.targetType
		collection, _, _ = cardinalityCollections(f.cardinality)
	case kindSingleSelect, kindMultiSelect:
		typ, collection = enumTypeName(f.Name, holderType), f.kind == kindMultiSelect
	}
	return shapeOf(typ, collection)
}

func shapeOf(typ string, collection bool) string {
	if collection {
		return typ + " (collection)"
	}
	return typ
}

// Plan compares the spec with a schema and says what the schema lacks of it. It
// sends nothing. An error is a spec that could not be made at all: a bad name,
// a space that doesn't exist, a relation to a database that doesn't.
func (s DatabaseSpec) Plan(schema *Schema) (SchemaPlan, error) {
	space, part, ok := splitName(s.Name)
	if !ok || !validNamePart(part) {
		return SchemaPlan{}, fmt.Errorf("fibery: invalid database name %q (want \"Space/Database\")", s.Name)
	}
	if !schema.hasSpace(space) {
		return SchemaPlan{}, fmt.Errorf("fibery: space %q does not exist (create the space first)", space)
	}
	have := schema.TypeByName(s.Name)
	plan := SchemaPlan{Create: have == nil}
	for _, m := range s.Mixins {
		if mixins, _ := mixinsOf(have)[m].(bool); !mixins {
			plan.Mixins = append(plan.Mixins, m)
		}
	}
	for _, f := range s.Fields {
		fSpace, fPart, ok := splitName(f.Name)
		if !ok || !validNamePart(fPart) || fSpace != space {
			return SchemaPlan{}, fmt.Errorf("fibery: invalid field name %q (want %q and a name of letters, numbers and spaces)", f.Name, space+"/Name")
		}
		// The other end of a relation: on this database, or one that exists.
		var target *Type
		if f.kind == kindRelation {
			if target = schema.TypeByName(f.targetType); target == nil && f.targetType != s.Name {
				return SchemaPlan{}, fmt.Errorf("fibery: field %q: relation target database %q not found", f.Name, f.targetType)
			}
			if _, _, ok := cardinalityCollections(f.cardinality); !ok {
				return SchemaPlan{}, fmt.Errorf("fibery: relation field %q: invalid cardinality %q", f.Name, f.cardinality)
			}
		}
		want := f.shape(s.Name)
		var existing *Field
		if have != nil {
			existing = have.Field(f.Name)
		}
		switch {
		case existing != nil:
			if got := shapeOf(existing.Type, existing.Collection()); got != want {
				plan.Differs = append(plan.Differs, FieldDiff{Name: f.Name, Have: got, Want: want})
			}
		case target != nil && target.Field(f.targetField) != nil:
			plan.Differs = append(plan.Differs, FieldDiff{Name: f.Name, Want: want,
				Have: fmt.Sprintf("nothing, though its other end %q is on %q", f.targetField, f.targetType)})
		default:
			plan.Fields = append(plan.Fields, f)
		}
	}
	return plan, nil
}

// mixinsOf is a database's installed mixins, by id.
func mixinsOf(t *Type) map[string]any {
	if t == nil {
		return nil
	}
	m, _ := t.Meta["app/mixins"].(map[string]any)
	return m
}

// EnsureDatabase reads the schema and makes what it lacks of the spec: the
// database, or the fields and mixins missing from one that exists. Everything
// but selects goes in one fibery.schema/batch, which Fibery applies whole or
// not at all; selects follow as AddFields sends them. It answers the plan it
// carried out. A field that is there as something else is in the plan's
// Differs and is left as it is, so the same call can be made at every start.
func (c *Client) EnsureDatabase(ctx context.Context, spec DatabaseSpec) (SchemaPlan, error) {
	schema, err := c.Schema(ctx)
	if err != nil {
		return SchemaPlan{}, err
	}
	plan, err := spec.Plan(schema)
	if err != nil {
		return SchemaPlan{}, err
	}
	var now, selects []FieldSpec
	for _, f := range plan.Fields {
		if f.kind == kindSingleSelect || f.kind == kindMultiSelect {
			selects = append(selects, f)
		} else {
			now = append(now, f)
		}
	}
	var cmds []Command
	if plan.Create {
		whole := spec
		whole.Fields = now
		if cmds, err = createDatabaseCommands(whole); err != nil {
			return SchemaPlan{}, err
		}
	} else {
		for _, f := range now {
			pre, _, _, err := f.expand(spec.Name)
			if err != nil {
				return SchemaPlan{}, err
			}
			cmds = append(cmds, pre...)
		}
		if len(plan.Mixins) > 0 {
			cmds = append(cmds, Command{Command: CmdInstallMixins, Args: map[string]any{"types": map[string][]string{spec.Name: plan.Mixins}}})
		}
	}
	if len(cmds) > 0 {
		if err := c.SchemaBatch(ctx, cmds...); err != nil {
			return SchemaPlan{}, err
		}
	}
	if len(selects) > 0 {
		if err := c.AddFields(ctx, spec.Name, selects...); err != nil {
			return SchemaPlan{}, err
		}
	}
	return plan, nil
}
