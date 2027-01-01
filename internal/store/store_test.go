package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cairn/internal/testkit"
)

// both runs a test on SQLite, and on PostgreSQL when CAIRN_TEST_POSTGRES holds
// the address of a server where databases may be created.
func both(t *testing.T, fn func(t *testing.T, s *Store)) {
	t.Run("sqlite", func(t *testing.T) {
		t.Parallel()
		fn(t, openTest(t, filepath.Join(t.TempDir(), "cairn.db")))
	})
	t.Run("postgres", func(t *testing.T) {
		t.Parallel()
		fn(t, openTest(t, testkit.Postgres(t)))
	})
}

func openTest(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sample(t *testing.T, s *Store) (Person, Chat, Task) {
	t.Helper()
	ctx := context.Background()
	p, err := s.Owner(ctx)
	must(t, err)
	a, err := s.Agent(ctx, p.ID, "")
	must(t, err)
	c, err := s.CreateChat(ctx, p.ID, a.ID, "web", "")
	must(t, err)
	x, _, err := s.CreateTask(ctx, NewTask{Person: p.ID, Chat: c.ID, Text: "नमस्ते दुनिया, find zebrasecretword's photo", CostLimit: 5000, KeepDays: 30})
	must(t, err)
	_, err = s.SetWorking(ctx, x.ID)
	must(t, err)
	r, refusal, err := s.Reserve(ctx, Reservation{Person: p.ID, Task: x.ID, Month: "2026-12", Day: "2026-12-31", Model: "m", Destination: "d", PriceKnown: true, Decide: func(Totals) (int64, string) { return 900, "" }})
	must(t, err)
	if refusal != "" {
		t.Fatal(refusal)
	}
	must(t, s.SaveRequest(ctx, r.StepID, []byte(`{"zebrasecretword":1}`), 30))
	_, err = s.FinishModel(ctx, r, ModelResult{State: "done", Cost: 500, CostKnown: true, Output: []byte("{}"), Next: []NewStep{{"action", "file.write", "c1", []byte(`{"a":1}`)}}, KeepDays: 30})
	must(t, err)
	return p, c, x
}

func TestWork(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, c, x := sample(t, s)
		steps, err := s.Steps(ctx, x.ID)
		must(t, err)
		if len(steps) != 2 || steps[1].State != "proposed" || steps[1].CallID != "c1" || steps[0].Cost != 500 {
			t.Fatalf("%+v", steps)
		}
		a, err := s.AskApproval(ctx, StepChange{Step: steps[1].ID, ActionKind: "careful", Rule: "careful", KeepDays: 30}, "f", []byte("{}"), now()+60_000)
		must(t, err)
		open, err := s.OpenApprovals(ctx, p.ID)
		must(t, err)
		if len(open) != 1 || open[0].ChatID != c.ID {
			t.Fatalf("%+v", open)
		}
		if err := s.AnswerApproval(ctx, "someone else", a.ID, "yes", "", "web", 30); !errors.Is(err, ErrNotFound) {
			t.Errorf("a stranger answered: %v", err)
		}
		must(t, s.AnswerApproval(ctx, p.ID, a.ID, "change", "shorter", "web", 30))
		if err := s.AnswerApproval(ctx, p.ID, a.ID, "yes", "", "telegram", 30); !errors.Is(err, ErrAnswered) {
			t.Errorf("answered twice: %v", err)
		}
		again, err := s.StepApprovals(ctx, steps[1].ID)
		must(t, err)
		if again[0].Answer != "change" || again[0].Change != "shorter" {
			t.Errorf("%+v", again)
		}
		if ok, err := s.ChangeStep(ctx, StepChange{Step: steps[1].ID, State: "starting"}); !ok || err != nil {
			t.Fatal(ok, err)
		}
		_, err = s.ChangeStep(ctx, StepChange{Step: steps[1].ID, State: "done", Proof: "checked", Output: []byte("ok"), OutputType: "text/plain", Origin: "outside", Undo: "u", Marks: true, KeepDays: 30})
		must(t, err)
		if y, _ := s.Task(ctx, p.ID, x.ID); !y.Marked || y.ReadPrivate || y.Proof != "checked" || y.Cost != 500 {
			t.Errorf("%+v", y)
		}
		if ok, _ := s.FinishTask(ctx, x.ID, "done", ""); !ok {
			t.Error("not finished")
		}
		if ok, _ := s.ChangeStep(ctx, StepChange{Step: steps[1].ID, State: "starting"}); ok {
			t.Error("an action began after the task ended")
		}
		child, _, err := s.CreateTask(ctx, NewTask{Person: p.ID, Chat: c.ID, Text: "part", Parent: x.ID, CostLimit: 1, KeepDays: 30})
		must(t, err)
		if list, _ := s.Tasks(ctx, p.ID, 0, 10); len(list) != 1 || child.Parent != x.ID {
			t.Errorf("team tasks must not fill the list: %+v", list)
		}
	})
}

func TestSearchWholeWords(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, _, _ := sample(t, s)
		for q, want := range map[string]int{"दुनिया": 1, "दुन": 0, "ZEBRASECRETWORD": 1, "zebra": 0, "photo nothing": 1, `" OR *`: 0, "": 0} {
			hits, err := s.Search(ctx, p.ID, "", q, false, 10)
			if err != nil || len(hits) != want {
				t.Errorf("%q found %d (%v), want %d", q, len(hits), err, want)
			}
		}
		if hits, _ := s.Search(ctx, "other", "", "photo", false, 10); len(hits) != 0 {
			t.Error("found another person's text")
		}
	})
}

func TestMemoryRules(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, _, x := sample(t, s)
		for i := range 4 {
			err := s.SaveMemory(ctx, p.ID, &Memory{Fact: fmt.Sprint("likes tea ", i), State: "suggested", Origin: "helper", SourceTask: x.ID}, 3, 0)
			if (i == 3) != errors.Is(err, ErrTooMany) {
				t.Errorf("suggestion %d: %v", i, err)
			}
		}
		if f, _ := s.Facts(ctx, p.ID, "a", "tea", 5); len(f) != 0 {
			t.Error("a suggestion was used")
		}
		all, _ := s.Memories(ctx, p.ID)
		m := all[0]
		m.State = "accepted"
		must(t, s.SaveMemory(ctx, p.ID, &m, 3, 0))
		if f, _ := s.Facts(ctx, p.ID, "a", "some tea please", 5); len(f) != 1 {
			t.Error("an accepted fact was not found")
		}
		secret := Memory{Agent: "work", Fact: "tea at the office", State: "accepted", Origin: "owner"}
		must(t, s.SaveMemory(ctx, p.ID, &secret, 0, 0))
		if f, _ := s.Facts(ctx, p.ID, "home", "tea", 5); len(f) != 1 {
			t.Error("an agent saw another agent's memory")
		}
		must(t, s.Forget(ctx, p.ID, m.ID))
		if list, _ := s.Messages(ctx, p.ID, x.ChatID, 9); list[0].Text != "" {
			t.Error("the source of a forgotten fact is still there")
		}
	})
}

// Everything survives moving to the other database and back.
func TestMoveBetweenDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	first := openTest(t, filepath.Join(t.TempDir(), "a.db"))
	p, _, x := sample(t, first)
	must(t, first.SaveMemory(ctx, p.ID, &Memory{Fact: "likes tea", State: "accepted", Origin: "owner"}, 0, 0))
	var one bytes.Buffer
	must(t, first.Dump(ctx, &one))
	places := []string{filepath.Join(t.TempDir(), "b.db")}
	if a := os.Getenv("CAIRN_TEST_POSTGRES"); a != "" {
		places = append(places, testkit.Postgres(t))
	}
	for _, place := range places {
		s := openTest(t, place)
		sample(t, s) // this is replaced
		must(t, s.Load(ctx, bytes.NewReader(one.Bytes())))
		var two bytes.Buffer
		must(t, s.Dump(ctx, &two))
		if !bytes.Equal(one.Bytes(), two.Bytes()) {
			t.Errorf("%s holds something different", place)
		}
		if n, err := s.VerifyHistory(ctx); n != 0 || err != nil {
			t.Errorf("history: %d %v", n, err)
		}
		if h, _ := s.Search(ctx, p.ID, "", "दुनिया tea", false, 5); len(h) != 2 {
			t.Errorf("search found %d", len(h))
		}
		// A broken file changes nothing.
		if err := s.Load(ctx, bytes.NewReader(one.Bytes()[:one.Len()-20])); err == nil {
			t.Error("accepted half a file")
		}
		if y, err := s.Task(ctx, p.ID, x.ID); err != nil || y.Title == "" {
			t.Error("a broken file damaged the data", err)
		}
		if _, err := s.write2(ctx, "UPDATE history SET at=1"); err == nil {
			t.Error("history is not protected after loading")
		}
	}
}

func (s *Store) write2(ctx context.Context, q string) (bool, error) {
	return true, s.write(ctx, func(t *tx) error { _, err := t.Exec(q); return err })
}

func TestUpgradeUsesACopy(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cairn.db")
	s, err := Open(path)
	must(t, err)
	owner, _ := s.Owner(context.Background())
	s.Close()
	all, _ := scripts()

	if err := upgradeWith(path, append(all, script{"bad", "CREATE TABLE extra (a); DELETE FROM marks; nonsense"})); err == nil {
		t.Fatal("a broken upgrade was accepted")
	}
	s, err = Open(path)
	must(t, err)
	if again, _ := s.Owner(context.Background()); again.ID != owner.ID {
		t.Error("a broken upgrade changed the data")
	}
	s.Close()
	must(t, upgradeWith(path, append(all, script{"good", "CREATE TABLE extra (a)"})))
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer Cairn") {
		t.Errorf("an old program opened new data: %v", err)
	}
	if _, err := os.Stat(path + fmt.Sprintf(".before-%d", len(all)+1)); err != nil {
		t.Error("the earlier data was not kept")
	}
}

func TestHistoryShowsTampering(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		for range 5 {
			must(t, s.Record(ctx, Event{Person: "p", Name: "x", Facts: map[string]any{"n": 1}}))
		}
		if n, err := s.VerifyHistory(ctx); n != 0 || err != nil {
			t.Fatal(n, err)
		}
		for _, q := range []string{"UPDATE history SET facts='{}' WHERE number=3", "DELETE FROM history WHERE number=3"} {
			if _, err := s.write2(ctx, q); err == nil {
				t.Errorf("history allowed %s", q)
			}
		}
		off := "DROP TRIGGER history_no_update"
		if s.pg {
			off = "DROP TRIGGER history_no_change ON history"
		}
		must(t, s.write(ctx, func(t *tx) error {
			_, err := t.Exec(off)
			if err == nil {
				_, err = t.Exec("UPDATE history SET facts='{}' WHERE number=3")
			}
			return err
		}))
		if n, _ := s.VerifyHistory(ctx); n != 3 {
			t.Errorf("found line %d, want 3", n)
		}
	})
}

// Two programs reserving at once can never both use the last money.
func TestReservationsNeverOverlap(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, err := s.Owner(ctx)
		must(t, err)
		other := openTest(t, s.path)
		done := make(chan error, 40)
		for i := range 40 {
			db := s
			if i%2 == 0 {
				db = other
			}
			go func() {
				_, _, err := db.Reserve(ctx, Reservation{Person: p.ID, Month: "m", Day: "d", Decide: func(n Totals) (int64, string) {
					if n.Month+10 > 100 {
						return 0, "month_limit"
					}
					return 10, ""
				}})
				done <- err
			}()
		}
		for range 40 {
			must(t, <-done)
		}
		if n, _ := s.MonthSpent(ctx, "", "m"); n != 100 {
			t.Errorf("reserved %d of 100", n)
		}
	})
}

func TestPeopleAreApart(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, c, x := sample(t, s)
		q := Person{Name: "Asha", Role: "member"}
		must(t, s.SavePerson(ctx, p.ID, &q))
		if _, err := s.Task(ctx, q.ID, x.ID); !errors.Is(err, ErrNotFound) {
			t.Error("read another person's task")
		}
		if _, err := s.Chat(ctx, q.ID, c.ID); !errors.Is(err, ErrNotFound) {
			t.Error("read another person's chat")
		}
		mine := Agent{Person: q.ID, Name: "Tutor", Abilities: []string{"web.search"}}
		must(t, s.SaveAgent(ctx, q.ID, &mine))
		if _, err := s.Agent(ctx, p.ID, mine.ID); !errors.Is(err, ErrNotFound) {
			t.Error("saw another person's own agent")
		}
		must(t, s.SaveProfile(ctx, q.ID, Profile{CallMe: "Asha ji", Tone: "warm"}))
		must(t, s.SaveProfile(ctx, q.ID, Profile{Agent: mine.ID, Tone: "formal"}))
		general, _ := s.Profile(ctx, q.ID, "")
		special, _ := s.Profile(ctx, q.ID, mine.ID)
		if got := special.Over(general); got.CallMe != "Asha ji" || got.Tone != "formal" {
			t.Errorf("%+v", got)
		}
		link, err := s.NewInvitation(ctx, q.ID)
		must(t, err)
		secret, err := s.SignIn(ctx, link, "")
		must(t, err)
		must(t, s.RemovePerson(ctx, p.ID, q.ID))
		if _, err := s.FindSession(ctx, secret); !errors.Is(err, ErrNotFound) {
			t.Error("a removed person is still signed in")
		}
		if err := s.RemovePerson(ctx, p.ID, p.ID); err == nil {
			t.Error("the owner could be removed")
		}
	})
}

func TestAgentVersions(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, err := s.Owner(ctx)
		must(t, err)
		a, err := s.Agent(ctx, p.ID, "")
		must(t, err)
		before := a
		a.Soul, a.Team = "Changed", []string{"x"}
		must(t, s.SaveAgent(ctx, p.ID, &a))
		must(t, s.UndoAgent(ctx, a.ID, p.ID))
		got, _ := s.Agent(ctx, p.ID, a.ID)
		before.UpdatedAt = got.UpdatedAt
		if !reflect.DeepEqual(got, before) {
			t.Errorf("%+v\n%+v", got, before)
		}
	})
}

func TestOutboxAndExpiry(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, _, x := sample(t, s)
		must(t, s.Queue(ctx, Outgoing{Person: p.ID, Channel: "telegram", Address: "1", Text: "hi"}, 30))
		one, err := s.TakeOutgoing(ctx, "telegram", 5)
		must(t, err)
		if two, _ := s.TakeOutgoing(ctx, "telegram", 5); len(one) != 1 || one[0].Again || len(two) != 0 {
			t.Errorf("%+v %+v", one, two)
		}
		must(t, s.SendLater(ctx, one[0].ID, 0, false))
		if again, _ := s.TakeOutgoing(ctx, "telegram", 5); len(again) != 1 || !again[0].Again {
			t.Errorf("a possible repeat must say so: %+v", again)
		}
		_, err = s.write2(ctx, "UPDATE content SET expires_at=1")
		must(t, err)
		n, err := s.EraseExpired(ctx)
		must(t, err)
		if n < 4 {
			t.Errorf("erased %d", n)
		}
		if y, _ := s.Task(ctx, p.ID, x.ID); y.Title == "" {
			t.Error("titles stay")
		}
		if h, _ := s.Search(ctx, p.ID, "", "photo", false, 5); len(h) != 0 {
			t.Error("still searchable")
		}
	})
}

func TestErasedTextIsGoneFromTheFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cairn.db")
	s := openTest(t, path)
	ctx := context.Background()
	p, _, x := sample(t, s)
	_, err := s.FinishTask(ctx, x.ID, "done", "")
	must(t, err)
	must(t, s.ForgetTask(ctx, p.ID, x.ID))
	s.Close()
	for _, f := range []string{path, path + "-wal"} {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("ebrasecretword")) {
			t.Errorf("%s still holds the text", f)
		}
	}
	db, _ := sql.Open("sqlite", dsn(path, true))
	defer db.Close()
	var ok string
	if db.QueryRow("PRAGMA integrity_check").Scan(&ok); ok != "ok" {
		t.Error(ok)
	}
}
