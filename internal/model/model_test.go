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

const sampleDatasetV2 = `{
  "moves": [
    {"name":"Push Up","movement_height":"UPPER","movement_group":"PUSH","weight_note":"BW",
     "is_enabled":true,"laterality":"UNILATERAL","tracking_mode":"TIME","updated_at":1720000000001}
  ],
  "workout_templates": [
    {"name":"A Day","created_at":1717000000000,"updated_at":1720000000002,
     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":0.0,"duration_seconds":45}]}
  ],
  "hiit_templates": [],
  "workouts": [
    {"started_at":1717000000000,"ended_at":1717000300000,"duration_seconds":300,"updated_at":1720000000003,
     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":20.5,
                 "performed_at":1717000050000,"side":"LEFT","duration_seconds":30}]}
  ],
  "hiit_workouts": [],
  "regime_templates": [
    {"name":"Spring block","total_loops":4,"loop_gap_days":2,"created_at":1,"updated_at":1720000000004,
     "slots":[{"slot_index":0,"kind":"STRENGTH","template_name":"A Day","gap_days":1}]}
  ],
  "active_regime": {"name":"Spring block","status":"ACTIVE","updated_at":1720000000005,
                    "slots":[],"log":[]},
  "tombstones": [
    {"entity":"workout","key":"1716000000000","deleted_at":1720000000006}
  ]
}`

func TestDatasetV2RoundTrip(t *testing.T) {
	var ds Dataset
	if err := json.Unmarshal([]byte(sampleDatasetV2), &ds); err != nil {
		t.Fatalf("unmarshal v2: %v", err)
	}
	if ds.Moves[0].TrackingMode != "TIME" || ds.Moves[0].UpdatedAt != 1720000000001 {
		t.Fatalf("move v2 fields lost: %+v", ds.Moves[0])
	}
	if ds.WorkoutTemplates[0].UpdatedAt != 1720000000002 || ds.WorkoutTemplates[0].Entries[0].DurationSeconds != 45 {
		t.Fatalf("template v2 fields lost: %+v", ds.WorkoutTemplates[0])
	}
	if ds.Workouts[0].UpdatedAt != 1720000000003 || ds.Workouts[0].Entries[0].DurationSeconds != 30 {
		t.Fatalf("workout v2 fields lost: %+v", ds.Workouts[0])
	}
	if len(ds.RegimeTemplates) != 1 {
		t.Fatalf("regime templates lost")
	}
	name, up := ds.RegimeTemplates[0].Meta()
	if name != "Spring block" || up != 1720000000004 {
		t.Fatalf("regime meta wrong: %q %d", name, up)
	}
	if ds.ActiveRegime == nil {
		t.Fatalf("active regime lost")
	}
	if _, up := ds.ActiveRegime.Meta(); up != 1720000000005 {
		t.Fatalf("active regime meta wrong")
	}
	if len(ds.Tombstones) != 1 || ds.Tombstones[0].Entity != "workout" ||
		ds.Tombstones[0].Key != "1716000000000" || ds.Tombstones[0].DeletedAt != 1720000000006 {
		t.Fatalf("tombstones wrong: %+v", ds.Tombstones)
	}

	out, err := json.Marshal(ds)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// The regime documents must survive semantically: re-parse and compare.
	var again Dataset
	if err := json.Unmarshal(out, &again); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	n2, u2 := again.RegimeTemplates[0].Meta()
	if n2 != "Spring block" || u2 != 1720000000004 {
		t.Fatalf("regime doc did not round-trip")
	}
	if !strings.Contains(string(out), `"total_loops":4`) {
		t.Fatalf("opaque regime fields dropped on marshal: %s", out)
	}
}

func TestDatasetV1PayloadStillParses(t *testing.T) {
	// The pre-v2 document: no updated_at, no tracking_mode, no regime sections.
	var ds Dataset
	if err := json.Unmarshal([]byte(sampleDataset), &ds); err != nil {
		t.Fatalf("v1 dataset must still parse: %v", err)
	}
	if ds.Moves[0].UpdatedAt != 0 || ds.Moves[0].TrackingMode != "" {
		t.Fatalf("v1 defaults wrong: %+v", ds.Moves[0])
	}
	if ds.ActiveRegime != nil || len(ds.Tombstones) != 0 {
		t.Fatalf("v1 defaults for new sections wrong")
	}
}

func TestEmptyDatasetSerializesNewSectionsAsArraysAndNull(t *testing.T) {
	out, err := json.Marshal(NewEmptyDataset())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(out)
	for _, want := range []string{`"regime_templates":[]`, `"tombstones":[]`, `"active_regime":null`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
}
