package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/source"
)

// keyframe copies every open interval and the last metrics into the file of
// a new week, so that it can be read alone and the weeks before it deleted.
// Intervals keep their original start; in the old file they stay open, which
// means "still open at the end of what this file covers". A log dir that has
// not been measured for a while (its broker left, the disk was removed) is
// not carried over: a live one is written at least every logdirMaxAge.
func (w *writer) keyframe() error {
	cs := w.cs
	if cs.kafkaID != "" {
		if err := w.saveClusterID(cs.kafkaID); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(cs.brokers)) {
		if err := w.insertBroker(id, cs.brokers[id]); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(cs.stale)) {
		if err := w.insertStale(id, cs.stale[id]); err != nil {
			return err
		}
	}
	if cs.quorum != nil {
		if err := w.insertQuorum(cs.quorum); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cs.topics)) {
		tv := cs.topics[name]
		if err := w.insertTopic(name, tv); err != nil {
			return err
		}
		for _, id := range slices.Sorted(maps.Keys(tv.parts)) {
			if err := w.insertPartition(name, id, tv.parts[id]); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cs.groups)) {
		if err := w.insertGroup(name, cs.groups[name]); err != nil {
			return err
		}
	}
	for k, v := range cs.logdirs {
		if w.ts-v.ts > 2*logdirMaxAge {
			delete(cs.logdirs, k)
			continue
		}
		if err := w.insertLogDir(k, v); err != nil {
			return err
		}
	}
	keys := slices.Collect(maps.Keys(cs.replicas))
	slices.SortFunc(keys, compareReplicaKeys)
	for _, k := range keys {
		if err := w.insertReplica(k, cs.replicas[k]); err != nil {
			return err
		}
	}
	return nil
}

func compareReplicaKeys(a, b replicaKey) int {
	switch {
	case a.topic != b.topic:
		if a.topic < b.topic {
			return -1
		}
		return 1
	case a.partition != b.partition:
		return int(a.partition - b.partition)
	default:
		return int(a.broker - b.broker)
	}
}

// load rebuilds the mirror from the latest week holding a capture. A later
// file without the last_ts marker holds only series, or was created by an
// ingestion that failed: it is not the state of the cluster, and loading the
// week before makes the next capture write its keyframe, as it must.
func (h *History) load(ctx context.Context) (*cstate, error) {
	cs := newCState()
	weeks := h.weekList()
	var markers map[string]string
	for i := len(weeks) - 1; i >= 0 && cs.week == nil; i-- {
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, fmt.Errorf("open week %s: %w", weeks[i].Key, err)
		}
		if d == nil {
			continue
		}
		m, err := readMeta(ctx, d.r)
		if err != nil {
			return nil, err
		}
		if _, ok := m["last_ts"]; ok {
			cs.week, markers = d, m
		}
	}
	if cs.week == nil {
		return cs, nil
	}
	db := cs.week.r
	cs.lastTs, _ = strconv.ParseInt(markers["last_ts"], 10, 64)
	cs.lastSeenTs, _ = strconv.ParseInt(markers["last_seen_ts"], 10, 64)
	cs.movesAt, _ = strconv.ParseInt(markers["moves_at"], 10, 64)
	cs.kafkaID = markers["cluster_id"]
	cs.keptAll = markers["kept_all"] != ""
	if raw := markers["absent_since"]; raw != "" {
		if json.Unmarshal([]byte(raw), &cs.absentSince) == nil {
			cs.absentSaved, cs.absentWeek = raw, cs.week.Key
		}
		if cs.absentSince == nil {
			cs.absentSince = map[string]int64{}
		}
	}
	cs.runs = parseRuns(markers["broker_runs"])
	if markers["broker_runs"] != "" {
		cs.runsSaved, cs.runsWeek = encodeRuns(cs.runs), cs.week.Key
	}
	if off, err := strconv.ParseInt(markers["metalog_offset"], 10, 64); err == nil {
		if ep, err := strconv.ParseInt(markers["metalog_epoch"], 10, 32); err == nil {
			cs.metaPos = MetaPos{Offset: off, Epoch: int32(ep), Valid: off >= 0}
		}
	}

	err := queryRows(ctx, db, `SELECT id, host, port, rack, config_json, valid_from FROM broker_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var id int32
		var config string
		v := &brokerIV{}
		if err := r.Scan(&id, &v.host, &v.port, &v.rack, &config, &v.since); err != nil {
			return err
		}
		v.config = parseMap(config)
		if len(v.config) > 0 {
			v.readAt = v.since // its last reading is lost with the process: the row began with one
		}
		cs.brokers[id] = v
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT broker, since, values_at FROM broker_stale_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var id int32
		var s source.Stale
		if err := r.Scan(&id, &s.Since, &s.ValuesAt); err != nil {
			return err
		}
		cs.stale[id] = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	var q quorumIV
	err = db.QueryRowContext(ctx, `SELECT leader, leader_epoch, voters, observers, valid_from FROM quorum_iv WHERE valid_to IS NULL`).
		Scan(&q.leader, &q.epoch, &q.voters, &q.observers, &q.since)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		cs.quorum = &q
	}
	err = queryRows(ctx, db, `SELECT name, topic_id, internal, partitions, min_isr, config_json, valid_from FROM topic_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var name string
		var config sql.NullString
		v := &topicIV{}
		if err := r.Scan(&name, &v.id, &v.internal, &v.partitions, &v.minISR, &config, &v.since); err != nil {
			return err
		}
		v.config, v.unread = parseMap(config.String), !config.Valid
		if !v.unread {
			v.readAt = v.since // its last reading is lost with the process: the row began with one
		}
		v.parts = make(map[int32]*partIV, v.partitions)
		cs.topics[name] = v
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT topic, partition, leader, leader_epoch, replicas, isr, offline, COALESCE(adding, ''), COALESCE(removing, ''), valid_from FROM partition_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var topic, replicas, isr, offline, adding, removing string
		var id int32
		p := &partIV{}
		if err := r.Scan(&topic, &id, &p.leader, &p.epoch, &replicas, &isr, &offline, &adding, &removing, &p.since); err != nil {
			return err
		}
		p.replicas, p.isr, p.offline = splitInt32(replicas), splitInt32(isr), splitInt32(offline)
		p.adding, p.removing = splitInt32(adding), splitInt32(removing)
		if tv := cs.topics[topic]; tv != nil {
			tv.parts[id] = p
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT name, state, type, protocol_type, protocol, coordinator, members_json, valid_from FROM group_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var name string
		v := &groupIV{}
		if err := r.Scan(&name, &v.state, &v.typ, &v.protoType, &v.proto, &v.coordinator, &v.members, &v.since); err != nil {
			return err
		}
		cs.groups[name] = v
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT broker, dir, total, usable, used, max(ts) FROM logdir_metric GROUP BY broker, dir`, nil, func(r *sql.Rows) error {
		var k logdirKey
		var total, usable, used sql.NullInt64
		v := &logdirVal{}
		if err := r.Scan(&k.broker, &k.dir, &total, &usable, &used, &v.ts); err != nil {
			return err
		}
		v.total, v.usable, v.used = orNeg(total), orNeg(usable), orNeg(used)
		cs.logdirs[k] = v
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT topic, partition, broker, size FROM replica_size`, nil, func(r *sql.Rows) error {
		var k replicaKey
		var size int64
		if err := r.Scan(&k.topic, &k.partition, &k.broker, &size); err != nil {
			return err
		}
		cs.replicas[k] = size
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cs.dirsOff, err = h.offlineLogDirs(ctx); err != nil {
		return nil, err
	}
	return cs, nil
}

func readMeta(ctx context.Context, db *sql.DB) (map[string]string, error) {
	m := map[string]string{}
	err := queryRows(ctx, db, `SELECT key, value FROM meta`, nil, func(r *sql.Rows) error {
		var k, v string
		if err := r.Scan(&k, &v); err != nil {
			return err
		}
		m[k] = v
		return nil
	})
	return m, err
}

// queryRows runs a query and calls scan on each row.
func queryRows(ctx context.Context, db *sql.DB, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
