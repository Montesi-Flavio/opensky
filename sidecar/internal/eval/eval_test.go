package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestCheck(t *testing.T) {
	task := Task{
		ID: "combo",
		Expect: Expect{
			Counter:       intPtr(2),
			Name:          strPtr("Alice"),
			NotesContains: strPtr("hello"),
			Option:        boolPtr(true),
			Selection:     strPtr("Item 03"),
			FinishReason:  strPtr("done"),
		},
	}
	state := FixtureState{
		Counter:   2,
		Name:      "Alice",
		Notes:     "say hello there",
		Option:    true,
		Selection: "Item 03",
	}
	if err := Check(task, state, "done"); err != nil {
		t.Fatalf("Check() = %v, want nil", err)
	}

	state.Counter = 1
	if err := Check(task, state, "done"); err == nil {
		t.Fatal("expected counter mismatch")
	}
	state.Counter = 2
	if err := Check(task, state, "failed"); err == nil {
		t.Fatal("expected finish reason mismatch")
	}
}

func TestLoadTasksAndState(t *testing.T) {
	dir := t.TempDir()
	taskJSON := `{
		"id":"counter-1",
		"name":"Increment once",
		"instruction":"Click Increment once",
		"expect":{"counter":1,"finish_reason":"done"},
		"max_iterations":10
	}`
	if err := os.WriteFile(filepath.Join(dir, "01-counter.json"), []byte(taskJSON), 0o644); err != nil {
		t.Fatalf("write task: %v", err)
	}
	tasks, err := LoadTasks(dir)
	if err != nil {
		t.Fatalf("LoadTasks(): %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != "counter-1" || tasks[0].Expect.Counter == nil || *tasks[0].Expect.Counter != 1 {
		t.Fatalf("unexpected tasks: %+v", tasks)
	}

	statePath := filepath.Join(dir, "state.json")
	stateJSON := `{"counter":1,"name":"","notes":"","option":false,"selection":"","updated_at":"now"}`
	if err := os.WriteFile(statePath, []byte(stateJSON), 0o644); err != nil {
		t.Fatalf("write state: %v", err)
	}
	state, err := LoadState(statePath)
	if err != nil {
		t.Fatalf("LoadState(): %v", err)
	}
	if state.Counter != 1 {
		t.Fatalf("unexpected state: %+v", state)
	}
}

func TestLoadTasksRejectsTasksThatCheckNothing(t *testing.T) {
	cases := map[string]string{
		"misspelled expectation": `{"instruction":"x","expect":{"counter":1,"notes_contain":"hi"}}`,
		"misspelled expect":      `{"instruction":"x","expct":{"counter":1}}`,
		"empty expect":           `{"instruction":"x","expect":{}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "01.json"), []byte(body), 0o644); err != nil {
				t.Fatalf("write task: %v", err)
			}
			if tasks, err := LoadTasks(dir); err == nil {
				t.Fatalf("LoadTasks() accepted %s: %+v", body, tasks)
			}
		})
	}
}

func TestShippedTasksLoad(t *testing.T) {
	tasks, err := LoadTasks(filepath.Join("..", "..", "..", "tests", "tasks"))
	if err != nil {
		t.Fatalf("LoadTasks(): %v", err)
	}
	if len(tasks) != 10 {
		t.Fatalf("loaded %d tasks, want 10", len(tasks))
	}
}
