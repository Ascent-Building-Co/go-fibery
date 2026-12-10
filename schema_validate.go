package fibery

import (
	"context"
	"fmt"
	"unicode"
)

// validNamePart reports whether the part after "Space/" is a legal Fibery name:
// non-empty and only letters, numbers, and spaces.
func validNamePart(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' {
			return false
		}
	}
	return true
}

// hasSpace reports whether any type in the schema belongs to the given space
// (namespace prefix). Used to check a target space exists before creating in it.
func (s *Schema) hasSpace(space string) bool {
	for i := range s.Types {
		if sp, _, ok := splitName(s.Types[i].Name); ok && sp == space {
			return true
		}
	}
	return false
}

// Validate checks a FieldSpec against the live schema before it is created on
// holderType: name legality, matching space prefix, that the holder exists, no
// duplicate field, and — for relations/selects — that targets/options are sound.
// It is optional; AddFields does not call it. Use ValidateAndAddFields to combine
// the two.
func (f FieldSpec) Validate(schema *Schema, holderType string) error {
	space, part, ok := splitName(f.Name)
	if !ok || !validNamePart(part) {
		return fmt.Errorf("fibery: invalid field name %q (want \"Space/Name\", name letters/numbers/spaces only)", f.Name)
	}
	holder := schema.TypeByName(holderType)
	if holder == nil {
		return fmt.Errorf("fibery: holder database %q not found", holderType)
	}
	if hSpace, _, _ := splitName(holderType); space != hSpace {
		return fmt.Errorf("fibery: field %q space %q must match holder space %q", f.Name, space, hSpace)
	}
	if holder.Field(f.Name) != nil {
		return fmt.Errorf("fibery: field %q already exists on %q", f.Name, holderType)
	}

	switch f.kind {
	case kindRelation:
		target := schema.TypeByName(f.targetType)
		if target == nil {
			return fmt.Errorf("fibery: relation target database %q not found", f.targetType)
		}
		tSpace, tPart, ok := splitName(f.targetField)
		if !ok || !validNamePart(tPart) {
			return fmt.Errorf("fibery: invalid relation target field name %q", f.targetField)
		}
		if targetSpace, _, _ := splitName(f.targetType); tSpace != targetSpace {
			return fmt.Errorf("fibery: relation target field %q space must match target %q", f.targetField, f.targetType)
		}
		if target.Field(f.targetField) != nil {
			return fmt.Errorf("fibery: relation target field %q already exists on %q", f.targetField, f.targetType)
		}
		if _, _, ok := cardinalityCollections(f.cardinality); !ok {
			return fmt.Errorf("fibery: relation field %q: invalid cardinality %q", f.Name, f.cardinality)
		}
	case kindSingleSelect, kindMultiSelect:
		if len(f.options) == 0 {
			return fmt.Errorf("fibery: select field %q needs at least one option", f.Name)
		}
		if f.defaultOption != "" && !f.hasOption(f.defaultOption) {
			return fmt.Errorf("fibery: select field %q: default option %q is not in the options list", f.Name, f.defaultOption)
		}
	}
	return nil
}

func (f FieldSpec) hasOption(name string) bool {
	for _, o := range f.options {
		if o.Name == name {
			return true
		}
	}
	return false
}

// Validate checks a DatabaseSpec against the live schema: name legality, that the
// target space exists, that the database does not already exist, and that inlined
// fields are in the right space, none a select, and a relation's target exists
// or is the database itself. Optional; CreateDatabase does not call it.
func (s DatabaseSpec) Validate(schema *Schema) error {
	space, part, ok := splitName(s.Name)
	if !ok || !validNamePart(part) {
		return fmt.Errorf("fibery: invalid database name %q (want \"Space/Database\")", s.Name)
	}
	if !schema.hasSpace(space) {
		return fmt.Errorf("fibery: space %q does not exist (create the space first)", space)
	}
	if schema.TypeByName(s.Name) != nil {
		return fmt.Errorf("fibery: database %q already exists", s.Name)
	}
	for _, f := range s.Fields {
		switch f.kind {
		case kindSingleSelect, kindMultiSelect:
			return fmt.Errorf("fibery: database %q field %q: a select can't be made with its database; use AddFields or EnsureDatabase", s.Name, f.Name)
		case kindRelation:
			if f.targetType != s.Name && schema.TypeByName(f.targetType) == nil {
				return fmt.Errorf("fibery: field %q: relation target database %q not found", f.Name, f.targetType)
			}
		}
		fSpace, fPart, ok := splitName(f.Name)
		if !ok || !validNamePart(fPart) {
			return fmt.Errorf("fibery: invalid field name %q", f.Name)
		}
		if fSpace != space {
			return fmt.Errorf("fibery: field %q space must match database space %q", f.Name, space)
		}
	}
	return nil
}

// ValidateAndAddFields fetches the schema, validates every field against it, and
// then adds them — the one-call safe path.
func (c *Client) ValidateAndAddFields(ctx context.Context, holderType string, fields ...FieldSpec) error {
	schema, err := c.Schema(ctx)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if err := f.Validate(schema, holderType); err != nil {
			return err
		}
	}
	return c.AddFields(ctx, holderType, fields...)
}

// ValidateAndCreateDatabase fetches the schema, validates the spec against it, and
// then creates the database.
func (c *Client) ValidateAndCreateDatabase(ctx context.Context, spec DatabaseSpec) error {
	schema, err := c.Schema(ctx)
	if err != nil {
		return err
	}
	if err := spec.Validate(schema); err != nil {
		return err
	}
	return c.CreateDatabase(ctx, spec)
}
