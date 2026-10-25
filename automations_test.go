package fibery

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func asMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal to map: %v", err)
	}
	return m
}

// The create-request fixtures are the exact bodies Fibery accepted. Decoding
// them into Automation and re-encoding must reproduce the same JSON shape,
// proving our create model neither drops nor adds fields.
func TestCreateRequestRoundTrip(t *testing.T) {
	for _, name := range []string{"button_create_request.json", "rule_create_request.json"} {
		t.Run(name, func(t *testing.T) {
			orig := readFixture(t, name)

			var a Automation
			if err := json.Unmarshal(orig, &a); err != nil {
				t.Fatalf("unmarshal into Automation: %v", err)
			}
			got, err := json.Marshal(a)
			if err != nil {
				t.Fatalf("marshal Automation: %v", err)
			}

			if !reflect.DeepEqual(asMap(t, orig), asMap(t, got)) {
				t.Errorf("round-trip mismatch\n orig: %s\n  got: %s", orig, got)
			}
		})
	}
}

func TestButtonResponseDecode(t *testing.T) {
	var a Automation
	if err := json.Unmarshal(readFixture(t, "button_create_response.json"), &a); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if a.ID == "" || a.Type != "BUTTON" || a.Name != "Button 1" || !a.Enabled {
		t.Fatalf("unexpected header fields: %+v", a)
	}
	if a.TypeID == "" {
		t.Errorf("missing typeId")
	}
	if len(a.Triggers) != 0 {
		t.Errorf("buttons have no triggers, got %d", len(a.Triggers))
	}
	if len(a.Actions) != 1 {
		t.Fatalf("want 1 action, got %d", len(a.Actions))
	}
	act := a.Actions[0]
	if act.ID == "" || act.Action != "APPID-$-app-$-save_flower" {
		t.Errorf("unexpected action: %+v", act)
	}
	if got := act.Args["id"]; got.Type != ArgValue || got.Value != "123" {
		t.Errorf("action arg id = %+v", got)
	}
}

func TestRuleResponseDecode(t *testing.T) {
	var a Automation
	if err := json.Unmarshal(readFixture(t, "rule_create_response.json"), &a); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if a.ID == "" || a.Type != "AUTO" || !a.Enabled {
		t.Fatalf("unexpected header fields: %+v", a)
	}
	if len(a.Triggers) != 1 || a.Triggers[0].Trigger != "updated" || a.Triggers[0].ID == "" {
		t.Fatalf("unexpected triggers: %+v", a.Triggers)
	}
	if len(a.Actions) != 1 || a.Actions[0].Action != "fibery-notify-users-TYPEID" {
		t.Fatalf("unexpected actions: %+v", a.Actions)
	}
	// notify_author is a boolean literal value — ensure bool args survive.
	if got := a.Actions[0].Args["notify_author"]; got.Type != ArgValue || got.Value != true {
		t.Errorf("notify_author arg = %+v", got)
	}
}

func TestArgConstructors(t *testing.T) {
	v := ValueArg("x")
	if v.Type != ArgValue || v.Value != "x" {
		t.Errorf("ValueArg = %+v", v)
	}
	f := FormulaArg([]any{"q/first"}, map[string]any{"p": 1})
	if f.Type != ArgFormula {
		t.Fatalf("FormulaArg type = %v", f.Type)
	}
	if _, ok := f.Value.(Formula); !ok {
		t.Errorf("FormulaArg value is not Formula: %T", f.Value)
	}
}

func TestCreateRuleEndpoint(t *testing.T) {
	var method, path string
	var reqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		reqBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write(readFixture(t, "rule_create_response.json"))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))

	typeID := "019fb960-f6e3-7262-8433-114b15bfd66a"
	got, err := c.CreateRule(context.Background(), typeID, Automation{
		Name:     "Automation Rule",
		Enabled:  true,
		Triggers: []Trigger{UpdatedTrigger("f1")},
		Actions:  []Action{{Action: "fibery-notify-users-" + typeID, Args: Args{"subject": ValueArg("banana")}}},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}
	if method != "POST" || path != "/api/automations/auto-rules/for-type/"+typeID {
		t.Errorf("request = %s %s", method, path)
	}
	// Response-only fields the caller passed must not leak into the create body.
	var sent map[string]any
	_ = json.Unmarshal(reqBody, &sent)
	if _, ok := sent["id"]; ok {
		t.Errorf("create body should not contain id: %s", reqBody)
	}
	if got.Type != "AUTO" {
		t.Errorf("decoded type = %q", got.Type)
	}
}

func TestButtonDeleteResponseDecode(t *testing.T) {
	var a Automation
	if err := json.Unmarshal(readFixture(t, "button_delete_response.json"), &a); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if a.ID != "6a6e50e4f8da9cf23df2c131" || a.Type != "BUTTON" || a.Rank != 0 {
		t.Errorf("header fields wrong: %+v", a)
	}
	// color/icon are null in the capture; ensure they decode without error and
	// re-marshal is still valid.
	if _, err := json.Marshal(a); err != nil {
		t.Errorf("re-marshal: %v", err)
	}
}

func TestListDeleteAndEnableEndpoints(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		if r.Method == "GET" {
			_, _ = w.Write([]byte("[" + string(readFixture(t, "button_create_response.json")) + "]"))
			return
		}
		_, _ = w.Write(readFixture(t, "button_delete_response.json"))
	}))
	defer srv.Close()
	c := New("x", "secret", WithBaseURL(srv.URL))
	ctx := context.Background()

	list, err := c.ListAutomations(ctx, Buttons, "T1")
	if err != nil {
		t.Fatalf("ListAutomations: %v", err)
	}
	if path != "/api/automations/buttons/for-type/T1" || len(list) != 1 {
		t.Errorf("list req=%s len=%d", path, len(list))
	}

	if err := c.SetEnabled(ctx, Rules, "R1", false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if method != "PUT" || path != "/api/automations/auto-rules/R1" {
		t.Errorf("setEnabled req = %s %s", method, path)
	}

	if err := c.DeleteAutomation(ctx, Buttons, "B1"); err != nil {
		t.Fatalf("DeleteAutomation: %v", err)
	}
	if method != "DELETE" || path != "/api/automations/buttons/B1" {
		t.Errorf("delete req = %s %s", method, path)
	}
}

func TestScriptRuleDecodeAndRoundTrip(t *testing.T) {
	orig := readFixture(t, "script_rule_update_request.json")
	var a Automation
	if err := json.Unmarshal(orig, &a); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// Trigger: created + filter carried in Args.
	if len(a.Triggers) != 1 || a.Triggers[0].Trigger != "created" {
		t.Fatalf("triggers = %+v", a.Triggers)
	}
	if _, ok := a.Triggers[0].Args["filter"]; !ok {
		t.Errorf("trigger filter not preserved: %+v", a.Triggers[0].Args)
	}
	// Script action.
	if len(a.Actions) != 1 {
		t.Fatalf("actions = %d", len(a.Actions))
	}
	act := a.Actions[0]
	if act.Action != "script-019f5393-d3c5-713f-9e89-792711114f45" {
		t.Errorf("action id = %q", act.Action)
	}
	code, ok := act.Script()
	if !ok || !strings.Contains(code, "context.getService('fibery')") {
		t.Errorf("Script() = %q, %v", code, ok)
	}
	// Response-only fields survive for the fetch→edit→PUT flow.
	if act.ID == "" || act.OwnerID == "" || act.App != "fibery" || act.Meta == nil {
		t.Errorf("response-only fields lost: %+v", act)
	}

	// Editing the script and re-marshaling keeps the new value under args.script.
	a.Actions[0].SetScript("// new\n")
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var round Automation
	if err := json.Unmarshal(b, &round); err != nil {
		t.Fatalf("re-decode: %v", err)
	}
	if got, _ := round.Actions[0].Script(); got != "// new\n" {
		t.Errorf("edited script not preserved: %q", got)
	}
	// meta/id still present after round-trip.
	if round.Actions[0].ID != act.ID || round.Actions[0].Meta == nil {
		t.Errorf("meta/id dropped on round-trip: %+v", round.Actions[0])
	}
}

func TestScriptAndTriggerHelpers(t *testing.T) {
	typeID := "019f5393-d3c5-713f-9e89-792711114f45"
	if got := ScriptActionID(typeID); got != "script-"+typeID {
		t.Errorf("ScriptActionID = %q", got)
	}
	act := ScriptAction(typeID, "code()")
	if act.Action != "script-"+typeID {
		t.Errorf("ScriptAction.Action = %q", act.Action)
	}
	if code, ok := act.Script(); !ok || code != "code()" {
		t.Errorf("Script() = %q, %v", code, ok)
	}
	if act.Args["script"].Type != ArgValue {
		t.Errorf("script arg type = %v", act.Args["script"].Type)
	}

	if CreatedTrigger().Trigger != "created" || DeletedTrigger().Trigger != "deleted" {
		t.Error("created/deleted trigger names wrong")
	}
	tr := CreatedTrigger().WithFilter(map[string]any{"filterExpression": []any{"and"}, "params": map[string]any{}})
	if _, ok := tr.Args["filter"]; !ok {
		t.Errorf("WithFilter did not attach filter: %+v", tr.Args)
	}
}

func TestHelpers(t *testing.T) {
	if got := AppActionID("APPID", "save_flower"); got != "APPID-$-app-$-save_flower" {
		t.Errorf("AppActionID = %q", got)
	}
	tr := UpdatedTrigger("F1", "F2")
	if tr.Trigger != "updated" {
		t.Errorf("trigger = %q", tr.Trigger)
	}
	if got, ok := tr.Args["updatedField"].([]string); !ok || len(got) != 2 {
		t.Errorf("updatedField = %#v", tr.Args["updatedField"])
	}
	if p := forTypePath(Buttons, "T"); p != "/api/automations/buttons/for-type/T" {
		t.Errorf("forTypePath = %q", p)
	}
	if p := byIDPath(Rules, "R"); p != "/api/automations/auto-rules/R" {
		t.Errorf("byIDPath = %q", p)
	}
}
