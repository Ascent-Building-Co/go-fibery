package fibery

import (
	"context"
	"fmt"
)

// Auto-link ("link rule") field-meta keys.
const (
	metaReadonly     = "fibery/readonly?"
	metaLinkRuleFlag = "link-rule/link-rule?"
	metaLinkRule     = "link-rule/link-rule"
)

// LinkRuleOperand is one comparison in an auto-link rule: a field on the rule's
// holder type (Expression) related by Operator to a field on the related type
// (RelationExpression). The values are field ids; the slices allow a traversal
// path but are typically single-element.
type LinkRuleOperand struct {
	Expression         []string `json:"expression"`
	RelationExpression []string `json:"relationExpression"`
	Operator           string   `json:"operator"`
}

// LinkRule is the value of the link-rule/link-rule field meta that drives
// auto-linking of a relation.
type LinkRule struct {
	LogicalOperator string            `json:"logicalOperator"`
	Operands        []LinkRuleOperand `json:"operands"`
}

// LinkMatch is one auto-link condition, expressed by field NAME (resolved to ids
// via the schema). From is a field on the rule-owner (holder) type; To is a field
// on the related type.
//
// Both must be scalar, type-compatible fields — matching is typically text=text.
// fibery/uuid fields (including the built-in fibery/id) CANNOT be used: Fibery
// disables such a rule with reason "rule-condition-types-mismatch". To match a
// related entity by its identifier, target a text id field — "fibery/sync-id"
// (what the sync engine matches on, holding the external id as text) where present,
// otherwise "fibery/public-id" or a custom text field.
type LinkMatch struct {
	From string
	To   string
}

// AutoLink configures auto-linking on one relation field (the rule owner).
type AutoLink struct {
	HolderType  string // type owning the relation field that carries the rule
	FieldName   string // that relation field (fully qualified)
	RelatedType string // the type at the other end (where To fields resolve)
	Matches     []LinkMatch

	Operator        string // per-operand comparison; default "="
	LogicalOperator string // "and" / "or"; default "and"

	// Optional reverse relation field to also mark read-only, matching the UI's
	// behavior of making both sides of an auto-linked relation read-only.
	ReverseHolderType string
	ReverseFieldName  string
}

func (a AutoLink) buildRule(schema *Schema) (LinkRule, error) {
	holder := schema.TypeByName(a.HolderType)
	if holder == nil {
		return LinkRule{}, fmt.Errorf("fibery: auto-link holder type %q not found", a.HolderType)
	}
	related := schema.TypeByName(a.RelatedType)
	if related == nil {
		return LinkRule{}, fmt.Errorf("fibery: auto-link related type %q not found", a.RelatedType)
	}
	if len(a.Matches) == 0 {
		return LinkRule{}, fmt.Errorf("fibery: auto-link %q needs at least one match", a.FieldName)
	}
	op := a.Operator
	if op == "" {
		op = "="
	}
	lo := a.LogicalOperator
	if lo == "" {
		lo = "and"
	}
	rule := LinkRule{LogicalOperator: lo}
	for _, m := range a.Matches {
		ff := holder.Field(m.From)
		if ff == nil {
			return LinkRule{}, fmt.Errorf("fibery: auto-link From field %q not found on %q", m.From, a.HolderType)
		}
		tf := related.Field(m.To)
		if tf == nil {
			return LinkRule{}, fmt.Errorf("fibery: auto-link To field %q not found on %q", m.To, a.RelatedType)
		}
		// Fibery link rules compare scalar types and reject fibery/uuid operands
		// (including the built-in fibery/id): the rule is silently disabled with
		// reason "rule-condition-types-mismatch". Match a text id instead —
		// fibery/sync-id (what the sync engine uses) or fibery/public-id.
		if ff.Type == FieldUUID {
			return LinkRule{}, fmt.Errorf("fibery: auto-link From field %q is %s; link rules cannot compare uuid fields — match a text field (e.g. fibery/sync-id or fibery/public-id)", m.From, FieldUUID)
		}
		if tf.Type == FieldUUID {
			return LinkRule{}, fmt.Errorf("fibery: auto-link To field %q is %s; link rules cannot compare uuid fields (fibery/id included) — match a text field such as fibery/sync-id or fibery/public-id", m.To, FieldUUID)
		}
		rule.Operands = append(rule.Operands, LinkRuleOperand{
			Expression:         []string{ff.ID},
			RelationExpression: []string{tf.ID},
			Operator:           op,
		})
	}
	return rule, nil
}

func (a AutoLink) setMetaCommands(rule LinkRule) []Command {
	cmds := []Command{setMetaCommand(a.FieldName, a.HolderType, metaReadonly, true)}
	if a.ReverseHolderType != "" && a.ReverseFieldName != "" {
		cmds = append(cmds, setMetaCommand(a.ReverseFieldName, a.ReverseHolderType, metaReadonly, true))
	}
	cmds = append(cmds,
		setMetaCommand(a.FieldName, a.HolderType, metaLinkRuleFlag, true),
		setMetaCommand(a.FieldName, a.HolderType, metaLinkRule, rule),
	)
	return cmds
}

// EnableAutoLink turns an EXISTING relation field into an auto-linked, read-only
// relation. Match field names are resolved to ids via schema; use a To field of
// "fibery/id" to match the related entity's UUID.
func (c *Client) EnableAutoLink(ctx context.Context, schema *Schema, link AutoLink) error {
	rule, err := link.buildRule(schema)
	if err != nil {
		return err
	}
	return c.SchemaBatch(ctx, link.setMetaCommands(rule)...)
}

// DisableAutoLink turns off the link rule on a relation field (leaving the field
// in place). It does not clear read-only.
func (c *Client) DisableAutoLink(ctx context.Context, holderType, fieldName string) error {
	return c.SchemaBatch(ctx, setMetaCommand(fieldName, holderType, metaLinkRuleFlag, false))
}

// CreateAutoLinkedRelation creates a relation and enables auto-linking on it in a
// single fibery.schema/batch (atomic — matching the Fibery UI). rel must be a
// RelationField; the rule is placed on the holder side (holderType, rel.Name),
// matches From fields on holderType to To fields on rel's target type, and marks
// both sides read-only. For OR logic, a non-"=" operator, or the rule on the
// other side, create the relation with AddFields and then call EnableAutoLink.
func (c *Client) CreateAutoLinkedRelation(ctx context.Context, schema *Schema, holderType string, rel FieldSpec, matches []LinkMatch) error {
	if rel.kind != kindRelation {
		return fmt.Errorf("fibery: CreateAutoLinkedRelation requires a RelationField")
	}
	pre, entities, post, err := rel.expand(holderType)
	if err != nil {
		return err
	}
	if len(entities) > 0 || len(post) > 0 {
		return fmt.Errorf("fibery: relation expansion produced unexpected extra commands")
	}
	link := AutoLink{
		HolderType:        holderType,
		FieldName:         rel.Name,
		RelatedType:       rel.targetType,
		Matches:           matches,
		ReverseHolderType: rel.targetType,
		ReverseFieldName:  rel.targetField,
	}
	rule, err := link.buildRule(schema)
	if err != nil {
		return err
	}
	return c.SchemaBatch(ctx, append(pre, link.setMetaCommands(rule)...)...)
}
