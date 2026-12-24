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
	if _, err := s.RoutineOutcome(ag.ID, "r", "t", 1, true); err == nil {
		t.Fatal("an unknown routine must be an error, not silence")
	}
	if err := s.LearnRoutine(ag.ID, "r", "", 1); err != nil {
		t.Fatal(err)
	}
	if alert, err := s.RoutineOutcome(ag.ID, "r", "t", time.Now().Add(48*time.Hour).UnixMilli(), false); err != nil || alert {
		t.Fatalf("success: %v %v", alert, err)
	}
	time.Sleep(2 * time.Millisecond)
	if alert, err := s.RoutineOutcome(ag.ID, "r", "t", time.Now().UnixMilli(), true); err != nil || !alert {
		t.Fatalf("a success dated in the future must not hide the next failure: %v %v", alert, err)
	}

	if _, err := s.db.Exec(`UPDATE agent_routines SET alerted_task = '', outcome_at = ?`, time.Now().Add(48*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if alert, err := s.RoutineOutcome(ag.ID, "r", "t", time.Now().UnixMilli(), true); err != nil || !alert {
		t.Fatalf("a time stored while the server clock was ahead must not hide a failure: %v %v", alert, err)
	}
}

func TestReleaseRoutineAlertOnlyByItsTask(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ag, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LearnRoutine(ag.ID, "r", "", 1); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		task    string
		failed  bool
		release string
		alert   bool
	}{
		{"t1", true, "", true},
		{"t2", false, "", false},
		{"t3", true, "t1", true}, // a late release of the alert before the success
		{"t4", true, "t3", false},
		{"t5", true, "", true},
	} {
		alert, err := s.RoutineOutcome(ag.ID, "r", c.task, int64(i+1), c.failed)
		if err != nil || alert != c.alert {
			t.Fatalf("%s: %v %v", c.task, alert, err)
		}
		if err := s.ReleaseRoutineAlert(ag.ID, "r", c.release); err != nil {
			t.Fatal(err)
		}
	}
}
