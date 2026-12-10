package fibery

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"strings"
)

// uuidV4 generates a random RFC-4122 v4 UUID, used for relation-pair ids and
// select-option entity ids. Stdlib-only (no external uuid dependency).
func uuidV4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("fibery: generate uuid: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// Schema-mutation command names (POST /api/commands). Schema commands are wrapped
// in a fibery.schema/batch; operations that mix schema and entity commands (the
// select-field flow) are wrapped in a fibery.command/batch.
const (
	CmdSchemaBatch   = "fibery.schema/batch"
	CmdCommandBatch  = "fibery.command/batch"
	CmdTypeCreate    = "schema.type/create"
	CmdTypeRename    = "schema.type/rename"
	CmdTypeDelete    = "schema.type/delete"
	CmdFieldCreate   = "schema.field/create"
	CmdFieldRename   = "schema.field/rename"
	CmdFieldDelete   = "schema.field/delete"
	CmdFieldSetMeta  = "schema.field/set-meta"
	CmdEnumCreate    = "schema.enum/create"
	CmdInstallMixins = "fibery.app/install-mixins"
)

// Fibery field-type identifiers usable as FieldSpec types.
const (
	FieldText          = "fibery/text"
	FieldInt           = "fibery/int"
	FieldDecimal       = "fibery/decimal"
	FieldBool          = "fibery/bool"
	FieldDate          = "fibery/date"
	FieldDateTime      = "fibery/date-time"
	FieldDateRange     = "fibery/date-range"
	FieldDateTimeRange = "fibery/date-time-range"
	FieldLocation      = "fibery/location"
	FieldEmoji         = "fibery/emoji"
	FieldJSON          = "fibery/json-value"
	FieldUUID          = "fibery/uuid"
	FieldRichText      = "Collaboration~Documents/Document"
	FieldFile          = "fibery/file"
)

// splitName splits a fully-qualified "Space/Name" into its parts.
func splitName(qualified string) (space, name string, ok bool) {
	i := strings.IndexByte(qualified, '/')
	if i <= 0 || i >= len(qualified)-1 {
		return "", "", false
	}
	return qualified[:i], qualified[i+1:], true
}

// schemaBatchCommand wraps schema-only commands in a fibery.schema/batch.
func schemaBatchCommand(cmds []Command) Command {
	return Command{Command: CmdSchemaBatch, Args: map[string]any{"commands": cmds}}
}

// SchemaBatch runs schema-only commands (schema.type/*, schema.field/*,
// schema.enum/*) in a single fibery.schema/batch.
func (c *Client) SchemaBatch(ctx context.Context, cmds ...Command) error {
	if len(cmds) == 0 {
		return nil
	}
	_, err := c.runCommand(ctx, schemaBatchCommand(cmds))
	return err
}

// CommandBatch runs a heterogeneous batch (mixed schema and entity commands) in a
// single fibery.command/batch — used for the select-field flow, where option
// entities are created between schema commands.
func (c *Client) CommandBatch(ctx context.Context, cmds ...Command) error {
	if len(cmds) == 0 {
		return nil
	}
	_, err := c.runCommand(ctx, Command{Command: CmdCommandBatch, Args: map[string]any{"commands": cmds}})
	return err
}

// SelectOption is one option of a single- or multi-select field. Value is set
// only when the field enables numeric option values.
type SelectOption struct {
	Name  string
	Color string
	Icon  string
	Value *float64
}

// Cardinality is the relationship arity of a RelationField.
type Cardinality string

const (
	OneToOne   Cardinality = "one-to-one"
	OneToMany  Cardinality = "one-to-many"
	ManyToOne  Cardinality = "many-to-one"
	ManyToMany Cardinality = "many-to-many"
)

type fieldKind int

const (
	kindPrimitive fieldKind = iota
	kindSingleSelect
	kindMultiSelect
	kindRelation
	kindRichText
	kindFiles
)

// FieldSpec describes a field to create on a database. Build one with a typed
// constructor (TextField, IntField, SingleSelectField, RelationField, …) rather
// than populating it directly.
type FieldSpec struct {
	Name        string
	Description string

	kind      fieldKind
	fieldType string
	meta      map[string]any

	// select
	options       []SelectOption
	defaultOption string

	// relation
	cardinality Cardinality
	targetType  string
	targetField string
}

// FieldOption configures a FieldSpec's metadata.
type FieldOption func(*FieldSpec)

// Required marks the field as required (fibery/required?).
func Required() FieldOption { return func(f *FieldSpec) { f.meta["fibery/required?"] = true } }

// ReadOnly marks the field read-only (fibery/readonly?).
func ReadOnly() FieldOption { return func(f *FieldSpec) { f.meta["fibery/readonly?"] = true } }

// Unique marks the field unique (fibery/unique?).
func Unique() FieldOption { return func(f *FieldSpec) { f.meta["fibery/unique?"] = true } }

// Title marks a text field as the database's title field (ui/title?).
func Title() FieldOption { return func(f *FieldSpec) { f.meta["ui/title?"] = true } }

// DefaultValue sets the field's default (fibery/default-value).
func DefaultValue(v any) FieldOption {
	return func(f *FieldSpec) { f.meta["fibery/default-value"] = v }
}

// Describe sets the field description.
func Describe(s string) FieldOption { return func(f *FieldSpec) { f.Description = s } }

// DefaultOption sets the default option (by name) of a single/multi-select field.
func DefaultOption(name string) FieldOption {
	return func(f *FieldSpec) { f.defaultOption = name }
}

// UIType sets a text field's ui/type ("email", "url", "phone", or "text").
func UIType(t string) FieldOption { return func(f *FieldSpec) { f.meta["ui/type"] = t } }

// WithMeta sets an arbitrary fibery/meta key — the escape hatch for meta this SDK
// does not model with a dedicated option.
func WithMeta(key string, val any) FieldOption {
	return func(f *FieldSpec) { f.meta[key] = val }
}

// Number-format options for DecimalField.

// MoneyFormat formats a decimal as money with the given ISO-4217 currency code
// and precision.
func MoneyFormat(currencyCode string, precision int) FieldOption {
	return func(f *FieldSpec) {
		f.meta["ui/number-format"] = "Money"
		if currencyCode != "" {
			f.meta["ui/number-currency-code"] = currencyCode
		}
		f.meta["ui/number-precision"] = precision
	}
}

// PercentFormat formats a decimal as a percentage with the given precision.
func PercentFormat(precision int) FieldOption {
	return func(f *FieldSpec) {
		f.meta["ui/number-format"] = "Percent"
		f.meta["ui/number-precision"] = precision
	}
}

// NumberUnit sets a custom unit label on a number field (ui/number-unit).
func NumberUnit(unit string) FieldOption {
	return func(f *FieldSpec) { f.meta["ui/number-unit"] = unit }
}

// ThousandSeparator enables the thousands separator on a number field.
func ThousandSeparator() FieldOption {
	return func(f *FieldSpec) { f.meta["ui/number-thousand-separator?"] = true }
}

func newPrimitive(name, ftype string, opts ...FieldOption) FieldSpec {
	f := FieldSpec{Name: name, kind: kindPrimitive, fieldType: ftype, meta: map[string]any{}}
	for _, o := range opts {
		o(&f)
	}
	return f
}

// Primitive field constructors.

func TextField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldText, opts...)
}
func IntField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldInt, opts...)
}
func DecimalField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldDecimal, opts...)
}

// CheckboxField is false by default and required, as a checkbox made in
// Fibery's UI is: one is never empty, and a null written to it is refused.
// Options given override either.
func CheckboxField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldBool, append([]FieldOption{DefaultValue(false), Required()}, opts...)...)
}
func DateField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldDate, opts...)
}
func DateTimeField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldDateTime, opts...)
}
func DateRangeField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldDateRange, opts...)
}
func DateTimeRangeField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldDateTimeRange, opts...)
}
func LocationField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldLocation, opts...)
}
func EmojiField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldEmoji, opts...)
}
func JSONField(name string, opts ...FieldOption) FieldSpec {
	return newPrimitive(name, FieldJSON, opts...)
}

func newSelect(name string, kind fieldKind, options []SelectOption, opts ...FieldOption) FieldSpec {
	f := FieldSpec{Name: name, kind: kind, meta: map[string]any{}, options: options}
	for _, o := range opts {
		o(&f)
	}
	return f
}

// SingleSelectField creates a single-select field with the given options. Use
// DefaultOption to set the default and Required to make it mandatory.
func SingleSelectField(name string, options []SelectOption, opts ...FieldOption) FieldSpec {
	return newSelect(name, kindSingleSelect, options, opts...)
}

// MultiSelectField creates a multi-select field with the given options.
func MultiSelectField(name string, options []SelectOption, opts ...FieldOption) FieldSpec {
	return newSelect(name, kindMultiSelect, options, opts...)
}

// enumTypeName is the enum database name convention for a select field:
// "{FieldFullName}_{HolderType}".
func enumTypeName(fieldName, holderType string) string {
	return fieldName + "_" + holderType
}

// expandSelect renders the multi-command plan for a single/multi-select field:
// enum type + field create (pre), option entities (entities), and default/required
// set-meta (post, since default references an option id created in entities).
func (f FieldSpec) expandSelect(holderType string) (pre, entities, post []Command, err error) {
	enumType := enumTypeName(f.Name, holderType)

	pre = append(pre, Command{Command: CmdEnumCreate, Args: map[string]any{"fibery/name": enumType}})

	fieldMeta := map[string]any{}
	for k, v := range f.meta {
		if k == "fibery/required?" { // applied via set-meta after options exist
			continue
		}
		fieldMeta[k] = v
	}
	if f.kind == kindMultiSelect {
		// A multi-select is the enum field made a collection. Fibery adds the
		// internal type-component?/relation meta itself when it materializes the
		// field — sending fibery/type-component? here is rejected.
		fieldMeta["fibery/collection?"] = true
	}
	fargs := map[string]any{"fibery/holder-type": holderType, "fibery/name": f.Name, "fibery/type": enumType}
	if len(fieldMeta) > 0 {
		fargs["fibery/meta"] = fieldMeta
	}
	if f.Description != "" {
		fargs["fibery/description"] = f.Description
	}
	pre = append(pre, Command{Command: CmdFieldCreate, Args: fargs})

	var defaultID string
	for i, opt := range f.options {
		id, err := uuidV4()
		if err != nil {
			return nil, nil, nil, err
		}
		ent := map[string]any{"enum/name": opt.Name, "fibery/id": id, "fibery/rank": i * 1000000}
		if opt.Color != "" {
			ent["enum/color"] = opt.Color
		}
		if opt.Icon != "" {
			ent["enum/icon"] = opt.Icon
		}
		if opt.Value != nil {
			ent["enum/value"] = *opt.Value
		}
		entities = append(entities, Command{Command: CmdEntityCreate, Args: map[string]any{"type": enumType, "entity": ent}})
		if opt.Name == f.defaultOption {
			defaultID = id
		}
	}
	if f.defaultOption != "" && defaultID == "" {
		return nil, nil, nil, fmt.Errorf("fibery: field %q: default option %q is not in the options list", f.Name, f.defaultOption)
	}
	if defaultID != "" {
		post = append(post, setMetaCommand(f.Name, holderType, "fibery/default-value", map[string]any{"fibery/id": defaultID}))
	}
	if f.meta["fibery/required?"] == true {
		post = append(post, setMetaCommand(f.Name, holderType, "fibery/required?", true))
	}
	return pre, entities, post, nil
}

// RichTextField creates a rich-text (document) field.
func RichTextField(name string, opts ...FieldOption) FieldSpec {
	f := FieldSpec{Name: name, kind: kindRichText, fieldType: FieldRichText,
		meta: map[string]any{"fibery/entity-component?": true}}
	for _, o := range opts {
		o(&f)
	}
	return f
}

// FilesField creates a files/attachments field (a collection).
func FilesField(name string, opts ...FieldOption) FieldSpec {
	f := FieldSpec{Name: name, kind: kindFiles, fieldType: FieldFile,
		meta: map[string]any{"fibery/collection?": true, "fibery/entity-component?": true}}
	for _, o := range opts {
		o(&f)
	}
	return f
}

// RelationField creates a relation between the holder database and targetType.
// name is the field created on the holder; targetFieldName is the reciprocal
// field created on targetType. card sets the arity from the holder's perspective
// (e.g. OneToMany = the holder has many of targetType).
func RelationField(name, targetType string, card Cardinality, targetFieldName string, opts ...FieldOption) FieldSpec {
	f := FieldSpec{Name: name, kind: kindRelation, meta: map[string]any{},
		cardinality: card, targetType: targetType, targetField: targetFieldName}
	for _, o := range opts {
		o(&f)
	}
	return f
}

// cardinalityCollections reports whether the holder-side and target-side fields
// are collections for a given cardinality.
func cardinalityCollections(card Cardinality) (holderCollection, targetCollection bool, ok bool) {
	switch card {
	case OneToOne:
		return false, false, true
	case OneToMany:
		return true, false, true
	case ManyToOne:
		return false, true, true
	case ManyToMany:
		return true, true, true
	default:
		return false, false, false
	}
}

// expandRelation renders the two paired schema.field/create commands (holder side
// + target side) that share one generated fibery/relation id.
func (f FieldSpec) expandRelation(holderType string) (pre, entities, post []Command, err error) {
	if f.targetType == "" || f.targetField == "" {
		return nil, nil, nil, fmt.Errorf("fibery: relation field %q requires a target type and target field name", f.Name)
	}
	holderCollection, targetCollection, ok := cardinalityCollections(f.cardinality)
	if !ok {
		return nil, nil, nil, fmt.Errorf("fibery: relation field %q: invalid cardinality %q", f.Name, f.cardinality)
	}
	relID, err := uuidV4()
	if err != nil {
		return nil, nil, nil, err
	}

	holderMeta := map[string]any{"fibery/relation": relID}
	maps.Copy(holderMeta, f.meta)
	if holderCollection {
		holderMeta["fibery/collection?"] = true
	}
	holderArgs := map[string]any{"fibery/holder-type": holderType, "fibery/name": f.Name, "fibery/type": f.targetType, "fibery/meta": holderMeta}
	if f.Description != "" {
		holderArgs["fibery/description"] = f.Description
	}

	targetMeta := map[string]any{"fibery/relation": relID}
	if targetCollection {
		targetMeta["fibery/collection?"] = true
	}
	targetArgs := map[string]any{"fibery/holder-type": f.targetType, "fibery/name": f.targetField, "fibery/type": holderType, "fibery/meta": targetMeta}

	return []Command{
		{Command: CmdFieldCreate, Args: holderArgs},
		{Command: CmdFieldCreate, Args: targetArgs},
	}, nil, nil, nil
}

func setMetaCommand(fieldName, holderType, key string, value any) Command {
	return Command{Command: CmdFieldSetMeta, Args: map[string]any{
		"name": fieldName, "holder-type": holderType, "key": key, "value": value,
	}}
}

// fieldObject renders the {fibery/name, fibery/type, fibery/meta} object used both
// inline in schema.type/create and (with fibery/holder-type added) in
// schema.field/create.
func (f FieldSpec) fieldObject() map[string]any {
	obj := map[string]any{"fibery/name": f.Name, "fibery/type": f.fieldType}
	if len(f.meta) > 0 {
		obj["fibery/meta"] = f.meta
	}
	if f.Description != "" {
		obj["fibery/description"] = f.Description
	}
	return obj
}

// expand renders a field into the commands that create it: pre (schema commands
// run first — enum/field creates), entities (option entities for selects), and
// post (schema.field/set-meta run after entities exist). Primitive-like fields
// produce a single schema.field/create in pre.
func (f FieldSpec) expand(holderType string) (pre, entities, post []Command, err error) {
	switch f.kind {
	case kindPrimitive, kindRichText, kindFiles:
		args := f.fieldObject()
		args["fibery/holder-type"] = holderType
		return []Command{{Command: CmdFieldCreate, Args: args}}, nil, nil, nil
	case kindSingleSelect, kindMultiSelect:
		return f.expandSelect(holderType)
	case kindRelation:
		return f.expandRelation(holderType)
	default:
		return nil, nil, nil, fmt.Errorf("fibery: field %q: unsupported kind %d", f.Name, f.kind)
	}
}

// AddFields creates fields on an existing database. Schema-only fields go in a
// single fibery.schema/batch; select fields (which interleave option-entity
// creates) switch the whole operation to a fibery.command/batch.
func (c *Client) AddFields(ctx context.Context, holderType string, fields ...FieldSpec) error {
	if holderType == "" {
		return fmt.Errorf("fibery: AddFields requires a holderType")
	}
	var pre, entities, post []Command
	for _, f := range fields {
		p, e, po, err := f.expand(holderType)
		if err != nil {
			return err
		}
		pre = append(pre, p...)
		entities = append(entities, e...)
		post = append(post, po...)
	}
	if len(entities) == 0 && len(post) == 0 {
		return c.SchemaBatch(ctx, pre...)
	}
	cmds := []Command{schemaBatchCommand(pre)}
	cmds = append(cmds, entities...)
	if len(post) > 0 {
		cmds = append(cmds, schemaBatchCommand(post))
	}
	return c.CommandBatch(ctx, cmds...)
}

// DatabaseSpec describes a database (type) to create. Name is fully qualified
// "Space/Database"; the space must already exist. Fields are extra fields created
// with the database, in the same schema batch: primitives inline, and relations
// (to itself too), rich text and files after it. A select's options are
// entities, which no schema batch makes: add one afterwards with AddFields, or
// use EnsureDatabase. Mixins (MixinRank) are installed in the same batch.
//
// The required base fields (Name/title, fibery/id, fibery/public-id, creation and
// modification dates) are added automatically by CreateDatabase — do not list
// them in Fields. NOTE: Fibery rejects fibery/secured? = false on any field, so
// none of the fields sent carry a secured? meta (the default applies).
type DatabaseSpec struct {
	Name   string
	Icon   string
	Color  string
	Fields []FieldSpec
	Mixins []string
}

// systemFields returns the base fields a schema.type/create must include. Fibery
// requires these to be present, but rejects fibery/secured? = false, so no
// secured? meta is set (the default is applied).
func systemFields(space string) []map[string]any {
	return []map[string]any{
		{"fibery/name": space + "/Name", "fibery/type": FieldText, "fibery/meta": map[string]any{"ui/title?": true}},
		{"fibery/name": "fibery/id", "fibery/type": FieldUUID, "fibery/meta": map[string]any{"fibery/id?": true, "fibery/readonly?": true}},
		{"fibery/name": "fibery/public-id", "fibery/type": FieldText, "fibery/meta": map[string]any{"fibery/public-id?": true, "fibery/readonly?": true}},
		{"fibery/name": "fibery/creation-date", "fibery/type": FieldDateTime, "fibery/meta": map[string]any{"fibery/creation-date?": true, "fibery/readonly?": true, "fibery/default-value": "$now"}},
		{"fibery/name": "fibery/modification-date", "fibery/type": FieldDateTime, "fibery/meta": map[string]any{"fibery/modification-date?": true, "fibery/readonly?": true, "fibery/required?": true, "fibery/default-value": "$now"}},
	}
}

// createCommands renders the schema.type/create for the database, and after
// it the commands a schema batch needs for what can't be inlined.
func (s DatabaseSpec) createCommands() (create Command, after []Command, err error) {
	space, _, ok := splitName(s.Name)
	if !ok {
		return Command{}, nil, fmt.Errorf("fibery: database name %q must be \"Space/Database\"", s.Name)
	}
	meta := map[string]any{"fibery/domain?": true}
	if s.Color != "" {
		meta["ui/color"] = s.Color
	}
	if s.Icon != "" {
		meta["ui.icon"] = s.Icon
	}
	fields := systemFields(space)
	for _, f := range s.Fields {
		switch f.kind {
		case kindPrimitive:
			fields = append(fields, f.fieldObject())
		case kindSingleSelect, kindMultiSelect:
			return Command{}, nil, fmt.Errorf("fibery: database %q field %q: a select can't be made with its database; use AddFields or EnsureDatabase", s.Name, f.Name)
		default:
			pre, _, _, err := f.expand(s.Name)
			if err != nil {
				return Command{}, nil, err
			}
			after = append(after, pre...)
		}
	}
	return Command{Command: CmdTypeCreate, Args: map[string]any{
		"fibery/name":   s.Name,
		"fibery/meta":   meta,
		"fibery/fields": fields,
	}}, after, nil
}

// Built-in mixin ids for InstallMixins.
const MixinRank = "fibery/rank-mixin"

// RenameType renames a database.
func (c *Client) RenameType(ctx context.Context, fromName, toName string) error {
	return c.SchemaBatch(ctx, Command{Command: CmdTypeRename, Args: map[string]any{
		"from-name": fromName, "to-name": toName,
	}})
}

// DeleteType deletes a database. deleteEntities also removes its entities;
// deleteRelatedFields removes reciprocal relation fields on other databases.
func (c *Client) DeleteType(ctx context.Context, name string, deleteEntities, deleteRelatedFields bool) error {
	return c.SchemaBatch(ctx, Command{Command: CmdTypeDelete, Args: map[string]any{
		"name": name, "delete-entities?": deleteEntities, "delete-related-fields?": deleteRelatedFields,
	}})
}

// RenameField renames a field on a database.
func (c *Client) RenameField(ctx context.Context, holderType, fromName, toName string) error {
	return c.SchemaBatch(ctx, Command{Command: CmdFieldRename, Args: map[string]any{
		"holder-type": holderType, "from-name": fromName, "to-name": toName,
	}})
}

// DeleteField deletes a field. deleteValues also drops stored values.
func (c *Client) DeleteField(ctx context.Context, holderType, name string, deleteValues bool) error {
	return c.SchemaBatch(ctx, Command{Command: CmdFieldDelete, Args: map[string]any{
		"holder-type": holderType, "name": name, "delete-values?": deleteValues,
	}})
}

// SetFieldMeta sets one fibery/meta key on an existing field.
func (c *Client) SetFieldMeta(ctx context.Context, holderType, name, key string, value any) error {
	return c.SchemaBatch(ctx, setMetaCommand(name, holderType, key, value))
}

// InstallMixins installs mixins (e.g. MixinRank) on databases, keyed by database
// name.
func (c *Client) InstallMixins(ctx context.Context, mixinsByType map[string][]string) error {
	return c.SchemaBatch(ctx, Command{Command: CmdInstallMixins, Args: map[string]any{"types": mixinsByType}})
}

// CreateDatabase creates one database.
func (c *Client) CreateDatabase(ctx context.Context, spec DatabaseSpec) error {
	return c.CreateDatabases(ctx, spec)
}

// CreateDatabases creates one or more databases in a single fibery.schema/batch,
// which Fibery applies whole or not at all: every database first, then their
// relations and other fields, then their mixins.
func (c *Client) CreateDatabases(ctx context.Context, specs ...DatabaseSpec) error {
	cmds, err := createDatabaseCommands(specs...)
	if err != nil {
		return err
	}
	return c.SchemaBatch(ctx, cmds...)
}

func createDatabaseCommands(specs ...DatabaseSpec) ([]Command, error) {
	cmds := make([]Command, 0, len(specs))
	var after []Command
	mixins := map[string][]string{}
	for _, s := range specs {
		create, more, err := s.createCommands()
		if err != nil {
			return nil, err
		}
		cmds, after = append(cmds, create), append(after, more...)
		if len(s.Mixins) > 0 {
			mixins[s.Name] = s.Mixins
		}
	}
	cmds = append(cmds, after...)
	if len(mixins) > 0 {
		cmds = append(cmds, Command{Command: CmdInstallMixins, Args: map[string]any{"types": mixins}})
	}
	return cmds, nil
}
