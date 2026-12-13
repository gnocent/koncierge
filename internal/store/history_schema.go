package store

// weekSchema is one cluster × ISO week history file. Times are UTC
// milliseconds, except series.start and series.step (seconds). In the
// interval tables, valid_to IS NULL means "still open at the end of what
// this file covers". Steps are append-only: never edit a released step,
// add a new one.
var weekSchema = []string{`
CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE capture (
  id               INTEGER PRIMARY KEY,
  ts               INTEGER NOT NULL,
  kind             TEXT NOT NULL,             -- probe, full
  status           TEXT NOT NULL,             -- ok, partial, failed
  duration_ms      INTEGER NOT NULL,
  brokers          INTEGER NOT NULL DEFAULT 0,
  topics           INTEGER NOT NULL DEFAULT 0,
  partitions       INTEGER NOT NULL DEFAULT 0,
  replicas         INTEGER NOT NULL DEFAULT 0,
  offline          INTEGER NOT NULL DEFAULT 0,
  under_replicated INTEGER NOT NULL DEFAULT 0,
  under_min_isr    INTEGER NOT NULL DEFAULT 0,
  groups           INTEGER NOT NULL DEFAULT 0,
  error            TEXT
);
CREATE INDEX capture_ts ON capture (ts);
CREATE TABLE broker_iv (
  id          INTEGER NOT NULL,
  host        TEXT NOT NULL,
  port        INTEGER NOT NULL,
  rack        TEXT,
  config_json TEXT,
  valid_from  INTEGER NOT NULL,
  valid_to    INTEGER
);
CREATE INDEX broker_iv_key ON broker_iv (id, valid_from);
CREATE INDEX broker_iv_to ON broker_iv (valid_to);
CREATE TABLE quorum_iv (
  leader       INTEGER NOT NULL,
  leader_epoch INTEGER NOT NULL,
  voters       TEXT,                          -- 1,2,3
  observers    TEXT,
  valid_from   INTEGER NOT NULL,
  valid_to     INTEGER
);
CREATE INDEX quorum_iv_to ON quorum_iv (valid_to);
CREATE TABLE topic_iv (
  name        TEXT NOT NULL,
  topic_id    TEXT,
  internal    INTEGER NOT NULL DEFAULT 0,
  partitions  INTEGER NOT NULL,
  min_isr     INTEGER NOT NULL DEFAULT 0,
  config_json TEXT,
  valid_from  INTEGER NOT NULL,
  valid_to    INTEGER
);
CREATE INDEX topic_iv_key ON topic_iv (name, valid_from);
CREATE INDEX topic_iv_to ON topic_iv (valid_to);
CREATE TABLE partition_iv (
  topic        TEXT NOT NULL,
  partition    INTEGER NOT NULL,
  leader       INTEGER NOT NULL,              -- -1: offline
  leader_epoch INTEGER NOT NULL,
  replicas     TEXT NOT NULL,                 -- 1,2,3
  isr          TEXT NOT NULL,
  offline      TEXT,
  adding       TEXT,                          -- reassignment in progress
  removing     TEXT,
  valid_from   INTEGER NOT NULL,
  valid_to     INTEGER
);
CREATE INDEX partition_iv_key ON partition_iv (topic, partition, valid_from);
CREATE INDEX partition_iv_to ON partition_iv (valid_to);
CREATE TABLE group_iv (
  name          TEXT NOT NULL,
  state         TEXT NOT NULL,
  type          TEXT,
  protocol_type TEXT,
  protocol      TEXT,
  coordinator   INTEGER NOT NULL,
  members_json  TEXT,
  valid_from    INTEGER NOT NULL,
  valid_to      INTEGER
);
CREATE INDEX group_iv_key ON group_iv (name, valid_from);
CREATE INDEX group_iv_to ON group_iv (valid_to);
CREATE TABLE logdir_metric (
  ts     INTEGER NOT NULL,
  broker INTEGER NOT NULL,
  dir    TEXT NOT NULL,
  total  INTEGER,                             -- NULL when the broker does not report it
  usable INTEGER,
  used   INTEGER,                             -- total - usable
  PRIMARY KEY (broker, dir, ts)
) WITHOUT ROWID;
CREATE TABLE replica_size (
  topic     TEXT NOT NULL,
  partition INTEGER NOT NULL,
  broker    INTEGER NOT NULL,
  size      INTEGER NOT NULL,
  ts        INTEGER NOT NULL,                 -- last change
  PRIMARY KEY (topic, partition, broker)
) WITHOUT ROWID;
CREATE TABLE event (
  id           INTEGER PRIMARY KEY,
  ts_lo        INTEGER,                       -- last capture where the old state was seen
  ts_hi        INTEGER NOT NULL,              -- first capture where the new state is seen
  type         TEXT NOT NULL,
  severity     TEXT NOT NULL,                 -- info, warn, severe
  subject      TEXT NOT NULL,                 -- broker id, topic, topic/partition, group, cluster id
  details_json TEXT
);
CREATE INDEX event_ts ON event (ts_hi);
CREATE INDEX event_type ON event (type, ts_hi);
CREATE TABLE series (
  kind  TEXT NOT NULL,                        -- end, start, commit, topic_agg, group_agg, ...
  key   TEXT NOT NULL,
  step  INTEGER NOT NULL,                     -- seconds: one kind exists at several steps
  start INTEGER NOT NULL,                     -- seconds
  seg   INTEGER NOT NULL,                     -- run of the writer: a restart never overwrites its slice
  data  BLOB NOT NULL,                        -- encoded by internal/series, opaque here
  PRIMARY KEY (kind, key, step, start, seg)
) WITHOUT ROWID;
CREATE INDEX series_age ON series (kind, step, start);
`, `
CREATE TABLE series_key (
  id   INTEGER PRIMARY KEY,
  kind TEXT NOT NULL,
  key  TEXT NOT NULL
);
INSERT INTO series_key (kind, key) SELECT DISTINCT kind, key FROM series ORDER BY kind, key;
CREATE UNIQUE INDEX series_key_name ON series_key (kind, key);
CREATE TABLE series_block (
  kid   INTEGER NOT NULL,                     -- series_key.id
  step  INTEGER NOT NULL,                     -- seconds: one kind exists at several steps
  start INTEGER NOT NULL,                     -- seconds
  seg   INTEGER NOT NULL,                     -- run of the writer: a restart never overwrites its slice
  data  BLOB NOT NULL,                        -- encoded by internal/series, opaque here
  PRIMARY KEY (kid, step, start, seg)
) WITHOUT ROWID;
INSERT INTO series_block (kid, step, start, seg, data)
  SELECT k.id, s.step, s.start, s.seg, s.data FROM series s JOIN series_key k ON k.kind = s.kind AND k.key = s.key;
DROP TABLE series;
`, `
DROP INDEX event_ts;
CREATE INDEX event_group ON event (ts_hi, type);
CREATE INDEX event_subject ON event (subject, ts_hi);
`, `
-- The time band counts the severe events of a window: with the severity in
-- the index, the count reads no row of the table.
DROP INDEX IF EXISTS event_group;
CREATE INDEX event_group ON event (ts_hi, type, severity);
`, `
-- The brokers that the collection had set aside (they said nothing within a
-- step): since is the cycle that began the silence, values_at the date of the
-- last topology cycle that heard them. One row per silence, written with the
-- capture that first saw it and closed with the one that no longer does.
CREATE TABLE broker_stale_iv (
  broker     INTEGER NOT NULL,
  since      INTEGER NOT NULL,
  values_at  INTEGER NOT NULL,
  valid_from INTEGER NOT NULL,
  valid_to   INTEGER
);
CREATE INDEX broker_stale_iv_to ON broker_stale_iv (valid_to);
`, `
-- The blocks are classed by time, not by series: the blocks in progress of a
-- slice are neighbours, so a flush of all of them writes a few pages and not
-- one per series (see history_blocks.go). A file of the old key is copied in
-- the new order, in this one transaction: a crash leaves the old file as it
-- was, and the next opening begins again. The copy leaves free pages (the
-- new key is wider): a week already compacted loses its mark, so that the
-- compaction rewrites it once more.
CREATE TABLE series_block_by_time (
  step  INTEGER NOT NULL,                     -- seconds: one kind exists at several steps
  start INTEGER NOT NULL,                     -- seconds
  kid   INTEGER NOT NULL,                     -- series_key.id
  seg   INTEGER NOT NULL,                     -- run of the writer: a restart never overwrites its slice
  data  BLOB NOT NULL,                        -- encoded by internal/series, opaque here
  PRIMARY KEY (step, start, kid, seg)
) WITHOUT ROWID;
INSERT INTO series_block_by_time (step, start, kid, seg, data)
  SELECT step, start, kid, seg, data FROM series_block ORDER BY step, start, kid, seg;
DROP TABLE series_block;
ALTER TABLE series_block_by_time RENAME TO series_block;
DELETE FROM meta WHERE key = 'compacted';
`, `
-- The intervals of the problems of the cluster (history_issues.go): level is
-- high, medium, low or unreachable; closed_ms IS NULL means open at the end of
-- what this file covers (an open interval is carried over to the next week).
CREATE TABLE issue_iv (
  key       TEXT NOT NULL,
  kind      TEXT NOT NULL,
  level     TEXT NOT NULL,
  opened_ms INTEGER NOT NULL,
  closed_ms INTEGER
);
CREATE INDEX issue_iv_open ON issue_iv (opened_ms, closed_ms);
CREATE INDEX issue_iv_key ON issue_iv (key, closed_ms);
`}
