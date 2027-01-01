-- Skills, thinking, and choices for one chat.

CREATE TABLE skills (                -- written ways of doing a kind of work
  id TEXT PRIMARY KEY, person_id TEXT NOT NULL REFERENCES people(id),
  name TEXT NOT NULL,                -- small letters and dashes, also typed as /name
  about TEXT NOT NULL,               -- when it is useful: the only part every request holds
  body TEXT NOT NULL,
  files TEXT NOT NULL DEFAULT '[]',  -- JSON list of {name, text}
  needs TEXT NOT NULL DEFAULT '[]',  -- JSON list of tools it was written for
  use_when TEXT NOT NULL DEFAULT 'auto' CHECK (use_when IN ('auto','asked')),
  everyone INTEGER NOT NULL DEFAULT 1, -- 1: every agent has it, unless skill_choices says no
  shared INTEGER NOT NULL DEFAULT 0, -- 1 lets every person use it
  state TEXT NOT NULL CHECK (state IN ('on','off','suggested')),
  origin TEXT NOT NULL CHECK (origin IN ('owner','helper','outside')),
  source TEXT NOT NULL DEFAULT '',   -- the address it came from, or plugin:name
  source_task_id TEXT REFERENCES tasks(id),
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX skills_person ON skills (person_id, name);

CREATE TABLE skill_versions (
  skill_id TEXT NOT NULL REFERENCES skills(id) ON DELETE CASCADE, number INTEGER NOT NULL,
  body TEXT NOT NULL, saved_by TEXT NOT NULL, saved_at INTEGER NOT NULL,
  PRIMARY KEY (skill_id, number)
);

CREATE TABLE skill_choices (         -- what one person chose for a skill, for one agent or for all
  person_id TEXT NOT NULL REFERENCES people(id),
  skill_id TEXT NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
  agent_id TEXT NOT NULL DEFAULT '', allowed INTEGER NOT NULL,
  PRIMARY KEY (person_id, skill_id, agent_id)
);

ALTER TABLE agents ADD COLUMN thinking TEXT NOT NULL DEFAULT '';
ALTER TABLE chats ADD COLUMN options TEXT NOT NULL DEFAULT '{}';
ALTER TABLE chats ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chats ADD COLUMN removed_at INTEGER;
ALTER TABLE tasks ADD COLUMN skill TEXT NOT NULL DEFAULT '';
