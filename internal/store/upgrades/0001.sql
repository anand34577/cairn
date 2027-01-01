-- Times are UTC milliseconds. Money is whole millionths. Ids are UUIDv7 text.
-- The same script creates SQLite and PostgreSQL databases (see dialect.go).

CREATE TABLE people (
  id TEXT PRIMARY KEY, name TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('owner','admin','member','viewer')),
  language TEXT NOT NULL DEFAULT '', time_zone TEXT NOT NULL DEFAULT '',
  month_limit INTEGER,               -- empty means only the shared limit applies
  created_at INTEGER NOT NULL, removed_at INTEGER
);

CREATE TABLE identities (            -- a signed-in browser, linked chat account or one-time code
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  channel TEXT NOT NULL, external_id TEXT NOT NULL,
  secret_hash TEXT, label TEXT NOT NULL DEFAULT '',
  linked_at INTEGER NOT NULL, revoked_at INTEGER,
  UNIQUE (channel, external_id)
);

CREATE TABLE agents (                -- who does the work
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '',
  soul TEXT NOT NULL DEFAULT '',     -- character: who it is and how it speaks
  work TEXT NOT NULL DEFAULT '',     -- how it works: steps, rules, knowledge
  model TEXT NOT NULL DEFAULT '',    -- name in the settings, empty for the usual one
  abilities TEXT NOT NULL DEFAULT '["*"]',   -- JSON list, * means every ability
  team TEXT NOT NULL DEFAULT '[]',   -- JSON list of agents it may ask
  shared INTEGER NOT NULL DEFAULT 0, -- 1 lets every person use it
  main INTEGER NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, archived_at INTEGER
);

CREATE TABLE agent_versions (
  agent_id TEXT NOT NULL REFERENCES agents(id), number INTEGER NOT NULL,
  body TEXT NOT NULL, saved_by TEXT NOT NULL, saved_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, number)
);

CREATE TABLE profiles (              -- how one person wants to be treated, by all agents or by one
  person_id TEXT NOT NULL REFERENCES people(id), agent_id TEXT NOT NULL DEFAULT '',
  call_me TEXT NOT NULL DEFAULT '', about_me TEXT NOT NULL DEFAULT '',
  tone TEXT NOT NULL DEFAULT '', length TEXT NOT NULL DEFAULT '', language TEXT NOT NULL DEFAULT '',
  wishes TEXT NOT NULL DEFAULT '', updated_at INTEGER NOT NULL,
  PRIMARY KEY (person_id, agent_id)
);

CREATE TABLE chats (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  agent_id TEXT NOT NULL REFERENCES agents(id), channel TEXT NOT NULL, external_id TEXT,
  title TEXT, summary_id TEXT, summary_upto TEXT, created_at INTEGER NOT NULL
);
CREATE INDEX chats_recent ON chats (person_id, id);

CREATE TABLE content (               -- erasable text and files
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  media_type TEXT NOT NULL, name TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL
    CHECK (origin IN ('owner','helper','memory','outside','cairn')),
  body BLOB NOT NULL, fingerprint_key BLOB NOT NULL,
  created_at INTEGER NOT NULL, expires_at INTEGER
);
CREATE INDEX content_expires ON content (expires_at);

CREATE TABLE messages (
  id TEXT PRIMARY KEY, chat_id TEXT NOT NULL REFERENCES chats(id),
  person_id TEXT NOT NULL REFERENCES people(id),
  sender TEXT NOT NULL CHECK (sender IN ('owner','helper','cairn')),
  content_id TEXT REFERENCES content(id) ON DELETE SET NULL,
  files TEXT NOT NULL DEFAULT '[]',  -- JSON list of content ids
  task_id TEXT, created_at INTEGER NOT NULL
);
CREATE INDEX messages_chat ON messages (chat_id, id);
CREATE INDEX messages_task ON messages (task_id);
CREATE INDEX messages_content ON messages (content_id);

CREATE TABLE jobs (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  agent_id TEXT NOT NULL REFERENCES agents(id), chat_id TEXT REFERENCES chats(id),
  name TEXT NOT NULL, ask TEXT NOT NULL,
  rule TEXT NOT NULL,                -- five-part time rule
  watch TEXT NOT NULL DEFAULT '',    -- address or file to watch, empty for a plain job
  watch_part TEXT NOT NULL DEFAULT '', last_value_hash TEXT NOT NULL DEFAULT '',
  if_missed TEXT NOT NULL DEFAULT 'run_late' CHECK (if_missed IN ('run_late','skip')),
  cost_limit INTEGER NOT NULL, next_run_at INTEGER, last_run_at INTEGER,
  last_problem TEXT NOT NULL DEFAULT '',
  paused INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, removed_at INTEGER
);
CREATE INDEX jobs_next ON jobs (next_run_at);

CREATE TABLE tasks (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  chat_id TEXT REFERENCES chats(id), job_id TEXT REFERENCES jobs(id),
  parent_id TEXT REFERENCES tasks(id),       -- set when another agent asked for it
  parent_step TEXT NOT NULL DEFAULT '',      -- the step of the parent that waits for it
  opening_id TEXT REFERENCES content(id) ON DELETE SET NULL, -- the fixed beginning of its model requests
  replay_of TEXT REFERENCES tasks(id), replay TEXT NOT NULL DEFAULT '',  -- JSON: changed prompt or model
  title TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('queued','working','waiting','finished')),
  outcome TEXT CHECK (outcome IN ('done','partly_done','failed','stopped')),
  reason TEXT NOT NULL DEFAULT '',
  marked INTEGER NOT NULL DEFAULT 0, read_private INTEGER NOT NULL DEFAULT 0,
  settings_version INTEGER NOT NULL, cost_limit INTEGER NOT NULL,
  cost INTEGER NOT NULL DEFAULT 0, price_known INTEGER NOT NULL DEFAULT 1,
  saved_case INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, finished_at INTEGER,
  CHECK ((state = 'finished') = (outcome IS NOT NULL))
);
CREATE INDEX tasks_recent ON tasks (person_id, updated_at DESC);
CREATE INDEX tasks_open ON tasks (state) WHERE state <> 'finished';
CREATE INDEX tasks_parent ON tasks (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX tasks_opening ON tasks (opening_id);
CREATE INDEX tasks_job ON tasks (job_id) WHERE job_id IS NOT NULL;

CREATE TABLE steps (
  id TEXT PRIMARY KEY, task_id TEXT NOT NULL REFERENCES tasks(id),
  position INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model','action','question')),
  name TEXT NOT NULL,                -- model name or ability name
  call_id TEXT NOT NULL DEFAULT '',  -- the model's own name for this request
  action_kind TEXT CHECK (action_kind IN ('look','undoable','careful','never')),
  state TEXT NOT NULL CHECK (state IN
    ('proposed','waiting','starting','done','failed','refused','unknown')),
  proof TEXT CHECK (proof IN
    ('checked','confirmed','not_checked','did_not_work','unknown')),
  reason TEXT,                       -- error code, never free text
  rule TEXT NOT NULL DEFAULT '',     -- which rule allowed, asked or refused
  destination TEXT,                  -- company or host that received data
  repeat_key TEXT NOT NULL UNIQUE,
  input_id TEXT REFERENCES content(id) ON DELETE SET NULL,
  output_id TEXT REFERENCES content(id) ON DELETE SET NULL,
  undo_ref TEXT, undone_at INTEGER,
  tokens_in INTEGER, tokens_reused INTEGER, tokens_out INTEGER,
  cost INTEGER NOT NULL DEFAULT 0,
  started_at INTEGER, finished_at INTEGER,
  UNIQUE (task_id, position)
);
CREATE INDEX steps_input ON steps (input_id);
CREATE INDEX steps_output ON steps (output_id);

CREATE TABLE approvals (
  id TEXT PRIMARY KEY, step_id TEXT NOT NULL REFERENCES steps(id),
  person_id TEXT NOT NULL REFERENCES people(id),
  action_fingerprint TEXT NOT NULL, card_id TEXT REFERENCES content(id) ON DELETE SET NULL,
  answer TEXT CHECK (answer IN ('yes','yes_task','no','change','expired')),
  change_id TEXT REFERENCES content(id) ON DELETE SET NULL,
  answered_by TEXT REFERENCES people(id), answered_on TEXT,
  asked_at INTEGER NOT NULL, expires_at INTEGER NOT NULL, answered_at INTEGER
);
CREATE INDEX approvals_open ON approvals (person_id) WHERE answer IS NULL;
CREATE INDEX approvals_step ON approvals (step_id);
CREATE INDEX approvals_card ON approvals (card_id);
CREATE INDEX approvals_change ON approvals (change_id);

CREATE TABLE permissions (           -- a standing yes for one repeated action
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  ability TEXT NOT NULL, destination TEXT NOT NULL, job_id TEXT REFERENCES jobs(id),
  per_day INTEGER NOT NULL, until INTEGER NOT NULL,
  created_at INTEGER NOT NULL, revoked_at INTEGER
);

CREATE TABLE folders (               -- folders a person lets agents use
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  path TEXT NOT NULL, can_change INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL, UNIQUE (person_id, path)
);

CREATE TABLE spending (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  task_id TEXT REFERENCES tasks(id), step_id TEXT REFERENCES steps(id),
  month TEXT NOT NULL, day TEXT NOT NULL, model TEXT NOT NULL DEFAULT '',
  reserved INTEGER NOT NULL, actual INTEGER, created_at INTEGER NOT NULL
);
CREATE INDEX spending_month ON spending (month, person_id, actual, reserved);
CREATE INDEX spending_task ON spending (task_id);

CREATE TABLE memories (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  agent_id TEXT NOT NULL DEFAULT '', -- empty when every agent may use it
  fact TEXT NOT NULL, state TEXT NOT NULL CHECK (state IN ('suggested','accepted')),
  origin TEXT NOT NULL CHECK (origin IN ('owner','helper','outside')),
  source_task_id TEXT REFERENCES tasks(id),
  conflicts_with TEXT REFERENCES memories(id) ON DELETE SET NULL,
  created_at INTEGER NOT NULL, accepted_at INTEGER, expires_at INTEGER
);
CREATE INDEX memories_person ON memories (person_id, state);

CREATE TABLE connections (           -- outside services, through MCP
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  name TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('address','program')),
  address TEXT NOT NULL DEFAULT '', program TEXT NOT NULL DEFAULT '[]', -- JSON list: program and its arguments
  variables TEXT NOT NULL DEFAULT '{}',  -- JSON: variable name to key name
  sign_in TEXT NOT NULL DEFAULT 'none' CHECK (sign_in IN ('none','key','oauth')),
  key TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1, problem TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL, UNIQUE (person_id, name)
);

CREATE TABLE abilities (             -- reviewed abilities of each connection
  connection_id TEXT NOT NULL REFERENCES connections(id) ON DELETE CASCADE, name TEXT NOT NULL,
  about TEXT NOT NULL DEFAULT '', input_schema TEXT NOT NULL, definition_hash TEXT NOT NULL,
  action_kind TEXT NOT NULL CHECK (action_kind IN ('look','undoable','careful','never')),
  check_with TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 0,
  changed INTEGER NOT NULL DEFAULT 0, reviewed_at INTEGER,
  PRIMARY KEY (connection_id, name)
);

CREATE TABLE plugins (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  name TEXT NOT NULL UNIQUE, version TEXT NOT NULL, manifest TEXT NOT NULL,
  hash TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 0, installed_at INTEGER NOT NULL
);

CREATE TABLE recipes (               -- ready-made requests
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  name TEXT NOT NULL, ask TEXT NOT NULL, source TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
);

CREATE TABLE outbox (
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  channel TEXT NOT NULL, address TEXT NOT NULL,
  content_id TEXT NOT NULL REFERENCES content(id) ON DELETE CASCADE,
  approval_id TEXT, message_id TEXT, task_id TEXT, urgent INTEGER NOT NULL DEFAULT 0,
  attempts INTEGER NOT NULL DEFAULT 0, not_before INTEGER NOT NULL DEFAULT 0,
  sending_at INTEGER, sent_at INTEGER, external_id TEXT, created_at INTEGER NOT NULL
);
CREATE INDEX outbox_open ON outbox (sent_at, not_before);

CREATE TABLE model_tests (           -- what each AI model was found able to do
  model TEXT PRIMARY KEY,            -- hash of its settings, so a change needs a new test
  result TEXT NOT NULL, tested_at INTEGER NOT NULL
);

CREATE TABLE marks (                 -- small values the program remembers
  name TEXT PRIMARY KEY, value TEXT NOT NULL
);

-- sqlite only
CREATE VIRTUAL TABLE search USING fts5 (
  body, kind UNINDEXED, ref_id UNINDEXED, person_id UNINDEXED,
  tokenize = "unicode61 remove_diacritics 0 categories 'L* N* Co Mn Mc'"
);
INSERT INTO search (search, rank) VALUES ('secure-delete', 1);
-- postgres only
CREATE TABLE search (
  words TEXT[] NOT NULL, body TEXT NOT NULL, kind TEXT NOT NULL, ref_id TEXT PRIMARY KEY, person_id TEXT NOT NULL
);
CREATE INDEX search_words ON search USING gin (words);
-- both

CREATE TABLE history (               -- append-only
  number INTEGER PRIMARY KEY, at INTEGER NOT NULL,
  person_id TEXT NOT NULL, task_id TEXT, step_id TEXT,
  event TEXT NOT NULL, facts TEXT NOT NULL,   -- JSON of codes, ids and numbers
  content_fingerprint TEXT,
  previous_hash TEXT NOT NULL, hash TEXT NOT NULL UNIQUE
);
-- sqlite only
CREATE TRIGGER history_no_update BEFORE UPDATE ON history
  BEGIN SELECT RAISE(ABORT, 'history is append-only'); END;
CREATE TRIGGER history_no_delete BEFORE DELETE ON history
  BEGIN SELECT RAISE(ABORT, 'history is append-only'); END;
-- postgres only
CREATE FUNCTION history_is_append_only() RETURNS trigger LANGUAGE plpgsql AS
  $$ BEGIN RAISE EXCEPTION 'history is append-only'; END $$;
CREATE TRIGGER history_no_change BEFORE UPDATE OR DELETE OR TRUNCATE ON history
  FOR EACH STATEMENT EXECUTE FUNCTION history_is_append_only();
-- both
