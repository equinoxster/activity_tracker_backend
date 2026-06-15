// Package model holds the data structures shared by the HTTP and storage
// layers. JSON tags exactly match the wire contract the Android app speaks.
package model

type Move struct {
	Name           string `json:"name"`
	MovementHeight string `json:"movement_height"`
	MovementGroup  string `json:"movement_group"`
	WeightNote     string `json:"weight_note"`
	IsEnabled      bool   `json:"is_enabled"`
	Laterality     string `json:"laterality"`
}

type WorkoutEntry struct {
	MoveName    string  `json:"move_name"`
	MoveIdx     int     `json:"move_idx"`
	SetNo       int     `json:"set_no"`
	Reps        int     `json:"reps"`
	Weight      float64 `json:"weight"`
	PerformedAt int64   `json:"performed_at"`
	Side        string  `json:"side"`
}

type Workout struct {
	StartedAt       int64          `json:"started_at"`
	EndedAt         int64          `json:"ended_at"`
	DurationSeconds int64          `json:"duration_seconds"`
	Entries         []WorkoutEntry `json:"entries"`
}

type HiitPhase struct {
	PhaseIndex      int     `json:"phase_index"`
	PhaseType       string  `json:"phase_type"`
	RoundIndex      *int    `json:"round_index,omitempty"`
	MoveName        *string `json:"move_name,omitempty"`
	DurationSeconds int     `json:"duration_seconds"`
}

type HiitWorkout struct {
	StartedAt            int64       `json:"started_at"`
	EndedAt              int64       `json:"ended_at"`
	DurationSeconds      int64       `json:"duration_seconds"`
	WarmupSeconds        int         `json:"warmup_seconds"`
	CooldownSeconds      int         `json:"cooldown_seconds"`
	RoundCount           int         `json:"round_count"`
	TotalActivitySeconds int         `json:"total_activity_seconds"`
	TotalRestSeconds     int         `json:"total_rest_seconds"`
	TemplateName         string      `json:"template_name"`
	Phases               []HiitPhase `json:"phases"`
}

type TemplateEntry struct {
	MoveName string  `json:"move_name"`
	MoveIdx  int     `json:"move_idx"`
	SetNo    int     `json:"set_no"`
	Reps     int     `json:"reps"`
	Weight   float64 `json:"weight"`
}

type WorkoutTemplate struct {
	Name      string          `json:"name"`
	CreatedAt int64           `json:"created_at"`
	Entries   []TemplateEntry `json:"entries"`
}

type HiitRound struct {
	RoundIndex      int    `json:"round_index"`
	MoveName        string `json:"move_name"`
	ActivitySeconds int    `json:"activity_seconds"`
	RestSeconds     int    `json:"rest_seconds"`
}

type HiitTemplate struct {
	Name            string      `json:"name"`
	WarmupSeconds   int         `json:"warmup_seconds"`
	CooldownSeconds int         `json:"cooldown_seconds"`
	CreatedAt       int64       `json:"created_at"`
	Rounds          []HiitRound `json:"rounds"`
}

type Dataset struct {
	Moves            []Move            `json:"moves"`
	WorkoutTemplates []WorkoutTemplate `json:"workout_templates"`
	HiitTemplates    []HiitTemplate    `json:"hiit_templates"`
	Workouts         []Workout         `json:"workouts"`
	HiitWorkouts     []HiitWorkout     `json:"hiit_workouts"`
}

// NewEmptyDataset returns a Dataset whose slices are non-nil so it serializes
// JSON arrays ([]) rather than null.
func NewEmptyDataset() Dataset {
	return Dataset{
		Moves:            []Move{},
		WorkoutTemplates: []WorkoutTemplate{},
		HiitTemplates:    []HiitTemplate{},
		Workouts:         []Workout{},
		HiitWorkouts:     []HiitWorkout{},
	}
}
