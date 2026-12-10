package fibery

import (
	"encoding/json"
	"testing"
)

func loadFixtureSchema(t *testing.T) *Schema {
	t.Helper()
	var s Schema
	if err := json.Unmarshal(readFixture(t, "schema_query_result.json"), &s); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	return &s
}

func TestFieldValidate(t *testing.T) {
	s := loadFixtureSchema(t)

	if err := TextField("Garden/Season").Validate(s, "Garden/Flower"); err != nil {
		t.Errorf("valid new field rejected: %v", err)
	}
	if err := TextField("Garden/Season").Validate(s, "Garden/Missing"); err == nil {
		t.Error("want error: holder not found")
	}
	if err := TextField("Jira/Season").Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: space mismatch")
	}
	if err := TextField("Garden/Name").Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: duplicate field")
	}
	if err := TextField("Garden/Bad!Name").Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: illegal name char")
	}

	// Relation to an existing target.
	if err := RelationField("Garden/Jira Link", "Jira/Flower", ManyToOne, "Jira/Back").
		Validate(s, "Garden/Flower"); err != nil {
		t.Errorf("valid relation rejected: %v", err)
	}
	if err := RelationField("Garden/Link", "Garden/Ghost", OneToOne, "Garden/Back").
		Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: relation target missing")
	}

	// Selects.
	if err := SingleSelectField("Garden/Sz", nil).Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: select needs options")
	}
	if err := SingleSelectField("Garden/Sz", []SelectOption{{Name: "S"}}, DefaultOption("XL")).
		Validate(s, "Garden/Flower"); err == nil {
		t.Error("want error: default not in options")
	}
}

func TestDatabaseValidate(t *testing.T) {
	s := loadFixtureSchema(t)

	if err := (DatabaseSpec{Name: "Garden/Bed"}).Validate(s); err != nil {
		t.Errorf("valid new DB rejected: %v", err)
	}
	if err := (DatabaseSpec{Name: "Nowhere/Bed"}).Validate(s); err == nil {
		t.Error("want error: space does not exist")
	}
	if err := (DatabaseSpec{Name: "Garden/Flower"}).Validate(s); err == nil {
		t.Error("want error: DB already exists")
	}
	if err := (DatabaseSpec{Name: "BadName"}).Validate(s); err == nil {
		t.Error("want error: not Space/Database")
	}
	// Inlined non-primitive field is rejected.
	if err := (DatabaseSpec{Name: "Garden/Bed", Fields: []FieldSpec{
		SingleSelectField("Garden/X", []SelectOption{{Name: "a"}}),
	}}).Validate(s); err == nil {
		t.Error("want error: non-primitive inline field")
	}
	// A relation, to itself too, is made with its database.
	if err := (DatabaseSpec{Name: "Garden/Bed", Fields: []FieldSpec{
		RelationField("Garden/Parent", "Garden/Bed", ManyToOne, "Garden/Children"), RichTextField("Garden/Notes"),
	}}).Validate(s); err != nil {
		t.Errorf("a self-relation and rich text rejected: %v", err)
	}
	if err := (DatabaseSpec{Name: "Garden/Bed", Fields: []FieldSpec{
		RelationField("Garden/Kin", "Garden/Ghost", ManyToOne, "Garden/Back"),
	}}).Validate(s); err == nil {
		t.Error("want error: relation target missing")
	}
}
