package store

import (
	"testing"
	"time"
)

func TestRoutineOutcomeIgnoresAClockAhead(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ag, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RoutineOutcome(ag.ID, "r", 1, true); err == nil {
		t.Fatal("an unknown routine must be an error, not silence")
	}
	if err := s.LearnRoutine(ag.ID, "r", "", 1); err != nil {
		t.Fatal(err)
	}
	if turned, err := s.RoutineOutcome(ag.ID, "r", time.Now().Add(48*time.Hour).UnixMilli(), false); err != nil || turned {
		t.Fatalf("success: %v %v", turned, err)
	}
	time.Sleep(2 * time.Millisecond)
	if turned, err := s.RoutineOutcome(ag.ID, "r", time.Now().UnixMilli(), true); err != nil || !turned {
		t.Fatalf("a success dated in the future must not hide the next failure: %v %v", turned, err)
	}
}
