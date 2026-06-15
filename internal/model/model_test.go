package model

import (
	"encoding/json"
	"strings"
	"testing"
)

const sampleDataset = `{
  "moves": [
    {"name":"Push Up","movement_height":"UPPER","movement_group":"PUSH","weight_note":"Bodyweight","is_enabled":true,"laterality":"UNILATERAL"}
  ],
  "workout_templates": [
    {"name":"A Day","created_at":1717000000000,
     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":0.0}]}
  ],
  "hiit_templates": [
    {"name":"Morning HIIT","warmup_seconds":30,"cooldown_seconds":60,"created_at":1717000000000,
     "rounds":[{"round_index":1,"move_name":"Push Up","activity_seconds":30,"rest_seconds":15}]}
  ],
  "workouts": [
    {"started_at":1717000000000,"ended_at":1717000300000,"duration_seconds":300,
     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":20.5,"performed_at":1717000050000,"side":"LEFT"}]}
  ],
  "hiit_workouts": [
    {"started_at":1717001000000,"ended_at":1717001300000,"duration_seconds":300,
     "warmup_seconds":30,"cooldown_seconds":60,"round_count":1,
     "total_activity_seconds":30,"total_rest_seconds":15,"template_name":"Morning HIIT",
     "phases":[
       {"phase_index":1,"phase_type":"WARMUP","duration_seconds":30},
       {"phase_index":2,"phase_type":"WORK","round_index":1,"move_name":"Push Up","duration_seconds":30}
     ]}
  ]
}`

func TestDataset_RoundTrip(t *testing.T) {
	var ds Dataset
	if err := json.Unmarshal([]byte(sampleDataset), &ds); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(ds.Moves) != 1 || ds.Moves[0].Name != "Push Up" || !ds.Moves[0].IsEnabled {
		t.Fatalf("moves not parsed: %+v", ds.Moves)
	}
	if got := ds.Workouts[0].Entries[0].Weight; got != 20.5 {
		t.Errorf("weight = %v, want 20.5", got)
	}
	if got := ds.Moves[0].Laterality; got != "UNILATERAL" {
		t.Errorf("laterality = %q, want UNILATERAL", got)
	}
	if got := ds.Workouts[0].Entries[0].Side; got != "LEFT" {
		t.Errorf("side = %q, want LEFT", got)
	}
	if ds.HiitWorkouts[0].Phases[0].RoundIndex != nil {
		t.Error("warmup phase round_index should be nil")
	}
	if ds.HiitWorkouts[0].Phases[1].MoveName == nil || *ds.HiitWorkouts[0].Phases[1].MoveName != "Push Up" {
		t.Error("work phase move_name should be Push Up")
	}

	out, err := json.Marshal(ds)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(out)
	if strings.Contains(s, `"type"`) {
		t.Error("dataset workouts must not serialize a type field")
	}
	// Null phase fields must be omitted, not emitted as null.
	if strings.Contains(s, `"round_index":null`) || strings.Contains(s, `"move_name":null`) {
		t.Error("null phase fields must be omitted")
	}
}

func TestEmptyDataset_SerializesArraysNotNull(t *testing.T) {
	out, _ := json.Marshal(NewEmptyDataset())
	s := string(out)
	for _, key := range []string{`"moves":[]`, `"workouts":[]`, `"hiit_workouts":[]`, `"workout_templates":[]`, `"hiit_templates":[]`} {
		if !strings.Contains(s, key) {
			t.Errorf("expected %s in %s", key, s)
		}
	}
}
