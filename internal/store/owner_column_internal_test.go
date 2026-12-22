package store

import (
	"slices"
	"testing"
)

// Tables without owner_id: the owner row itself, server-wide state, and tables reached through a parent row that has it.
// A new table needs owner_id or a line here.
var noOwnerColumn = []string{
	"owners", "server_state",
	"agent_routines", "events", "link_previews", "room_routines", "routine_history",
	"ui_data", "ui_layouts", "ui_parts", "ui_screens",
}

func TestEveryTableHasOwnerID(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.db.Query(`SELECT m.name FROM sqlite_master m WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
		AND NOT EXISTS (SELECT 1 FROM pragma_table_info(m.name) WHERE name = 'owner_id') ORDER BY m.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(noOwnerColumn, name) {
			t.Errorf("table %s has no owner_id (add the column, or list it in noOwnerColumn)", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
