package fibery

import (
	"context"
	"fmt"
)

// AutomationKind selects the endpoint family: Buttons (manual) or Rules
// (triggered). It maps to the URL subpath.
type AutomationKind string

const (
	Buttons AutomationKind = "buttons"
	Rules   AutomationKind = "auto-rules"
)

// ArgType distinguishes a literal argument value from a Fibery formula.
type ArgType string

const (
	ArgValue   ArgType = "value"
	ArgFormula ArgType = "formula"
)

// Arg is an automation action/trigger argument, wire-shaped as
// {"type":"value","value":X} or {"type":"formula","value":{expression,params}}.
type Arg struct {
	Type  ArgType `json:"type"`
	Value any     `json:"value"`
}

// Args maps an action's argument ids to their values.
type Args = map[string]Arg

// ValueArg builds a literal-value argument. For entity references pass
// []map[string]any{{"fibery/id": id}} as v.
func ValueArg(v any) Arg { return Arg{Type: ArgValue, Value: v} }

// Formula is the value payload of a formula argument.
type Formula struct {
	Expression any            `json:"expression"`
	Params     map[string]any `json:"params,omitempty"`
}

// FormulaArg builds a formula argument from a Fibery query-DSL expression.
func FormulaArg(expression any, params map[string]any) Arg {
	return Arg{Type: ArgFormula, Value: Formula{Expression: expression, Params: params}}
}

// Action is one action in an automation. On create only Action+Args are sent;
// the server assigns ID and fills Meta/OwnerID/App on the response.
type Action struct {
	Action string         `json:"action"`
	Args   map[string]Arg `json:"args,omitempty"`

	// Response-only.
	ID      string `json:"id,omitempty"`
	Meta    any    `json:"meta,omitempty"`
	OwnerID string `json:"ownerId,omitempty"`
	App     string `json:"app,omitempty"`
}

// Trigger is one trigger of a Rule (Buttons have none). On create only
// Trigger+Args are sent; the server assigns ID/App on the response.
type Trigger struct {
	Trigger string         `json:"trigger"`
	Args    map[string]any `json:"args,omitempty"`

	// Response-only.
	ID  string `json:"id,omitempty"`
	App string `json:"app,omitempty"`
}

// Automation is a Button or Rule. Create requests serialize to
// {enabled, name, actions[, triggers]}; response-only fields carry omitempty so
// a freshly-built value marshals to the minimal create body.
type Automation struct {
	Name     string    `json:"name"`
	Enabled  bool      `json:"enabled"`
	Actions  []Action  `json:"actions"`
	Triggers []Trigger `json:"triggers,omitempty"`

	// Response-only. Color, Icon, and Rank are preserved so a fetch → modify →
	// UpdateAutomation round-trip does not drop them.
	ID          string `json:"id,omitempty"`
	Type        string `json:"type,omitempty"` // "BUTTON" | "AUTO"
	TypeID      string `json:"typeId,omitempty"`
	AccountName string `json:"accountName,omitempty"`
	OwnerID     string `json:"ownerId,omitempty"`
	Created     string `json:"created,omitempty"`
	Color       any    `json:"color,omitempty"`
	Icon        any    `json:"icon,omitempty"`
	Rank        int    `json:"rank,omitempty"`
}

// AppActionID builds the action identifier that invokes an integration's own
// external action from an automation: "{appId}-$-app-$-{actionName}".
func AppActionID(appID, actionName string) string {
	return fmt.Sprintf("%s-$-app-$-%s", appID, actionName)
}

// UpdatedTrigger builds an "updated" Rule trigger firing when any of the given
// field ids change.
func UpdatedTrigger(fieldIDs ...string) Trigger {
	return Trigger{Trigger: "updated", Args: map[string]any{"updatedField": fieldIDs}}
}

// CreatedTrigger builds a "created" Rule trigger (fires when an entity is
// created). Attach a condition with WithFilter.
func CreatedTrigger() Trigger { return Trigger{Trigger: "created"} }

// DeletedTrigger builds a "deleted" Rule trigger (fires when an entity is
// deleted).
func DeletedTrigger() Trigger { return Trigger{Trigger: "deleted"} }

// WithFilter attaches a raw filter (a {"filterExpression":..., "params":...}
// object in Fibery's query DSL) to a trigger, returning the modified trigger.
// The DSL is passed through untyped — build it as nested []any/map[string]any.
func (t Trigger) WithFilter(filter map[string]any) Trigger {
	if t.Args == nil {
		t.Args = map[string]any{}
	}
	t.Args["filter"] = filter
	return t
}

// ScriptActionID builds the action identifier for a Script action on a database
// (type): "script-{typeID}". typeID is the id of the database the automation is
// attached to (the same id passed to CreateRule / CreateButton).
func ScriptActionID(typeID string) string { return "script-" + typeID }

// ScriptAction builds a Script automation action that runs the given source. Use
// it in CreateRule/CreateButton Actions, e.g.
// ScriptAction(typeID, "const fibery = context.getService('fibery'); ...").
func ScriptAction(typeID, code string) Action {
	return Action{Action: ScriptActionID(typeID), Args: Args{"script": ValueArg(code)}}
}

// Script returns the action's script source and true if it carries one (a Script
// action's args.script value).
func (a Action) Script() (string, bool) {
	arg, ok := a.Args["script"]
	if !ok {
		return "", false
	}
	s, ok := arg.Value.(string)
	return s, ok
}

// SetScript sets or replaces the action's script source. Use it in a
// fetch → edit → UpdateAutomation flow to change an existing Script action.
func (a *Action) SetScript(code string) {
	if a.Args == nil {
		a.Args = Args{}
	}
	a.Args["script"] = ValueArg(code)
}

func forTypePath(kind AutomationKind, typeID string) string {
	return fmt.Sprintf("/api/automations/%s/for-type/%s", kind, typeID)
}

func byIDPath(kind AutomationKind, id string) string {
	return fmt.Sprintf("/api/automations/%s/%s", kind, id)
}

// ListAutomations returns the automations of a kind defined on a DB (type).
func (c *Client) ListAutomations(ctx context.Context, kind AutomationKind, typeID string) ([]Automation, error) {
	var out []Automation
	if err := c.do(ctx, "GET", forTypePath(kind, typeID), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateButton creates a Button on a DB (type). a needs Name and Actions;
// Triggers are ignored (Buttons have none).
func (c *Client) CreateButton(ctx context.Context, typeID string, a Automation) (*Automation, error) {
	a.Triggers = nil
	return c.create(ctx, Buttons, typeID, a)
}

// CreateRule creates a Rule (auto-rule) on a DB (type). a needs Name, Triggers,
// and Actions.
func (c *Client) CreateRule(ctx context.Context, typeID string, a Automation) (*Automation, error) {
	return c.create(ctx, Rules, typeID, a)
}

func (c *Client) create(ctx context.Context, kind AutomationKind, typeID string, a Automation) (*Automation, error) {
	// Send only the create fields; strip any response-only values a caller may
	// have carried over.
	body := Automation{Name: a.Name, Enabled: a.Enabled, Actions: a.Actions, Triggers: a.Triggers}
	var out Automation
	if err := c.do(ctx, "POST", forTypePath(kind, typeID), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateAutomation replaces an existing automation in full (PUT to its id).
func (c *Client) UpdateAutomation(ctx context.Context, kind AutomationKind, a Automation) (*Automation, error) {
	if a.ID == "" {
		return nil, fmt.Errorf("fibery: UpdateAutomation requires Automation.ID")
	}
	var out Automation
	if err := c.do(ctx, "PUT", byIDPath(kind, a.ID), a, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetEnabled enables or disables an automation.
func (c *Client) SetEnabled(ctx context.Context, kind AutomationKind, id string, enabled bool) error {
	return c.do(ctx, "PUT", byIDPath(kind, id), map[string]any{"enabled": enabled}, nil)
}

// DeleteAutomation deletes an automation by id. The server returns the deleted
// automation object, which this method discards.
//
// Confirmed for Buttons via captured traffic
// (DELETE /api/automations/buttons/{id}); Rules use the same endpoint family
// (auto-rules) by symmetry.
func (c *Client) DeleteAutomation(ctx context.Context, kind AutomationKind, id string) error {
	if id == "" {
		return fmt.Errorf("fibery: DeleteAutomation requires an id")
	}
	return c.do(ctx, "DELETE", byIDPath(kind, id), nil, nil)
}
