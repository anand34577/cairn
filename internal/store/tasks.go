package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Chat is one conversation.
type Chat struct {
	ID        string      `json:"id"`
	Person    string      `json:"-"`
	Agent     string      `json:"agent_id"`
	Channel   string      `json:"channel"`
	External  string      `json:"-"`
	Title     string      `json:"title"`
	SummaryID string      `json:"-"`
	Upto      string      `json:"-"` // the summary covers tasks up to this one
	Pinned    bool        `json:"pinned"`
	Options   ChatOptions `json:"options"`
	CreatedAt int64       `json:"created_at"`
}

const chatColumns = "id, person_id, agent_id, channel, COALESCE(external_id,''), COALESCE(title,''), COALESCE(summary_id,''), COALESCE(summary_upto,''), pinned, options, created_at"

func (c *Chat) fields() []any {
	return []any{&c.ID, &c.Person, &c.Agent, &c.Channel, &c.External, &c.Title, &c.SummaryID, &c.Upto, &c.Pinned, fromJSON{&c.Options}, &c.CreatedAt}
}

// File is a stored file a person or an agent added.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Message is one line in a chat.
type Message struct {
	ID        string `json:"id"`
	ChatID    string `json:"chat_id"`
	Sender    string `json:"sender"`
	Text      string `json:"text"`
	Files     []File `json:"files,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// Task is one piece of work.
type Task struct {
	ID          string `json:"id"`
	Person      string `json:"-"`
	Agent       string `json:"agent_id"`
	ChatID      string `json:"chat_id"`
	JobID       string `json:"job_id,omitempty"`
	Parent      string `json:"parent_id,omitempty"`
	ParentStep  string `json:"parent_step,omitempty"`
	ReplayOf    string `json:"replay_of,omitempty"`
	Replay      string `json:"-"`
	Title       string `json:"title"`
	Skill       string `json:"skill,omitempty"` // the skill the person named
	State       string `json:"state"`
	Outcome     string `json:"outcome,omitempty"`
	Reason      string `json:"reason,omitempty"` // code of the problem, if any
	Marked      bool   `json:"marked"`
	ReadPrivate bool   `json:"read_private"`
	Settings    int64  `json:"-"`
	Cost        int64  `json:"cost"` // millionths, with the tasks of its team
	CostLimit   int64  `json:"cost_limit"`
	PriceKnown  bool   `json:"price_known"`
	CostIsMost  bool   `json:"cost_is_most"` // true when part of the cost is the most it could have been
	SavedCase   bool   `json:"saved_case"`
	Proof       string `json:"proof,omitempty"` // the weakest proof of its actions
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	FinishedAt  int64  `json:"finished_at,omitempty"`
}

const taskColumns = `t.id, t.person_id, t.agent_id, COALESCE(t.chat_id,''), COALESCE(t.job_id,''), COALESCE(t.parent_id,''), t.parent_step, COALESCE(t.replay_of,''), t.replay,
	t.title, t.skill, t.state, COALESCE(t.outcome,''), t.reason, t.marked, t.read_private, t.settings_version,
	t.cost + COALESCE((SELECT SUM(c.cost) FROM tasks c WHERE c.parent_id=t.id),0), t.cost_limit, t.price_known,
	EXISTS (SELECT 1 FROM spending p WHERE p.task_id=t.id AND p.actual IS NULL AND p.reserved>0), t.saved_case,
	COALESCE((SELECT CASE MAX(CASE s.proof WHEN 'unknown' THEN 5 WHEN 'did_not_work' THEN 4 WHEN 'not_checked' THEN 3 WHEN 'confirmed' THEN 2 WHEN 'checked' THEN 1 END)
		WHEN 5 THEN 'unknown' WHEN 4 THEN 'did_not_work' WHEN 3 THEN 'not_checked' WHEN 2 THEN 'confirmed' WHEN 1 THEN 'checked' END
		FROM steps s WHERE s.task_id=t.id AND s.kind='action' AND s.action_kind<>'look'),''),
	t.created_at, t.updated_at, COALESCE(t.finished_at,0)`

func (t *Task) fields() []any {
	return []any{&t.ID, &t.Person, &t.Agent, &t.ChatID, &t.JobID, &t.Parent, &t.ParentStep, &t.ReplayOf, &t.Replay, &t.Title, &t.Skill, &t.State, &t.Outcome, &t.Reason, &t.Marked, &t.ReadPrivate, &t.Settings,
		&t.Cost, &t.CostLimit, &t.PriceKnown, &t.CostIsMost, &t.SavedCase, &t.Proof, &t.CreatedAt, &t.UpdatedAt, &t.FinishedAt}
}

// Title makes a short title from the first line of a request.
func Title(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	r := []rune(strings.TrimSpace(line))
	if len(r) > 70 {
		return strings.TrimSpace(string(r[:69])) + "…"
	}
	return string(r)
}

// CreateChat starts a conversation with an agent.
func (s *Store) CreateChat(ctx context.Context, person, agent, channel, external string) (Chat, error) {
	var c Chat
	err := s.write(ctx, func(t *tx) (err error) { c, err = createChat(t, person, agent, channel, external); return })
	return c, err
}

func createChat(t *tx, person, agent, channel, external string) (Chat, error) {
	c := Chat{ID: NewID(), Person: person, Agent: agent, Channel: channel, External: external, CreatedAt: now()}
	_, err := t.Exec("INSERT INTO chats (id, person_id, agent_id, channel, external_id, created_at) VALUES (?,?,?,?,?,?)", c.ID, person, agent, channel, null(external), c.CreatedAt)
	return c, err
}

// Chat returns one conversation.
func (s *Store) Chat(ctx context.Context, person, id string) (Chat, error) {
	var c Chat
	return c, missing(s.read(ctx).QueryRow("SELECT "+chatColumns+" FROM chats WHERE id=? AND person_id=? AND removed_at IS NULL", id, person).Scan(c.fields()...))
}

// LatestChat returns the newest conversation of a chat account.
func (s *Store) LatestChat(ctx context.Context, person, channel, external string) (Chat, error) {
	var c Chat
	return c, missing(s.read(ctx).QueryRow("SELECT "+chatColumns+" FROM chats WHERE person_id=? AND channel=? AND external_id=? AND removed_at IS NULL ORDER BY id DESC LIMIT 1", person, channel, external).Scan(c.fields()...))
}

// Chats lists conversations that have messages, newest first.
func (s *Store) Chats(ctx context.Context, person string, limit int) ([]Chat, error) {
	rows, err := s.read(ctx).Query("SELECT "+chatColumns+" FROM chats WHERE person_id=? AND title IS NOT NULL AND channel NOT IN ('team','replay') AND removed_at IS NULL ORDER BY pinned DESC, id DESC LIMIT ?", person, limit)
	return collect(rows, err, (*Chat).fields)
}

// SaveSummary keeps a summary of the older part of a chat.
func (s *Store) SaveSummary(ctx context.Context, c Chat, text, upto string, keepDays int) error {
	return s.write(ctx, func(t *tx) error {
		m, _, err := putMessage(t, c.Person, c.ID, "", "cairn", "cairn", text, nil, keepDays)
		if err != nil {
			return err
		}
		var id string
		if err := t.QueryRow("SELECT content_id FROM messages WHERE id=?", m.ID).Scan(&id); err != nil {
			return err
		}
		_, err = t.Exec("UPDATE chats SET summary_id=?, summary_upto=? WHERE id=?", id, upto, c.ID)
		return err
	})
}

// Content returns stored text or a stored file.
func (s *Store) Content(ctx context.Context, person, id string) (body []byte, name, mediaType, origin string, err error) {
	err = missing(s.read(ctx).QueryRow("SELECT body, name, media_type, origin FROM content WHERE id=? AND person_id=?", id, person).Scan(&body, &name, &mediaType, &origin))
	return
}

// SaveFile keeps a file a person sent or an agent made.
func (s *Store) SaveFile(ctx context.Context, person, name, mediaType, origin string, body []byte, keepDays int) (File, error) {
	f := File{Name: name, Type: mediaType, Size: int64(len(body))}
	return f, s.write(ctx, func(t *tx) (err error) {
		if f.ID, _, err = putContent(t, person, mediaType, origin, body, keepDays); err != nil {
			return err
		}
		_, err = t.Exec("UPDATE content SET name=? WHERE id=?", name, f.ID)
		return err
	})
}

func (s *Store) files(ctx context.Context, person string, ids []string) ([]File, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := []any{person}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.read(ctx).Query("SELECT id, name, media_type, LENGTH(body) FROM content WHERE person_id=? AND id IN ("+marks+") ORDER BY id", args...)
	return collect(rows, err, func(f *File) []any { return []any{&f.ID, &f.Name, &f.Type, &f.Size} })
}

func (s *Store) messages(ctx context.Context, person, q string, args ...any) ([]Message, error) {
	type row struct {
		m     Message
		body  []byte
		files []string
	}
	rows, err := s.read(ctx).Query(`SELECT m.id, m.chat_id, m.sender, COALESCE(m.task_id,''), m.created_at, m.files, c.body FROM messages m LEFT JOIN content c ON c.id=m.content_id `+q, args...)
	list, err := collect(rows, err, func(r *row) []any {
		return []any{&r.m.ID, &r.m.ChatID, &r.m.Sender, &r.m.TaskID, &r.m.CreatedAt, list{&r.files}, &r.body}
	})
	if err != nil {
		return nil, err
	}
	out := make([]Message, len(list))
	for i, r := range list {
		out[i] = r.m
		out[i].Text = string(r.body)
		if out[i].Files, err = s.files(ctx, person, r.files); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Messages returns the latest messages of a chat, oldest first.
func (s *Store) Messages(ctx context.Context, person, chat string, limit int) ([]Message, error) {
	out, err := s.messages(ctx, person, "WHERE m.chat_id=? AND m.person_id=? ORDER BY m.id DESC LIMIT ?", chat, person, limit)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// Message returns one message.
func (s *Store) Message(ctx context.Context, person, id string) (Message, error) {
	list, err := s.messages(ctx, person, "WHERE m.id=? AND m.person_id=?", id, person)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	return list[0], nil
}

// LastWords is what a task said at its end: the answer, and what Cairn itself
// noted below it. Other programs get this text.
func LastWords(list []Message) string {
	from := -1
	for i, m := range list {
		if m.Sender == "helper" || (m.Sender == "cairn" && from < 0) {
			from = i
		}
	}
	if from < 0 {
		return ""
	}
	var words []string
	for _, m := range list[from:] {
		if m.Sender != "owner" && m.Text != "" {
			words = append(words, m.Text)
		}
	}
	return strings.Join(words, "\n\n")
}

// TaskMessages returns the messages that belong to one task.
func (s *Store) TaskMessages(ctx context.Context, person, task string) ([]Message, error) {
	return s.messages(ctx, person, "WHERE m.task_id=? AND m.person_id=? ORDER BY m.id", task, person)
}

// NewTask describes a request.
type NewTask struct {
	Person, Agent, Chat, Text string
	Files                     []string
	Job, Parent, ParentStep   string
	ReplayOf, Replay, Skill   string
	SettingsVersion           int64
	CostLimit                 int64
	KeepDays                  int
	Marked, ReadPrivate       bool
}

// addMessage saves a message. If the chat lives in a chat app, the message is
// put in its outbox in the same transaction, so none can be lost.
func addMessage(t *tx, person, chat, task, sender, origin, text string, files []string, keepDays int) (Message, string, error) {
	m, fp, err := putMessage(t, person, chat, task, sender, origin, text, files, keepDays)
	if err != nil || sender == "owner" {
		return m, fp, err
	}
	channel, address, urgent, err := phoneOf(t, person, chat)
	if err != nil || channel == "" {
		return m, fp, err
	}
	_, err = t.Exec("INSERT INTO outbox (id, person_id, channel, address, content_id, message_id, task_id, urgent, created_at) SELECT ?,?,?,?,content_id,id,?,?,? FROM messages WHERE id=?",
		NewID(), person, channel, address, null(task), urgent, now(), m.ID)
	return m, fp, err
}

// phoneOf finds the chat app a chat belongs to. Jobs write to the linked phone,
// and a team works for the chat that asked.
func phoneOf(t *tx, person, chat string) (channel, address string, urgent bool, err error) {
	for range 3 {
		var external string
		err = t.QueryRow("SELECT channel, COALESCE(external_id,'') FROM chats WHERE id=?", chat).Scan(&channel, &external)
		if err != nil {
			return "", "", false, missing(err)
		}
		switch channel {
		case "telegram", "email":
			return channel, external, true, nil
		case "team":
			chat = external
			continue
		case "job":
			err = t.QueryRow("SELECT external_id FROM identities WHERE person_id=? AND channel='telegram' AND revoked_at IS NULL ORDER BY linked_at DESC LIMIT 1", person).Scan(&address)
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", false, nil
			}
			return "telegram", address, false, err
		}
		break
	}
	return "", "", false, nil
}

func putMessage(t *tx, person, chat, task, sender, origin, text string, files []string, keepDays int) (Message, string, error) {
	content, fp, err := putContent(t, person, "text/plain", origin, []byte(text), keepDays)
	if err != nil {
		return Message{}, "", err
	}
	m := Message{ID: NewID(), ChatID: chat, Sender: sender, Text: text, TaskID: task, CreatedAt: now()}
	if _, err := t.Exec("INSERT INTO messages (id, chat_id, person_id, sender, content_id, files, task_id, created_at) VALUES (?,?,?,?,?,?,?,?)",
		m.ID, chat, person, sender, content, jsonText(files), null(task), m.CreatedAt); err != nil {
		return m, "", err
	}
	return m, fp, addSearch(t, person, "message", m.ID, text)
}

// CreateTask saves the request and its message together.
func (s *Store) CreateTask(ctx context.Context, n NewTask) (Task, Message, error) {
	return s.createTask(ctx, n, nil)
}

// StartJob saves that a due time was used and creates its task, both or neither.
// So a due time is never lost and never runs twice.
func (s *Store) StartJob(ctx context.Context, j Job, n NewTask, late bool) (Task, Message, error) {
	return s.createTask(ctx, n, func(t *tx, task string) error {
		if _, err := t.Exec("UPDATE jobs SET next_run_at=?, last_run_at=?, last_value_hash=?, last_problem='' WHERE id=?", j.NextRun, j.LastRun, j.LastHash, j.ID); err != nil {
			return err
		}
		return record(t, Event{Person: j.Person, Task: task, Name: "job.run", Facts: map[string]any{"job": j.ID, "late": late}})
	})
}

func (s *Store) createTask(ctx context.Context, n NewTask, also func(t *tx, task string) error) (Task, Message, error) {
	var x Task
	var m Message
	err := s.write(ctx, func(t *tx) error {
		var agent string
		if err := t.QueryRow("SELECT agent_id FROM chats WHERE id=? AND person_id=? AND removed_at IS NULL", n.Chat, n.Person).Scan(&agent); err != nil {
			return missing(err)
		}
		if n.Agent == "" {
			n.Agent = agent
		}
		at := now()
		x = Task{ID: NewID(), Person: n.Person, Agent: n.Agent, ChatID: n.Chat, JobID: n.Job, Parent: n.Parent, ParentStep: n.ParentStep, ReplayOf: n.ReplayOf, Replay: n.Replay, Skill: n.Skill, Title: Title(n.Text), State: "queued",
			Settings: n.SettingsVersion, CostLimit: n.CostLimit, PriceKnown: true, Marked: n.Marked, ReadPrivate: n.ReadPrivate, CreatedAt: at, UpdatedAt: at}
		if x.Title == "" {
			x.Title = "…"
		}
		if _, err := t.Exec(`INSERT INTO tasks (id, person_id, agent_id, chat_id, job_id, parent_id, parent_step, replay_of, replay, skill, title, state, marked, read_private, settings_version, cost_limit, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,'queued',?,?,?,?,?,?)`, x.ID, n.Person, n.Agent, n.Chat, null(n.Job), null(n.Parent), n.ParentStep, null(n.ReplayOf), n.Replay, n.Skill, x.Title, n.Marked, n.ReadPrivate, n.SettingsVersion, n.CostLimit, at, at); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE chats SET title=? WHERE id=? AND title IS NULL", x.Title, n.Chat); err != nil {
			return err
		}
		var fp string
		var err error
		if m, fp, err = addMessage(t, n.Person, n.Chat, x.ID, "owner", "owner", n.Text, n.Files, n.KeepDays); err != nil {
			return err
		}
		if also != nil {
			if err := also(t, x.ID); err != nil {
				return err
			}
		}
		return record(t, Event{Person: n.Person, Task: x.ID, Name: "task.created", Fingerprint: fp,
			Facts: map[string]any{"settings_version": n.SettingsVersion, "cost_limit": n.CostLimit, "agent": n.Agent, "job": n.Job, "parent": n.Parent}})
	})
	if err == nil && len(n.Files) > 0 {
		m.Files, err = s.files(ctx, n.Person, n.Files)
	}
	return x, m, err
}

// Task returns one task.
func (s *Store) Task(ctx context.Context, person, id string) (Task, error) {
	var x Task
	return x, missing(s.read(ctx).QueryRow("SELECT "+taskColumns+" FROM tasks t WHERE t.id=? AND t.person_id=?", id, person).Scan(x.fields()...))
}

// Tasks lists tasks, newest first. Zero for before starts at the newest.
func (s *Store) Tasks(ctx context.Context, person string, before int64, limit int) ([]Task, error) {
	if before == 0 {
		before = 1 << 62
	}
	rows, err := s.read(ctx).Query("SELECT "+taskColumns+" FROM tasks t WHERE t.person_id=? AND t.updated_at<? AND t.parent_id IS NULL ORDER BY t.updated_at DESC LIMIT ?", person, before, limit)
	return collect(rows, err, (*Task).fields)
}

// OpenTasks lists every unfinished task of everyone, oldest first.
func (s *Store) OpenTasks(ctx context.Context) ([]Task, error) {
	// Sorting by an expression keeps the database on the small index of open tasks.
	rows, err := s.read(ctx).Query("SELECT " + taskColumns + " FROM tasks t WHERE t.state<>'finished' ORDER BY t.id || ''")
	return collect(rows, err, (*Task).fields)
}

// Related lists tasks by their parent, their job or the task they repeat.
func (s *Store) Related(ctx context.Context, person, by, id string, limit int) ([]Task, error) {
	column := map[string]string{"parent": "parent_id", "job": "job_id", "replay": "replay_of"}[by]
	if column == "" {
		return nil, fmt.Errorf("unknown relation %s", by)
	}
	rows, err := s.read(ctx).Query("SELECT "+taskColumns+" FROM tasks t WHERE t.person_id=? AND t."+column+"=? ORDER BY t.id DESC LIMIT ?", person, id, limit)
	return collect(rows, err, (*Task).fields)
}

// SavedCases lists tasks kept as test cases.
func (s *Store) SavedCases(ctx context.Context, person string) ([]Task, error) {
	rows, err := s.read(ctx).Query("SELECT "+taskColumns+" FROM tasks t WHERE t.person_id=? AND t.saved_case=1 ORDER BY t.id DESC LIMIT 200", person)
	return collect(rows, err, (*Task).fields)
}

// FamilyNames lists the actions that a task and its team began.
func (s *Store) FamilyNames(ctx context.Context, x Task) ([]string, error) {
	root := x.ID
	if x.Parent != "" {
		root = x.Parent
	}
	rows, err := s.read(ctx).Query("SELECT s.name FROM steps s JOIN tasks t ON t.id=s.task_id WHERE (t.id=? OR t.parent_id=?) AND s.kind='action' AND s.state IN ('starting','done','unknown')", root, root)
	return collect(rows, err, func(n *string) []any { return []any{n} })
}

// SaveCase keeps or releases a task as a test case. Its text is not deleted by age.
func (s *Store) SaveCase(ctx context.Context, person, id string, on bool, keepDays int) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE tasks SET saved_case=? WHERE id=? AND person_id=? AND state='finished'", on, id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		var expires any
		if !on {
			expires = now() + int64(keepDays)*24*3600*1000
		}
		_, err = t.Exec(`UPDATE content SET expires_at=? WHERE id IN (SELECT content_id FROM messages WHERE task_id=? UNION SELECT input_id FROM steps WHERE task_id=? UNION SELECT output_id FROM steps WHERE task_id=?)`, expires, id, id, id)
		return err
	})
}

// Conversation returns what a task should see of its chat before it began,
// and its own request. Messages sent later are left out.
func (s *Store) Conversation(ctx context.Context, x Task) (earlier []Message, own Message, err error) {
	source, chat := x.ID, x.ChatID
	if x.Parent != "" { // a teammate sees only what it was asked
		list, err := s.messages(ctx, x.Person, "WHERE m.task_id=? AND m.sender='owner' ORDER BY m.id LIMIT 1", x.ID)
		if err == nil && len(list) == 0 {
			err = ErrNotFound
		}
		if err != nil {
			return nil, own, err
		}
		return nil, list[0], nil
	}
	if x.ReplayOf != "" {
		first, err := s.Task(ctx, x.Person, x.ReplayOf)
		if err != nil {
			return nil, own, err
		}
		source, chat = first.ID, first.ChatID
	}
	list, err := s.messages(ctx, x.Person, "WHERE m.chat_id=? AND m.task_id<=? AND m.sender IN ('owner','helper') AND c.id IS NOT NULL ORDER BY m.task_id, m.id", chat, source)
	if err != nil {
		return nil, own, err
	}
	for _, m := range list {
		if m.TaskID != source {
			earlier = append(earlier, m)
		} else if own.ID == "" && m.Sender == "owner" {
			own = m
		}
	}
	return earlier, own, nil
}

func (s *Store) move(ctx context.Context, id, to, reason, from string) (bool, error) {
	var n int64
	err := s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE tasks SET state=?, reason=?, updated_at=? WHERE id=? AND state IN ("+from+")", to, reason, now(), id)
		if err == nil {
			n, err = r.RowsAffected()
		}
		return err
	})
	return n > 0, err
}

// SetWorking moves a task to working. It reports false if the task was
// stopped in the meantime.
func (s *Store) SetWorking(ctx context.Context, id string) (bool, error) {
	return s.move(ctx, id, "working", "", "'queued','waiting','working'")
}

// SetWaiting marks a working task as waiting, and why.
func (s *Store) SetWaiting(ctx context.Context, id, reason string) (bool, error) {
	return s.move(ctx, id, "waiting", reason, "'working'")
}

// FinishTask ends a task that is still open. Words, when given, become a
// message from Cairn itself.
func (s *Store) FinishTask(ctx context.Context, id, outcome, reason string) (bool, error) {
	var ended bool
	err := s.write(ctx, func(t *tx) (err error) {
		ended, err = finishTask(t, id, outcome, reason)
		return err
	})
	return ended, err
}

func finishTask(t *tx, id, outcome, reason string) (bool, error) {
	var person string
	at := now()
	err := t.QueryRow("UPDATE tasks SET state='finished', outcome=?, reason=?, updated_at=?, finished_at=? WHERE id=? AND state<>'finished' RETURNING person_id", outcome, reason, at, at, id).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := t.Exec("UPDATE approvals SET answer='expired', answered_at=? WHERE answer IS NULL AND step_id IN (SELECT id FROM steps WHERE task_id=?)", at, id); err != nil {
		return false, err
	}
	if _, err := t.Exec("UPDATE steps SET state='refused', reason='stopped', finished_at=? WHERE task_id=? AND state IN ('proposed','waiting')", at, id); err != nil {
		return false, err
	}
	facts := map[string]any{"outcome": outcome}
	if reason != "" {
		facts["reason"] = reason
	}
	return true, record(t, Event{Person: person, Task: id, Name: "task.finished", Facts: facts})
}

// AddNote posts a message from Cairn itself to a chat.
func (s *Store) AddNote(ctx context.Context, person, chat, task, text string, keepDays int) (Message, error) {
	var m Message
	err := s.write(ctx, func(t *tx) (err error) {
		m, _, err = addMessage(t, person, chat, task, "cairn", "cairn", text, nil, keepDays)
		return err
	})
	return m, err
}

// ForgetTask erases a finished task's words: title, messages, inputs and
// outputs. Costs, times and results stay.
func (s *Store) ForgetTask(ctx context.Context, person, id string) error {
	return s.erase(ctx, func(t *tx) error {
		var chat string
		err := t.QueryRow("UPDATE tasks SET title='', saved_case=0, replay='' WHERE id=? AND person_id=? AND state='finished' RETURNING COALESCE(chat_id,'')", id, person).Scan(&chat)
		if err != nil {
			return missing(err)
		}
		ids := "SELECT id FROM tasks WHERE id=? OR parent_id=?"
		if _, err := t.Exec("UPDATE tasks SET title='' WHERE parent_id=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM search WHERE ref_id IN (SELECT id FROM messages WHERE task_id IN ("+ids+"))", id, id); err != nil {
			return err
		}
		if err := eraseTaskText(t, ids, id, id); err != nil {
			return err
		}
		// The chat keeps a title only if another request still explains it.
		if _, err := t.Exec("UPDATE chats SET title=COALESCE((SELECT title FROM tasks WHERE chat_id=? AND title<>'' ORDER BY id LIMIT 1),'…') WHERE id=?", chat, chat); err != nil {
			return err
		}
		return record(t, Event{Person: person, Task: id, Name: "content.erased", Facts: map[string]any{"reason": "asked"}})
	})
}

// eraseTaskText deletes every stored text of the tasks a query names.
func eraseTaskText(t *tx, tasks string, args ...any) error {
	for _, q := range []string{
		"SELECT content_id FROM messages WHERE task_id IN (%)", "SELECT input_id FROM steps WHERE task_id IN (%)", "SELECT output_id FROM steps WHERE task_id IN (%)",
		"SELECT opening_id FROM tasks WHERE id IN (%)", "SELECT card_id FROM approvals WHERE step_id IN (SELECT id FROM steps WHERE task_id IN (%))",
		"SELECT change_id FROM approvals WHERE step_id IN (SELECT id FROM steps WHERE task_id IN (%))"} {
		if _, err := t.Exec("DELETE FROM content WHERE id IN ("+strings.Replace(q, "%", tasks, 1)+")", args...); err != nil {
			return err
		}
	}
	return nil
}

// SaveOpening keeps the fixed beginning of a task's model requests. Later
// requests only add to it, whatever changes in the meantime.
func (s *Store) SaveOpening(ctx context.Context, x Task, body []byte, keepDays int) error {
	return s.write(ctx, func(t *tx) error {
		id, _, err := putContent(t, x.Person, "application/json", "cairn", body, keepDays)
		if err != nil {
			return err
		}
		_, err = t.Exec("UPDATE tasks SET opening_id=? WHERE id=?", id, x.ID)
		return err
	})
}

// Opening returns the saved beginning, or nothing.
func (s *Store) Opening(ctx context.Context, task string) ([]byte, error) {
	var b []byte
	err := s.read(ctx).QueryRow("SELECT c.body FROM tasks t JOIN content c ON c.id=t.opening_id WHERE t.id=?", task).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return b, err
}

// MarkTask records what a task has read.
func (s *Store) MarkTask(ctx context.Context, id string, marks, private bool) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("UPDATE tasks SET marked=CASE WHEN ?=1 THEN 1 ELSE marked END, read_private=CASE WHEN ?=1 THEN 1 ELSE read_private END WHERE id=?", marks, private, id)
		return err
	})
}

// erase runs a deletion and makes sure no copy stays in the file's log.
func (s *Store) erase(ctx context.Context, fn func(*tx) error) error {
	if err := s.write(ctx, fn); err != nil || s.pg {
		return err
	}
	_, err := s.w.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// Replay settings, saved with a repeated task.
type Replay struct {
	Prompt string `json:"prompt,omitempty"`
	Model  string `json:"model,omitempty"`
}

// ReplaySettings reads how a repeated task differs from the first.
func (x Task) ReplaySettings() (r Replay) { _ = json.Unmarshal([]byte(x.Replay), &r); return }
