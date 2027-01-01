// Package testkit prepares databases for tests. The program itself never uses it.
package testkit

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

// Postgres creates an empty PostgreSQL database for one test, on the server in
// CAIRN_TEST_POSTGRES. Without it, the test is skipped.
func Postgres(t testing.TB) string {
	t.Helper()
	admin := os.Getenv("CAIRN_TEST_POSTGRES")
	if admin == "" {
		t.Skip("CAIRN_TEST_POSTGRES is not set")
	}
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")
	do := func(q string) error {
		db, err := sql.Open("pgx", admin)
		if err != nil {
			return err
		}
		defer db.Close()
		_, err = db.Exec(q)
		return err
	}
	if err := do("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = do("DROP DATABASE " + name + " WITH (FORCE)") })
	return admin[:strings.LastIndex(admin, "/")+1] + name
}

// Fill adds many finished tasks with one paid step each to a SQLite file.
func Fill(t testing.TB, path, person, agent, chat, month string, n int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	x, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	run := func(q string, args ...any) {
		if _, err := x.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().UnixMilli()
	for i := range n {
		task, step := uuid.Must(uuid.NewV7()).String(), uuid.NewString()
		w := at - int64(n-i)*1000
		run("INSERT INTO tasks (id, person_id, agent_id, chat_id, title, state, outcome, settings_version, cost_limit, cost, created_at, updated_at, finished_at) VALUES (?,?,?,?,?,'finished','done',1,1,1,?,?,?)", task, person, agent, chat, fmt.Sprintf("Task %d", i), w, w, w)
		run("INSERT INTO steps (id, task_id, position, kind, name, state, repeat_key, cost, started_at, finished_at) VALUES (?,?,1,'model','test','done',?,1,?,?)", step, task, step, w, w)
		run("INSERT INTO spending (id, person_id, task_id, step_id, month, day, reserved, actual, created_at) VALUES (?,?,?,?,?,'d',1,1,?)", step, person, task, step, month, w)
	}
	if err := x.Commit(); err != nil {
		t.Fatal(err)
	}
}
