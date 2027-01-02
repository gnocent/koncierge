package store

// metaSchema is meta.db. Times are UTC milliseconds.
var metaSchema = []string{`
CREATE TABLE user (
  name          TEXT PRIMARY KEY,
  role          TEXT NOT NULL,              -- reader, operator
  source        TEXT NOT NULL,              -- local, ldap
  password      TEXT,                       -- argon2id hash (local accounts)
  created_ms    INTEGER NOT NULL,
  last_login_ms INTEGER,
  prefs         TEXT                        -- JSON: lang, theme
);
CREATE TABLE session (
  token_hash   TEXT PRIMARY KEY,            -- sha256 of the cookie value
  user_name    TEXT NOT NULL,
  csrf         TEXT NOT NULL,
  created_ms   INTEGER NOT NULL,
  last_seen_ms INTEGER NOT NULL,            -- idle timeout counts from here
  expires_ms   INTEGER NOT NULL             -- absolute end, whatever the activity
);
CREATE INDEX session_user ON session (user_name);
CREATE TABLE audit (
  id      INTEGER PRIMARY KEY,
  ts      INTEGER NOT NULL,
  actor   TEXT NOT NULL,
  action  TEXT NOT NULL,                    -- login, user.add, topic.create, ...
  target  TEXT,
  details TEXT                              -- JSON
);
CREATE INDEX audit_ts ON audit (ts);
`, `
CREATE TABLE alert (
  cluster  TEXT NOT NULL,
  id       TEXT NOT NULL,                   -- the id of the problem
  kind     TEXT NOT NULL,
  severity TEXT NOT NULL,
  subject  TEXT NOT NULL DEFAULT '',
  items    TEXT,                            -- JSON: the objects
  total    INTEGER NOT NULL DEFAULT 0,
  since    INTEGER NOT NULL,                -- first seen
  notified INTEGER NOT NULL DEFAULT 0,      -- when its start was sent
  gone     INTEGER NOT NULL DEFAULT 0,      -- first seen absent
  PRIMARY KEY (cluster, id)
);
CREATE TABLE alert_silence (
  id      INTEGER PRIMARY KEY,
  cluster TEXT NOT NULL,
  object  TEXT NOT NULL DEFAULT '',         -- a kind or an object; empty: the cluster
  until   INTEGER NOT NULL,
  author  TEXT NOT NULL,
  reason  TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL
);
CREATE TABLE alert_outbox (
  id      INTEGER PRIMARY KEY,
  channel TEXT NOT NULL,                    -- webhook, mail
  payload TEXT NOT NULL,                    -- JSON: the notification
  tries   INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL
);
`, `
ALTER TABLE alert ADD COLUMN told TEXT;     -- JSON: what the notifications said
ALTER TABLE alert ADD COLUMN worse INTEGER NOT NULL DEFAULT 0; -- since when it shows more than that
UPDATE alert SET told = json_object('severity', severity, 'total', total, 'items', json(items)) WHERE notified != 0;
`, `
CREATE TABLE move_job (
  id       INTEGER PRIMARY KEY,
  cluster  TEXT NOT NULL,
  kind     TEXT NOT NULL,                   -- the action that started it
  target   TEXT NOT NULL,
  actor    TEXT NOT NULL,
  state    TEXT NOT NULL,                   -- running, paused, cancelling, finishing, done, cancelled
  reason   TEXT NOT NULL DEFAULT '',        -- why it paused, or the last error
  rate     INTEGER NOT NULL,                -- throttle, bytes per second
  brokers  TEXT NOT NULL,                   -- JSON: the brokers alive when it started or resumed
  low_isr  TEXT NOT NULL,                   -- JSON: the partitions under their minimum then
  created  INTEGER NOT NULL,
  updated  INTEGER NOT NULL,
  ended    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX move_job_cluster ON move_job (cluster, id);
CREATE TABLE move_item (
  job       INTEGER NOT NULL,
  topic     TEXT NOT NULL,
  partition INTEGER NOT NULL,
  before    TEXT NOT NULL,                  -- JSON: the replicas
  after     TEXT NOT NULL,
  bytes     INTEGER NOT NULL,
  state     TEXT NOT NULL,                  -- pending, moving, done, failed, cancelled
  error     TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (job, topic, partition)
) WITHOUT ROWID;
`, `
-- The failure domain above the machine is the rack, whatever it stands for:
-- the kinds that called it a datacenter take its name, in the alerts, their ids
-- (kind, or kind:subject), the silences and the notifications waiting. The
-- audit trail keeps what was written.
UPDATE alert SET kind = 'rack_lost', id = 'rack_lost' || substr(id, 16) WHERE kind = 'datacenter_lost';
UPDATE alert SET kind = 'exposed_rack', id = 'exposed_rack' || substr(id, 19) WHERE kind = 'exposed_datacenter';
UPDATE alert_silence SET object = 'rack_lost' WHERE object = 'datacenter_lost';
UPDATE alert_silence SET object = 'exposed_rack' WHERE object = 'exposed_datacenter';
UPDATE alert_outbox SET payload = json_set(payload, '$.kind', 'rack_lost', '$.id', 'rack_lost' || substr(json_extract(payload, '$.id'), 16))
  WHERE json_extract(payload, '$.kind') = 'datacenter_lost';
UPDATE alert_outbox SET payload = json_set(payload, '$.kind', 'exposed_rack', '$.id', 'exposed_rack' || substr(json_extract(payload, '$.id'), 19))
  WHERE json_extract(payload, '$.kind') = 'exposed_datacenter';
`, `
CREATE TABLE api_token (
  id           INTEGER PRIMARY KEY,
  token_hash   TEXT NOT NULL UNIQUE,        -- sha256 of the token, never the token
  user_name    TEXT NOT NULL,
  name         TEXT NOT NULL,               -- what the person calls it
  created_ms   INTEGER NOT NULL,
  last_used_ms INTEGER NOT NULL DEFAULT 0,
  expires_ms   INTEGER NOT NULL
);
CREATE INDEX api_token_user ON api_token (user_name);
`, `
-- A notification waits for the earlier ones of its alert on its channel: the
-- outbox is searched by alert, not read whole for each one.
CREATE INDEX IF NOT EXISTS alert_outbox_alert ON alert_outbox (channel, json_extract(payload, '$.cluster'), json_extract(payload, '$.id'));
`, `
-- The phases of the alerts, whether or not a channel is configured: the outbox
-- forgets a notification once it is sent, and the export reads them from here.
CREATE TABLE alert_event (
  id      INTEGER PRIMARY KEY,
  ts      INTEGER NOT NULL,
  cluster TEXT NOT NULL,
  payload TEXT NOT NULL                     -- JSON: the notification
);
CREATE INDEX alert_event_ts ON alert_event (ts);
-- Where each target of the export stands in each stream of events.
CREATE TABLE export_cursor (
  target TEXT NOT NULL,                     -- otlp, elastic
  stream TEXT NOT NULL,                     -- history/<cluster>, audit, alert
  ts     INTEGER NOT NULL,                  -- 0 for the streams that count by id
  id     INTEGER NOT NULL,
  PRIMARY KEY (target, stream)
) WITHOUT ROWID;
`, `
-- What is known of an alert when it is confirmed (JSON: the diagnosis), and what
-- the assistant said of it afterwards (JSON: the comment).
ALTER TABLE alert ADD COLUMN diagnosis TEXT;
ALTER TABLE alert ADD COLUMN comment TEXT;
`, `
-- The ids of the audit trail and of the phases of the alerts never start again.
-- With a plain INTEGER PRIMARY KEY, a table that retention empties gives the id 1
-- to its next row: the export, which follows these tables by id, would skip those
-- rows or take them for ones it sent, since the id of an event is made of it.
-- AUTOINCREMENT keeps the last id given, and the rows keep theirs.
CREATE TABLE audit_new (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  ts      INTEGER NOT NULL,
  actor   TEXT NOT NULL,
  action  TEXT NOT NULL,                    -- login, user.add, topic.create, ...
  target  TEXT,
  details TEXT                              -- JSON
);
INSERT INTO audit_new(id, ts, actor, action, target, details) SELECT id, ts, actor, action, target, details FROM audit;
DROP TABLE audit;
ALTER TABLE audit_new RENAME TO audit;
CREATE INDEX audit_ts ON audit (ts);
CREATE TABLE alert_event_new (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  ts      INTEGER NOT NULL,
  cluster TEXT NOT NULL,
  payload TEXT NOT NULL                     -- JSON: the notification
);
INSERT INTO alert_event_new(id, ts, cluster, payload) SELECT id, ts, cluster, payload FROM alert_event;
DROP TABLE alert_event;
ALTER TABLE alert_event_new RENAME TO alert_event;
CREATE INDEX alert_event_ts ON alert_event (ts);
`, `
-- A role on each cluster that has its own: the overrides of a local account, the
-- roles that the groups of a directory account gave at its last login. The role
-- of the account (user.role) is the one of the other clusters, and it may be
-- none too: no role at all there.
CREATE TABLE user_cluster_role (
  name    TEXT NOT NULL,
  cluster TEXT NOT NULL,
  role    TEXT NOT NULL,                    -- reader, operator, none
  PRIMARY KEY (name, cluster)
) WITHOUT ROWID;
`, `
-- What people say of a topic that the cluster does not: a description and tags,
-- kept by cluster and topic name. The entry of a topic that is gone stays, as an
-- orphan, until someone empties it.
CREATE TABLE topic_catalog (
  cluster     TEXT NOT NULL,
  topic       TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  tags        TEXT NOT NULL DEFAULT '[]',   -- JSON: the tags, sorted
  author      TEXT NOT NULL,                -- who saved it last
  updated_ms  INTEGER NOT NULL,
  PRIMARY KEY (cluster, topic)
) WITHOUT ROWID;
`, `
-- The replays of a topic: a range of messages produced again, partition by
-- partition, in lots. A lot is acknowledged by Kafka before next_offset moves past
-- it, so a job that stops resumes there; a lot in flight at the stop may be
-- produced twice.
CREATE TABLE replay_job (
  id      INTEGER PRIMARY KEY,
  cluster TEXT NOT NULL,
  actor   TEXT NOT NULL,
  source  TEXT NOT NULL,                    -- the topic read
  target  TEXT NOT NULL,                    -- the topic written
  spec    TEXT NOT NULL,                    -- JSON: the filters, and whether the partitions are kept
  state   TEXT NOT NULL,                    -- running, paused, done, cancelled
  reason  TEXT NOT NULL DEFAULT '',         -- why it paused, or the last error
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL,
  ended   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX replay_job_cluster ON replay_job (cluster, id);
CREATE TABLE replay_item (
  job          INTEGER NOT NULL,
  partition    INTEGER NOT NULL,            -- of the source
  from_offset  INTEGER NOT NULL,            -- first offset of the range
  until_offset INTEGER NOT NULL,            -- the range stops before it, fixed by the plan
  next_offset  INTEGER NOT NULL,            -- first offset not yet acknowledged
  messages     INTEGER NOT NULL,            -- counted by the plan, after the filters
  bytes        INTEGER NOT NULL,
  silent       INTEGER NOT NULL DEFAULT 0,  -- the plan read it up to a silence before the end of the range
  done_messages INTEGER NOT NULL DEFAULT 0,
  done_bytes   INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (job, partition)
) WITHOUT ROWID;
`, `
-- A replay no longer takes a silence of its read for the end of a partition (the plan
-- counted none), and says what the retention of the topic took from it while it waited:
-- the offsets below the start of the log, never read, which the target does not have.
ALTER TABLE replay_item DROP COLUMN silent;
ALTER TABLE replay_item ADD COLUMN lost INTEGER NOT NULL DEFAULT 0;
`, `
-- How far a job went with a partition: 0 nothing, 1 the throttle of its topic written (or
-- perhaps), 2 its move sent (or perhaps). A job cancelled leaves alone the partition it never
-- sent, and takes the throttle off the topics it set, not those it was refused. The jobs of
-- before are taken to have gone all the way, as they were treated.
ALTER TABLE move_item ADD COLUMN reached INTEGER NOT NULL DEFAULT 0;
UPDATE move_item SET reached = 2;
`, `
-- The notes of the organisation: what people know and write down, in Markdown, kept as
-- written (the interface never turns it into HTML). A note is general (no cluster, no
-- team), or about one team, or about one cluster: never both.
CREATE TABLE org_note (
  id         INTEGER PRIMARY KEY,
  title      TEXT NOT NULL,
  keywords   TEXT NOT NULL DEFAULT '[]',    -- JSON: the keywords, lower case, in the order written
  body       TEXT NOT NULL DEFAULT '',      -- Markdown, 16 KiB at most (checked by the routes)
  cluster    TEXT NOT NULL DEFAULT '',      -- the cluster it is about, empty: none
  team       TEXT NOT NULL DEFAULT '',      -- the team it is about, empty: none
  author     TEXT NOT NULL,                 -- who saved it last
  created_ms INTEGER NOT NULL,
  updated_ms INTEGER NOT NULL,
  CHECK (cluster = '' OR team = '')
);
CREATE INDEX org_note_cluster ON org_note (cluster);
`, `
-- Whether the groups of a directory account exempt it from the masking of messages at the last
-- answer of the directory, kept like its roles: served between two checks, and through an
-- outage of the directory. The accounts named in the configuration are not recorded here:
-- they are read from the configuration at each request.
ALTER TABLE user ADD COLUMN unmasked INTEGER NOT NULL DEFAULT 0;
`, `
-- The requests for the approval of an action: what an operator asked, which waits for the
-- agreement of a second one (actions.approval). The request is the normalised body of the action,
-- never the raw one: the password of an account is not in it. What a request carries that must
-- not outlive it (the content of a message to produce, the derived key of an account) is erased
-- when it leaves "pending". A request is decided once, and expires after 24 hours.
CREATE TABLE approval_request (
  id              INTEGER PRIMARY KEY,
  cluster         TEXT NOT NULL,
  kind            TEXT NOT NULL,                  -- the kind of the action: topic.delete...
  target          TEXT NOT NULL,                  -- what it acts on, as its preview names it
  request         TEXT NOT NULL,                  -- JSON: the normalised action
  preview         TEXT NOT NULL,                  -- JSON: the preview when it was asked, for the display
  destructive     INTEGER NOT NULL,
  confirm         TEXT NOT NULL DEFAULT '',       -- the name to type again
  author          TEXT NOT NULL,
  reason          TEXT NOT NULL DEFAULT '',       -- why, one line of 200 characters at most
  state           TEXT NOT NULL,                  -- pending, executed, failed, refused, withdrawn, expired
  created_ms      INTEGER NOT NULL,
  expires_ms      INTEGER NOT NULL,               -- created_ms + 24 h
  decided_by      TEXT NOT NULL DEFAULT '',
  decided_ms      INTEGER NOT NULL DEFAULT 0,
  decision_reason TEXT NOT NULL DEFAULT '',
  result          TEXT NOT NULL DEFAULT ''        -- JSON, short, or the message of an error
);
CREATE INDEX approval_request_cluster ON approval_request (cluster, state, id);
`, `
-- The derived key of a SCRAM account that a request asks for (salt and salted password, JSON):
-- it is enough to sign in with, so it is a secret. Kept while the request waits, and emptied by
-- every way out of "pending". Read apart from the request, never listed.
ALTER TABLE approval_request ADD COLUMN secret TEXT NOT NULL DEFAULT '';
`, `
-- Whether the author of a request read the masked fields in the clear when they made it (the
-- exemption from the masking): what a request shows or copies in the clear to its approver stops
-- there. Set by the server, never by the client; a request made before it is masked.
ALTER TABLE approval_request ADD COLUMN author_unmasked INTEGER NOT NULL DEFAULT 0;
`, `
-- The cluster that a replay writes to when it is not the one it reads (the cluster of the job is
-- the source): empty is the same cluster, which is what every job of before did.
ALTER TABLE replay_job ADD COLUMN target_cluster TEXT NOT NULL DEFAULT '';
`, `
-- What each event of the journal woke among the rules of alerts.events: the rule, and the channels
-- the notification went to, written with it (a rule that sees an event twice is told once). The
-- journal screen marks the event with it, and the replay of the rules counts from it. Dated by the
-- event, so that it goes when the journal forgets the week of the event.
CREATE TABLE event_notified (
  cluster  TEXT NOT NULL,
  ts       INTEGER NOT NULL,                  -- ts_hi of the event
  event_id INTEGER NOT NULL,                  -- its id, with ts what orders the journal
  rule     TEXT NOT NULL,
  channels TEXT NOT NULL,                     -- JSON: the channels the notification was queued to
  at       INTEGER NOT NULL,                  -- when it was queued, ms
  PRIMARY KEY (cluster, ts, event_id, rule)
) WITHOUT ROWID;
`, `
-- What the journal screen needs to put a mark on a line that sums up events (a line is one type, and
-- one kind of date): the type of the event, and whether it carries its own date (ts_lo = ts_hi).
ALTER TABLE event_notified ADD COLUMN type TEXT NOT NULL DEFAULT '';
ALTER TABLE event_notified ADD COLUMN own INTEGER NOT NULL DEFAULT 0;
`, `
-- The versions of the settings kept in the database: the text of the YAML as it was saved (never a
-- structure written back, so that no secret is in it), one row per save, the current version being
-- the highest id. A rollback is a new row that copies an old one: nothing is rewritten or erased.
-- It lives here, next to the audit trail, so that a version and its audit line share a transaction.
CREATE TABLE setting_version (
  id        INTEGER PRIMARY KEY,
  ts        INTEGER NOT NULL,                 -- when it was saved, ms
  actor     TEXT NOT NULL,                    -- who saved it ("system" for a migration)
  source    TEXT NOT NULL,                    -- ui, import, rollback, migration
  parent    INTEGER,                          -- the version it was made from, null for the first
  yaml      TEXT NOT NULL,                    -- the document, as written
  sha       TEXT NOT NULL,                    -- hash of the document
  comment   TEXT NOT NULL DEFAULT '',
  confirmed INTEGER NOT NULL DEFAULT 0        -- the server started with it and accepted it
);
`, `
-- The platform accesses: one secret for a shared agent that asks, on each request of the MCP server,
-- for the account of a person (delegation of trust). Only the hash of the secret is kept. groups is
-- the JSON list of the directory groups (DNs) that the access may represent: a person in none of them
-- is refused. allowed_ips is the JSON list of the addresses and CIDR prefixes (IPv4 and IPv6) that
-- the secret may be presented from, never empty: from any other address it is refused as unknown.
-- A revoked access is deleted; the audit trail remembers it.
CREATE TABLE platform_access (
  id           INTEGER PRIMARY KEY,
  secret_hash  TEXT NOT NULL UNIQUE,        -- sha256 of the secret, never the secret
  name         TEXT NOT NULL UNIQUE,
  groups       TEXT NOT NULL,               -- JSON list of group DNs, never empty
  allowed_ips  TEXT NOT NULL,               -- JSON list of addresses and CIDR prefixes, never empty
  created_ms   INTEGER NOT NULL,
  created_by   TEXT NOT NULL,
  last_used_ms INTEGER NOT NULL DEFAULT 0
);
`, `
-- A server secret that the database keeps for the server's own use (the key that signs what the server
-- hands out and the fingerprint of a plan that holds content): made at the first use, from random bytes.
CREATE TABLE server_secret (
  name  TEXT PRIMARY KEY,
  value BLOB NOT NULL
) WITHOUT ROWID;
-- The execution tokens that a gesture of messages has consumed: the token is consumed with the entry
-- of the journal that precedes the writing, in one transaction, so that a plan runs once. Only the hash
-- of the token is kept. state is started (the writing began, no result is known), done (result is the
-- answer), failed (nothing was written, result is the error) or unknown (the result is not known).
CREATE TABLE exec_token (
  id         TEXT PRIMARY KEY,                -- sha256 of the token
  cluster    TEXT NOT NULL,
  actor      TEXT NOT NULL,
  audit_id   INTEGER NOT NULL,                -- the entry of the journal that the run completes
  state      TEXT NOT NULL,
  result     TEXT NOT NULL DEFAULT '',
  created_ms INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX exec_token_created ON exec_token (created_ms);
`, `
-- The mark "critical" that an operator puts on a topic or a group, by cluster, kind (topic or group) and
-- name: the row is the mark. Nothing of it is written to Kafka. The mark of an object that is gone stays,
-- as an orphan, until someone removes it.
CREATE TABLE critical_mark (
  cluster    TEXT NOT NULL,
  kind       TEXT NOT NULL CHECK (kind IN ('topic', 'group')),
  name       TEXT NOT NULL,
  author     TEXT NOT NULL,                 -- who put it
  updated_ms INTEGER NOT NULL,
  PRIMARY KEY (cluster, kind, name)
) WITHOUT ROWID;
`, `
-- One opening of an alert, kept 365 days after it closed: what the page of the alerts follows. alert is
-- the id of the problem (alert.id); a closed episode keeps the objects, the diagnosis and the comment
-- that the live row held, which is deleted with the end. closed_ms 0: still going on. total_peak is
-- the biggest count of objects it had. notified_ms 0: nothing was sent (a silence, or no channel).
CREATE TABLE alert_episode (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  cluster     TEXT NOT NULL,
  alert       TEXT NOT NULL,
  kind        TEXT NOT NULL,
  severity    TEXT NOT NULL,                -- the worst it reached
  subject     TEXT NOT NULL DEFAULT '',
  items       TEXT,                         -- JSON; live: read from alert; frozen at the close
  total       INTEGER NOT NULL DEFAULT 0,   -- at the close
  total_peak  INTEGER NOT NULL DEFAULT 0,
  diagnosis   TEXT,                         -- copied at the close
  comment     TEXT,                         -- copied at the close
  opened_ms   INTEGER NOT NULL,
  notified_ms INTEGER NOT NULL DEFAULT 0,
  closed_ms   INTEGER NOT NULL DEFAULT 0,
  taken_by    TEXT NOT NULL DEFAULT '',
  taken_ms    INTEGER NOT NULL DEFAULT 0,
  taken_note  TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX alert_episode_open ON alert_episode (cluster, alert) WHERE closed_ms = 0;
CREATE INDEX alert_episode_closed ON alert_episode (cluster, closed_ms);
-- The first time a person opened the detail of an episode.
CREATE TABLE alert_seen (
  episode   INTEGER NOT NULL,
  user_name TEXT NOT NULL,
  at_ms     INTEGER NOT NULL,
  PRIMARY KEY (episode, user_name)
) WITHOUT ROWID;
-- What a channel received of an episode: base of the reminders and of the state of a channel.
CREATE TABLE alert_delivery (
  episode     INTEGER NOT NULL,
  channel     TEXT NOT NULL,
  first_ms    INTEGER NOT NULL DEFAULT 0,   -- first successful send; 0: never received
  last_ms     INTEGER NOT NULL DEFAULT 0,   -- last successful send, a reminder included
  sent        INTEGER NOT NULL DEFAULT 0,   -- successful sends, every phase
  reminders   INTEGER NOT NULL DEFAULT 0,   -- successful reminders that named the episode
  error_class TEXT NOT NULL DEFAULT '',     -- classed reason of the last failure, empty after a success
  error_ms    INTEGER NOT NULL DEFAULT 0,   -- start of the run of failures in progress
  PRIMARY KEY (episode, channel)
) WITHOUT ROWID;
`, `
-- v30, F1: what a rebalance asked (scope, criteria, ceilings, avoided brokers, throttle), to prepare the next plan and its summary; '' for the others.
ALTER TABLE move_job ADD COLUMN request TEXT NOT NULL DEFAULT '';
-- 1 when the plan stopped at the ceiling of partitions of a plan.
ALTER TABLE move_job ADD COLUMN partial INTEGER NOT NULL DEFAULT 0;
-- The duration the preview estimated, in seconds: low bound, high bound (0: none said).
ALTER TABLE move_job ADD COLUMN estimate_low_s INTEGER NOT NULL DEFAULT 0;
ALTER TABLE move_job ADD COLUMN estimate_high_s INTEGER NOT NULL DEFAULT 0;
-- One reading of a job for each new reading of the sizes of the replicas (Topology.LogDirsAt).
CREATE TABLE move_sample (
  job       INTEGER NOT NULL,
  at_ms     INTEGER NOT NULL,               -- the date of the reading of the sizes, not of the capture
  copied    INTEGER NOT NULL,               -- bytes copied so far: done partitions, and the replicas being copied
  running   INTEGER NOT NULL,               -- 0: the job was paused (Kafka finishes what was sent)
  receivers INTEGER NOT NULL,               -- brokers receiving a replica of a partition in progress
  muted     INTEGER NOT NULL DEFAULT 0,     -- of them, brokers set aside by the collection: their sizes are those of before the silence
  rate      INTEGER NOT NULL,               -- throttle of the job then, bytes per second and per broker; 0: copies nothing
  PRIMARY KEY (job, at_ms)
) WITHOUT ROWID;
`, `
-- How an episode of an alert closed: empty when the problem was no longer there, rule_cut when its rule was
-- cut (taken out, or cut in the environment of the cluster) while it was going on: nothing was sent then,
-- not even its end.
ALTER TABLE alert_episode ADD COLUMN closed_by TEXT NOT NULL DEFAULT '';
`, `
-- The journal of audit read as one page for every cluster: the cluster and the subject of the target, and who asked, are
-- read from the entry itself (VIRTUAL: nothing is rewritten), and three indexes serve the filters by author, by cluster
-- and by requester. A target without a slash has no cluster.
ALTER TABLE audit ADD COLUMN cluster TEXT
  GENERATED ALWAYS AS (CASE WHEN instr(target, '/') > 0 THEN substr(target, 1, instr(target, '/') - 1) END) VIRTUAL;
ALTER TABLE audit ADD COLUMN subject TEXT
  GENERATED ALWAYS AS (CASE WHEN instr(target, '/') > 0 THEN substr(target, instr(target, '/') + 1) END) VIRTUAL;
ALTER TABLE audit ADD COLUMN requested_by TEXT
  GENERATED ALWAYS AS (CASE WHEN json_valid(details) THEN json_extract(details, '$.requested_by') END) VIRTUAL;
CREATE INDEX audit_actor ON audit (actor);
CREATE INDEX audit_cluster ON audit (cluster);
CREATE INDEX audit_requested ON audit (requested_by) WHERE requested_by IS NOT NULL;
`, `
-- v31, F1b: how many moves a broker takes at once, in each direction (5 until v30, written in the code).
ALTER TABLE move_job ADD COLUMN per_broker INTEGER NOT NULL DEFAULT 5;
-- What caused the pause in force, as JSON: the partitions newly under their minimum (50 at most, and how many), or the
-- partitions of the job that name the lost broker, by state; '' when the reason says it all.
ALTER TABLE move_job ADD COLUMN pause_detail TEXT NOT NULL DEFAULT '';
`, `
-- v31, F2: an operation declared on a cluster (a rolling restart, patches of the systems, an upgrade), followed unit by unit.
-- Nothing is written to the cluster: Koncierge reads the collection and does not send the alerts that the operation expects.
CREATE TABLE operation (
  id          INTEGER PRIMARY KEY,
  cluster     TEXT NOT NULL,
  kind        TEXT NOT NULL,              -- rolling_restart, system_patches, version_upgrade
  scope       TEXT NOT NULL,              -- JSON: the brokers resolved at the declaration, and the rack or machine named
  unit        TEXT NOT NULL,              -- broker, machine, rack
  parallel    INTEGER NOT NULL DEFAULT 1, -- 1, or 2 in the same rack
  start_ms    INTEGER NOT NULL,           -- planned start
  end_ms      INTEGER NOT NULL,           -- the deadline, judged by the clock
  started_ms  INTEGER NOT NULL DEFAULT 0, -- when it became active; 0: programmed
  ended_ms    INTEGER NOT NULL DEFAULT 0,
  ended_by    TEXT NOT NULL DEFAULT '',   -- person, deadline, cancelled
  author      TEXT NOT NULL,
  closer      TEXT NOT NULL DEFAULT '',
  note        TEXT NOT NULL DEFAULT '',
  before      TEXT NOT NULL DEFAULT '',   -- JSON: the state at the start (operations.Snapshot)
  expected    TEXT NOT NULL DEFAULT '',   -- JSON: the alerts it expected (id, kind, unit, from, to): nothing was sent for them
  report      TEXT NOT NULL DEFAULT '',   -- JSON: the report, frozen at the end
  created_ms  INTEGER NOT NULL
);
CREATE INDEX operation_cluster ON operation (cluster, start_ms);
CREATE TABLE operation_unit (
  operation  INTEGER NOT NULL,
  unit       TEXT NOT NULL,               -- the broker id, the machine or the rack
  state      TEXT NOT NULL,               -- pending, down, catching_up, checked, worse, marked
  down_ms    INTEGER NOT NULL DEFAULT 0,
  back_ms    INTEGER NOT NULL DEFAULT 0,
  synced_ms  INTEGER NOT NULL DEFAULT 0,  -- all its replicas back in the ISR
  restarts   INTEGER NOT NULL DEFAULT 0,
  deduced    INTEGER NOT NULL DEFAULT 0,  -- 1: deduced from its leaders and the ISR, not seen in a capture
  overlap    INTEGER NOT NULL DEFAULT 0,  -- 1: went down beyond the declared parallelism
  early      INTEGER NOT NULL DEFAULT 0,  -- 1: went down while the advice was to wait
  checks     TEXT NOT NULL DEFAULT '',    -- JSON: the check after the restart
  marked_by  TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (operation, unit)
) WITHOUT ROWID;
`, `
-- v32, F2b: what happened near an operation, without being part of it (JSON, operations.Around); '' until it is worked out.
ALTER TABLE operation ADD COLUMN around TEXT NOT NULL DEFAULT '';
-- A restart of a broker that no operation declared, with its check. The groups of restarts are made when they are read.
CREATE TABLE seen_restart (
  cluster   TEXT NOT NULL,
  broker    INTEGER NOT NULL,
  down_ms   INTEGER NOT NULL,
  back_ms   INTEGER NOT NULL DEFAULT 0,   -- 0: not back yet
  synced_ms INTEGER NOT NULL DEFAULT 0,
  deduced   INTEGER NOT NULL DEFAULT 0,   -- 1: too short for a capture (journal of the metadata, or leaders and ISR)
  state     TEXT NOT NULL,                -- down, catching_up, checked, worse, no_before, unsettled
  checks    TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (cluster, broker, down_ms)
) WITHOUT ROWID;
CREATE INDEX seen_restart_when ON seen_restart (cluster, down_ms);
`, `
-- v32, E3b: a log level of a Connect cluster changed for a while, and what Koncierge puts back.
CREATE TABLE connect_log (
  id           INTEGER PRIMARY KEY,
  cluster      TEXT NOT NULL,
  connect      TEXT NOT NULL,
  logger       TEXT NOT NULL,
  level        TEXT NOT NULL,                -- the level asked
  before       TEXT NOT NULL,                -- the effective level at the gesture
  addresses    TEXT NOT NULL,                -- hash of the sorted addresses of the Connect cluster (an address may hold credentials)
  children     TEXT NOT NULL DEFAULT '',     -- JSON: descendants whose level differed from their nearest ancestor {name: level}
  author       TEXT NOT NULL,
  audit        INTEGER NOT NULL,
  revert_audit INTEGER NOT NULL DEFAULT 0,   -- entry begun before the first write of the return
  from_ms      INTEGER NOT NULL,
  due_ms       INTEGER NOT NULL,
  state        TEXT NOT NULL,                -- preparing, running, done, changed, failed, abandoned
  ended_ms     INTEGER NOT NULL DEFAULT 0,
  tries        INTEGER NOT NULL DEFAULT 0,
  error        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX connect_log_running ON connect_log (cluster, connect, state);
`, `
-- v32, D3b: an alert linked to the root alert that it coincides with. alert.link is JSON (store.AlertLink); the episode keeps
-- the episode of its root, and how many of its objects touch the root, after it closed.
ALTER TABLE alert ADD COLUMN link TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_episode ADD COLUMN root INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_episode ADD COLUMN root_touch INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_episode ADD COLUMN root_of INTEGER NOT NULL DEFAULT 0;
`, `
-- v32, D3b: the episodes linked to a root are read by root (EpisodesLinkedTo).
CREATE INDEX alert_episode_root ON alert_episode (root);
`, `
-- v33, D3c: the cap of messages by hour of a channel. alert_outbox.held: the line is kept by the cap (next_at: the end of the hour);
-- alert_channel_hour: what a channel sent in an hour of the clock (hour_ms: its start), kept in the base so that a restart opens no new quota.
ALTER TABLE alert_outbox ADD COLUMN held INTEGER NOT NULL DEFAULT 0;
CREATE TABLE alert_channel_hour (channel TEXT NOT NULL, hour_ms INTEGER NOT NULL, sent INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (channel, hour_ms)) WITHOUT ROWID;
-- alert_outbox.fail_ms, fail_class: when a line (a digest) first failed and why, so that the channel is said to fail while it waits for a new try.
ALTER TABLE alert_outbox ADD COLUMN fail_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_outbox ADD COLUMN fail_class TEXT NOT NULL DEFAULT '';
-- the lines kept by the cap are found through this index, not by reading the queue.
CREATE INDEX alert_outbox_held ON alert_outbox (channel, next_at) WHERE held = 1;
`, `
-- v33, R33: the names of the levels already put back by the return of a temporary level (JSON list), kept after each write that
-- Connect accepted: a later try goes on after them (the 25 s of a turn do not cover 50 descendants).
ALTER TABLE connect_log ADD COLUMN rendered TEXT NOT NULL DEFAULT '';
`, `
-- v33, E4: the restorations that the positions showed, one line per receiving instance (internal/streams, restore.go). 50 per
-- application, purged after 365 days. verdict: open, kept, short, full_restart, topology, redeploy, no_sure_store, gap, silent.
CREATE TABLE streams_restore (
  id         INTEGER PRIMARY KEY,
  cluster    TEXT NOT NULL,
  app        TEXT NOT NULL,
  receiver   TEXT NOT NULL,
  from_ms    INTEGER NOT NULL,
  to_ms      INTEGER NOT NULL DEFAULT 0,
  bytes      INTEGER NOT NULL DEFAULT 0,
  partitions INTEGER NOT NULL DEFAULT 0,
  verdict    TEXT NOT NULL CHECK (verdict IN ('open','kept','short','full_restart','topology','redeploy','no_sure_store','gap','silent')),
  UNIQUE (cluster, app, receiver, from_ms)
);
CREATE INDEX streams_restore_app ON streams_restore (cluster, app, from_ms);
`, `
-- v33, C4a: the readings of messages that an account keeps. spec is JSON, allowlisted by the route (mode, partition, window, filters,
-- formats, view): never a message. shared: whoever may read the messages of the topic sees it. One name by author and topic.
CREATE TABLE message_reading (
  id         INTEGER PRIMARY KEY,
  cluster    TEXT NOT NULL,
  topic      TEXT NOT NULL,
  name       TEXT NOT NULL,
  author     TEXT NOT NULL,
  shared     INTEGER NOT NULL DEFAULT 0,
  spec       TEXT NOT NULL,
  created_ms INTEGER NOT NULL,
  updated_ms INTEGER NOT NULL,
  UNIQUE (cluster, topic, author, name)
);
CREATE INDEX message_reading_topic ON message_reading (cluster, topic);
`, `
-- v33, D4a: an annotation, a thing that a person knows and Koncierge cannot see: a note, or a change declared (made by hand, by
-- another tool). It is always about a cluster; scope says what it is about there (the cluster, a broker, a topic, a group, a team
-- of that cluster). to_ms = 0: an instant. Kept when its cluster is removed (the cluster has no row here): one recreated under the same id finds them again.
CREATE TABLE annotation (
  id         INTEGER PRIMARY KEY,
  cluster    TEXT NOT NULL,
  nature     TEXT NOT NULL CHECK (nature IN ('note', 'change')),
  scope      TEXT NOT NULL CHECK (scope IN ('cluster', 'broker', 'topic', 'group', 'team')),
  name       TEXT NOT NULL DEFAULT '',
  from_ms    INTEGER NOT NULL,
  to_ms      INTEGER NOT NULL DEFAULT 0,
  text       TEXT NOT NULL DEFAULT '',
  ref        TEXT NOT NULL DEFAULT '',
  author     TEXT NOT NULL,
  created_ms INTEGER NOT NULL,
  updated_ms INTEGER NOT NULL
);
CREATE INDEX annotation_when ON annotation (cluster, from_ms);
CREATE INDEX annotation_object ON annotation (cluster, scope, name);
-- The gestures of some objects of a cluster in a window (the chronicle): by cluster and date, not the whole trail of the cluster.
CREATE INDEX audit_cluster_ts ON audit (cluster, ts);
`, `
-- v33, F3a: the version of a broker, one row per span (written at the change only; the span ends where the next row of the broker begins).
CREATE TABLE broker_release (
  cluster TEXT NOT NULL, broker INTEGER NOT NULL, from_ms INTEGER NOT NULL,
  line TEXT NOT NULL,             -- "3.9", '' not known
  patch TEXT NOT NULL DEFAULT '', -- "3.9.1", '' not known
  source TEXT NOT NULL,           -- features, api_versions, agent
  PRIMARY KEY (cluster, broker, from_ms)) WITHOUT ROWID;
`, `
-- v33, J1a: the composed message. message_draft: a draft owned by its author (rev: counted at each change; seen_*: the one reading the
-- preview made, kept as hashes so that send can compare). message_piece: a photo, taken by the screen and frozen (clusters and roles:
-- JSON, 0 to 2 ids and the author's role on each at the time; image: a checked PNG). message_sent: the log of what was sent.
CREATE TABLE message_draft (id INTEGER PRIMARY KEY AUTOINCREMENT,  -- never reused: the lines of the log name their draft by it
  author TEXT NOT NULL, lang TEXT NOT NULL, template TEXT NOT NULL DEFAULT '',
  subject TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', channels TEXT NOT NULL DEFAULT '',
  about TEXT NOT NULL DEFAULT '',
  seen_token TEXT NOT NULL DEFAULT '', seen_print TEXT NOT NULL DEFAULT '', seen_rev INTEGER NOT NULL DEFAULT 0, seen_ms INTEGER NOT NULL DEFAULT 0,
  rev INTEGER NOT NULL DEFAULT 1, created_ms INTEGER NOT NULL, updated_ms INTEGER NOT NULL,
  tz_min INTEGER NOT NULL DEFAULT 0);  -- tz_min: the offset of the author's screen from UTC, in minutes, kept so that every sheet reads the hours as she did
CREATE INDEX message_draft_author ON message_draft (author, updated_ms);
CREATE TABLE message_piece (id INTEGER PRIMARY KEY AUTOINCREMENT,  -- never reused: a stale screen names its photo by it
  draft INTEGER NOT NULL, pos INTEGER NOT NULL, kept INTEGER NOT NULL DEFAULT 1,
  kind TEXT NOT NULL, clusters TEXT NOT NULL, roles TEXT NOT NULL,
  object TEXT NOT NULL DEFAULT '', at_ms INTEGER NOT NULL, title TEXT NOT NULL, note TEXT NOT NULL DEFAULT '',
  facts TEXT NOT NULL, link TEXT NOT NULL DEFAULT '', image BLOB);
CREATE INDEX message_piece_draft ON message_piece (draft, pos);
CREATE TABLE message_sent (id INTEGER PRIMARY KEY, draft INTEGER NOT NULL DEFAULT 0, author TEXT NOT NULL, state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', detail TEXT NOT NULL DEFAULT '',
  at_ms INTEGER NOT NULL, subject TEXT NOT NULL, text TEXT NOT NULL, pieces TEXT NOT NULL, channels TEXT NOT NULL, recipients TEXT NOT NULL,
  clusters TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', audit INTEGER NOT NULL,
  refused_addr TEXT NOT NULL DEFAULT '', refused_code INTEGER NOT NULL DEFAULT 0);  -- the recipient the relay refused and its SMTP code (empty, 0: none)
CREATE INDEX message_sent_when ON message_sent (at_ms);
CREATE INDEX message_sent_draft ON message_sent (draft);  -- a draft is sent when its last line that did not fail says so
`, `
-- Dashboards: one JSON document per version, per person and scope ('' = the global board, else a cluster id). The store keeps bytes and
-- ignores their shape. source: assistant, mcp, ui, undo; undoes: the id range first-last of the run an undo reverses ('' none).
CREATE TABLE dashboard_version (id INTEGER PRIMARY KEY, user TEXT NOT NULL, scope TEXT NOT NULL, ts INTEGER NOT NULL, actor TEXT NOT NULL,
  source TEXT NOT NULL, batch TEXT NOT NULL DEFAULT '', undoes TEXT NOT NULL DEFAULT '', parent INTEGER, doc BLOB NOT NULL, bytes INTEGER NOT NULL, sha TEXT NOT NULL);
CREATE INDEX dashboard_version_by ON dashboard_version (user, scope, id);
`, `
-- v0.53, sign-in with an identity provider (OIDC): the account is bound at its first sign-in to the issuer and the sub of
-- the ID token, joined by a space. A person with another sub under the same name is refused. A table of its own, created if
-- missing, so that the tests that rewind the migrations of the tables before it still apply.
CREATE TABLE IF NOT EXISTS user_oidc (name TEXT PRIMARY KEY, subject TEXT NOT NULL);
-- One subject, one name: the same person under another name would take the name of another account.
CREATE UNIQUE INDEX IF NOT EXISTS user_oidc_subject ON user_oidc (subject);
`, `
-- v0.53, the group that gave the roles of an OIDC session, as JSON ({"g": global group, "c": {cluster: group}}); empty for the other sources.
ALTER TABLE session ADD COLUMN role_origin TEXT NOT NULL DEFAULT '';
`, `
-- v0.59, what each broker that receives has copied, beside move_sample and at the same dates. A broker has a row only when its
-- value or its silence changes: its value at a date is its last row at or before it. Created if missing, so that the tests
-- that rewind the migrations of the tables before it still apply.
CREATE TABLE IF NOT EXISTS move_sample_broker (
  job    INTEGER NOT NULL,
  at_ms  INTEGER NOT NULL,            -- the date of a reading of move_sample
  broker INTEGER NOT NULL,
  copied INTEGER NOT NULL,            -- bytes copied to this broker so far
  muted  INTEGER NOT NULL DEFAULT 0,  -- 1: set aside by the collection, its sizes are those of before the silence
  PRIMARY KEY (job, at_ms, broker)
) WITHOUT ROWID;
`, `
-- v0.59, the worst figures an episode reached, as JSON; '' when nothing was measured.
ALTER TABLE alert_episode ADD COLUMN measures TEXT NOT NULL DEFAULT '';
`, `
-- v0.59, what each channel sent for each cluster, by hour of the clock (a day is cut in the time zone of its reader). channel is
-- the name of a channel, never its address. Filled from the trail: a reminder that went left no line there, so what is counted
-- is complete from alert_sent_since only. Created if missing, so that the tests that rewind the migrations before it still apply.
CREATE TABLE IF NOT EXISTS alert_sent_hour (
  channel TEXT NOT NULL,
  cluster TEXT NOT NULL,
  hour_ms INTEGER NOT NULL,
  sent    INTEGER NOT NULL,
  PRIMARY KEY (channel, cluster, hour_ms)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS alert_sent_since (one INTEGER PRIMARY KEY CHECK (one = 1), since_ms INTEGER NOT NULL);
INSERT OR IGNORE INTO alert_sent_hour(channel, cluster, hour_ms, sent)
  SELECT json_extract(details, '$.channel'), coalesce(cluster, ''), ts - ts % 3600000, count(*) FROM audit
  WHERE action = 'alert.sent' AND CASE WHEN json_valid(details) THEN json_extract(details, '$.channel') END IS NOT NULL
  GROUP BY 1, 2, 3;
`, `
-- v0.59, when a unit was marked done; 0: unknown. Read back from the audit for the markings made before it was kept.
ALTER TABLE operation_unit ADD COLUMN marked_at INTEGER NOT NULL DEFAULT 0;
UPDATE operation_unit SET marked_at = COALESCE((SELECT MAX(a.ts) FROM audit a, operation o WHERE o.id = operation_unit.operation
  AND a.action = 'operation.mark' AND a.target = o.cluster || '/' || o.id || '/' || operation_unit.unit), 0) WHERE state = 'marked';
`, `
-- v0.59, the template of the draft a message was made from ('' on the lines of before). The table is built again rather than
-- altered, so that the tests that rewind the migrations before it still apply.
CREATE TABLE message_sent_new (id INTEGER PRIMARY KEY, draft INTEGER NOT NULL DEFAULT 0, author TEXT NOT NULL, state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', detail TEXT NOT NULL DEFAULT '',
  at_ms INTEGER NOT NULL, subject TEXT NOT NULL, text TEXT NOT NULL, pieces TEXT NOT NULL, channels TEXT NOT NULL, recipients TEXT NOT NULL,
  clusters TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', audit INTEGER NOT NULL,
  refused_addr TEXT NOT NULL DEFAULT '', refused_code INTEGER NOT NULL DEFAULT 0, template TEXT NOT NULL DEFAULT '');
INSERT INTO message_sent_new(id, draft, author, state, reason, detail, at_ms, subject, text, pieces, channels, recipients, clusters, about, audit, refused_addr, refused_code)
  SELECT id, draft, author, state, reason, detail, at_ms, subject, text, pieces, channels, recipients, clusters, about, audit, refused_addr, refused_code FROM message_sent;
DROP TABLE message_sent;
ALTER TABLE message_sent_new RENAME TO message_sent;
CREATE INDEX message_sent_when ON message_sent (at_ms);
CREATE INDEX message_sent_draft ON message_sent (draft);
`, `
-- v0.62, the zone of the author by its name (Europe/Paris), so that a summer date is read in summer; '' on the drafts of before: tz_min is read.
ALTER TABLE message_draft ADD COLUMN zone TEXT NOT NULL DEFAULT '';
`, `
-- v0.62, the minute of the last send in the hour (the hour alone says too little: a channel that sends again in the same hour is back);
-- 0 on the hours of before. The table is built again rather than altered, so that the tests that rewind the migrations before it
-- still apply.
CREATE TABLE alert_sent_hour_new (
  channel TEXT NOT NULL,
  cluster TEXT NOT NULL,
  hour_ms INTEGER NOT NULL,
  sent    INTEGER NOT NULL,
  last_ms INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (channel, cluster, hour_ms)
) WITHOUT ROWID;
INSERT INTO alert_sent_hour_new(channel, cluster, hour_ms, sent) SELECT channel, cluster, hour_ms, sent FROM alert_sent_hour;
DROP TABLE alert_sent_hour;
ALTER TABLE alert_sent_hour_new RENAME TO alert_sent_hour;
`, `
-- v0.63, what a super administrator declares of the security of a cluster that the brokers do not tell (super.users, and
-- allow.everyone.if.no.acl.found when it is not given): one row a cluster, none when nothing is declared. Nothing of it is
-- written to Kafka. IF NOT EXISTS, so that the tests that rewind the migrations apply it again.
CREATE TABLE IF NOT EXISTS security_declared (
  cluster        TEXT PRIMARY KEY,
  super_users    TEXT NOT NULL,             -- a JSON list of principals ("User:alice")
  allow_everyone INTEGER,                   -- NULL: not said
  author         TEXT NOT NULL,
  updated_ms     INTEGER NOT NULL
) WITHOUT ROWID;
`}
