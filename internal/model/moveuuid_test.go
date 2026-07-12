package model

import "testing"

// Pinned cross-language vector: Kotlin, SQL (0013), and the webapp must agree.
func TestMoveUUIDFromName_PinnedVector(t *testing.T) {
	got := MoveUUIDFromName("Barbell squat")
	want := "9d59e1dc-1e4a-3090-8a56-42ef279b760d"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	if MoveUUIDFromName("  BARBELL SQUAT  ") != want {
		t.Fatal("normalization must trim + lowercase")
	}
}
