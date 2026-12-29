package typed_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/skarm/ytr/typed"
)

func TestWorkflowNameRepresentations(t *testing.T) {
	var action typed.WorkflowStepsItemActionsItem
	if err := json.Unmarshal([]byte(`{"id":"go","name":{"ru":"Начать","en":"Start"}}`), &action); err != nil {
		t.Fatal(err)
	}
	if action.Name != "" || action.NameTranslations == nil || (*action.NameTranslations)["ru"] != "Начать" || action.ID != "go" {
		t.Fatal(action)
	}
	previous := action
	if err := json.Unmarshal([]byte(`{"id":"bad","name":{"ru":42}}`), &action); err == nil || action != previous {
		t.Fatalf("invalid translation changed action: %+v, %v", action, err)
	}
	action.Name = "Start"
	if _, err := json.Marshal(action); err == nil {
		t.Fatal("conflicting names accepted")
	}
	if err := json.Unmarshal([]byte(`{"name":"Begin"}`), &action); err != nil || action.Name != "Begin" || action.NameTranslations != nil {
		t.Fatalf("legacy name: %+v, %v", action, err)
	}
}

func TestAlternateWireRoundTrips(t *testing.T) {
	for _, input := range []string{
		`{"initialAction":{"name":{"ru":"Начать"}},"steps":[{"actions":[{"name":{},"shortId":5}]}]}`,
		`{"initialAction":{"name":"Begin"}}`,
	} {
		checkAlternate(t, input, new(typed.Workflow))
	}
	for _, input := range []string{
		`{"type":"CommentAuthor","user":"login"}`,
		`{"type":"CommentAuthor","user":{"trackerUid":123}}`,
		`{"type":"CommentAuthorNot","user":9007199254740993}`,
		`{"type":"CommentAuthorNot","user":null}`,
		`{"type":"CommentAuthor"}`,
		`{"type":"CommentAuthorInGroups","groups":[1,{"url":"group"}]}`,
		`{"type":"CommentAuthorContainsAll","authors":["login",{"cloudUid":"abc"}]}`,
	} {
		checkAlternate(t, input, new(typed.TriggerCondition))
	}
}

func checkAlternate(t *testing.T, input string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(input), dst); err != nil {
		t.Fatalf("%s: %v", input, err)
	}
	encoded, err := json.Marshal(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodeRequestJSON(t, encoded), decodeRequestJSON(t, []byte(input))) {
		t.Fatalf("round trip: %s -> %s", input, encoded)
	}
}
