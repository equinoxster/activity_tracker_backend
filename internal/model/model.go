// Package model holds the data structures shared by the HTTP and storage
// layers. JSON tags exactly match the wire contract the Android app speaks.
package model

import "encoding/json"

type Move struct {
	UUID           string  `json:"uuid,omitempty"`
	Name           string  `json:"name"`
	MovementHeight string  `json:"movement_height"`
	MovementGroup  string  `json:"movement_group"`
	WeightNote     string  `json:"weight_note"`
	YouTubeURL     *string `json:"youtube_url,omitempty"`
	IsEnabled      bool    `json:"is_enabled"`
	Laterality     string  `json:"laterality"`
	TrackingMode   string  `json:"tracking_mode"`
	UpdatedAt      int64   `json:"updated_at"`
}

type WorkoutEntry struct {
	MoveName        string  `json:"move_name"`
	MoveIdx         int     `json:"move_idx"`
	SetNo           int     `json:"set_no"`
	Reps            int     `json:"reps"`
	Weight          float64 `json:"weight"`
	PerformedAt     int64   `json:"performed_at"`
	Side            string  `json:"side"`
	DurationSeconds int     `json:"duration_seconds"`
	IsSkipped       bool    `json:"is_skipped"`
}

type Workout struct {
	StartedAt       int64          `json:"started_at"`
	EndedAt         int64          `json:"ended_at"`
	DurationSeconds int64          `json:"duration_seconds"`
	AvgHeartRateBpm *int           `json:"avg_heart_rate_bpm,omitempty"`
	MaxHeartRateBpm *int           `json:"max_heart_rate_bpm,omitempty"`
	Entries         []WorkoutEntry `json:"entries"`
	UpdatedAt       int64          `json:"updated_at"`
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
	AvgHeartRateBpm      *int        `json:"avg_heart_rate_bpm,omitempty"`
	MaxHeartRateBpm      *int        `json:"max_heart_rate_bpm,omitempty"`
	TemplateName         string      `json:"template_name"`
	Phases               []HiitPhase `json:"phases"`
	UpdatedAt            int64       `json:"updated_at"`
}

type TemplateEntry struct {
	MoveName        string  `json:"move_name"`
	MoveIdx         int     `json:"move_idx"`
	SetNo           int     `json:"set_no"`
	Reps            int     `json:"reps"`
	Weight          float64 `json:"weight"`
	DurationSeconds int     `json:"duration_seconds"`
}

type WorkoutTemplate struct {
	Name      string          `json:"name"`
	CreatedAt int64           `json:"created_at"`
	Entries   []TemplateEntry `json:"entries"`
	UpdatedAt int64           `json:"updated_at"`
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
	UpdatedAt       int64       `json:"updated_at"`
}

// Tombstone records a deletion so it propagates to every device. Entity/key
// pairs follow the contract: name-keyed entities use lowercased+trimmed names,
// workouts use the decimal started_at, the active regime uses "active".
type Tombstone struct {
	Entity    string `json:"entity"`
	Key       string `json:"key"`
	DeletedAt int64  `json:"deleted_at"`
}

// RegimeDocument is an opaque client-owned JSON document. The server stores it
// verbatim and extracts only the LWW metadata, so the app can evolve regime
// internals without a server release.
type RegimeDocument struct {
	Raw json.RawMessage
}

func (d *RegimeDocument) UnmarshalJSON(b []byte) error {
	d.Raw = append(d.Raw[:0], b...)
	return nil
}

func (d RegimeDocument) MarshalJSON() ([]byte, error) {
	if len(d.Raw) == 0 {
		return []byte("null"), nil
	}
	return d.Raw, nil
}

// Meta extracts the LWW key and timestamp from the document.
func (d RegimeDocument) Meta() (name string, updatedAt int64) {
	var m struct {
		Name      string `json:"name"`
		UpdatedAt int64  `json:"updated_at"`
	}
	_ = json.Unmarshal(d.Raw, &m)
	return m.Name, m.UpdatedAt
}

// RunWorkout is one finished GPS-tracked run/walk, route included (jsonb passthrough).
type RunWorkout struct {
	StartedAt       int64           `json:"started_at"`
	EndedAt         int64           `json:"ended_at"`
	ActivityType    string          `json:"activity_type"`
	RouteTag        string          `json:"route_tag"`
	DistanceM       float64         `json:"distance_m"`
	DurationS       int64           `json:"duration_s"`
	AvgPaceSPerKm   *float64        `json:"avg_pace_s_per_km"`
	MaxSpeedMps     float64         `json:"max_speed_mps"`
	AvgHeartRateBpm *int            `json:"avg_heart_rate_bpm,omitempty"`
	MaxHeartRateBpm *int            `json:"max_heart_rate_bpm,omitempty"`
	Splits          json.RawMessage `json:"splits"`
	Points          json.RawMessage `json:"points"`
	UpdatedAt       int64           `json:"updated_at"`
}

// BodyWeight is one body-weight log entry: grams, keyed by ISO date (one per day).
type BodyWeight struct {
	Date      string `json:"date"`
	Grams     int64  `json:"grams"`
	UpdatedAt int64  `json:"updated_at"`
}

// RunRecord is the best time over a canonical distance (km), owned per user.
type RunRecord struct {
	DistanceKm   int   `json:"distance_km"`
	Seconds      int   `json:"seconds"`
	RunStartedAt int64 `json:"run_started_at"`
	UpdatedAt    int64 `json:"updated_at"`
}

// BodyGirth is one circumference reading in millimetres, keyed by (date, kind).
// Kind: "waist" | "chest".
type BodyGirth struct {
	Date      string `json:"date"`
	Kind      string `json:"kind"`
	Mm        int    `json:"mm"`
	UpdatedAt int64  `json:"updated_at"`
}

// Profile is the single-value user profile (currently just height in cm; nil = not set).
type Profile struct {
	HeightCm  *int  `json:"height_cm"`
	UpdatedAt int64 `json:"updated_at"`
}

// BloodPressure is one reading, keyed by (date, slot). Slot: "morning" | "evening".
type BloodPressure struct {
	Date      string `json:"date"`
	Slot      string `json:"slot"`
	Systolic  int    `json:"systolic"`
	Diastolic int    `json:"diastolic"`
	Pulse     *int   `json:"pulse"`
	UpdatedAt int64  `json:"updated_at"`
}

type Dataset struct {
	Moves            []Move            `json:"moves"`
	WorkoutTemplates []WorkoutTemplate `json:"workout_templates"`
	HiitTemplates    []HiitTemplate    `json:"hiit_templates"`
	Workouts         []Workout         `json:"workouts"`
	HiitWorkouts     []HiitWorkout     `json:"hiit_workouts"`
	RunWorkouts      []RunWorkout      `json:"run_workouts"`
	BodyWeights      []BodyWeight      `json:"body_weights"`
	Profile          *Profile          `json:"profile,omitempty"`
	BloodPressures   []BloodPressure   `json:"blood_pressures"`
	BodyGirths       []BodyGirth       `json:"body_girths"`
	RunRecords       []RunRecord       `json:"run_records"`
	RegimeTemplates  []RegimeDocument  `json:"regime_templates"`
	ActiveRegime     *RegimeDocument   `json:"active_regime"`
	Tombstones       []Tombstone       `json:"tombstones"`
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
		RunWorkouts:      []RunWorkout{},
		BodyWeights:      []BodyWeight{},
		BloodPressures:   []BloodPressure{},
		BodyGirths:       []BodyGirth{},
		RunRecords:       []RunRecord{},
		RegimeTemplates:  []RegimeDocument{},
		Tombstones:       []Tombstone{},
	}
}
