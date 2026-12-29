package export

import "strings"

// The templates, mappings and lifecycle policies follow kafkabeat's, whose time
// series data streams have run on Elasticsearch 8.19: the documents of the
// partition and consumergroup metricsets keep the names of Metricbeat, and the
// levels of Koncierge sit next to them in the same streams under their own
// event.dataset.

// esTemplateVersion goes up with every change of a mapping: the setup then puts
// the template again and rolls the data stream over to it. 2: the events do not
// detect dates. 3: the metrics of the agents of the brokers and of the hosts.
const esTemplateVersion = 3

// Streams are named <prefix>-<stream>.
const (
	esStreamMetrics = "metrics"
	esStreamLag     = "lag"
	esStreamEvents  = "events"
)

// Dimensions of the time series: what tells the documents of one stream apart.
// A document that shares them with another of the same period and the same
// timestamp is refused with a 409, which the sink counts as a duplicate and not
// as an error: so every level of the frame has its own (event.dataset, plus the
// broker, the topic, the group, the partition or the problem it describes).
var (
	esLagDimensions     = []string{"event.dataset", "kafka.cluster.name", "kafka.topic.name", "kafka.consumergroup.id"}
	esMetricsDimensions = []string{"event.dataset", "kafka.cluster.name", "kafka.topic.name", "kafka.consumergroup.id",
		"kafka.partition.id", "kafka.broker.id", "kafka.problem.id",
		// The documents of a host, and of each of its file systems, disks and interfaces.
		"host.name", "system.filesystem.mount_point", "system.diskio.name", "system.network.name"}
)

// esTimeSeriesPolicy is for the metrics and the lag. No field being marked as a
// metric, the downsampling keeps the last value of each hour.
func esTimeSeriesPolicy() map[string]any {
	return map[string]any{
		"policy": map[string]any{
			"_meta": map[string]any{"description": "koncierge (time series): daily rollover, downsampled to one value per hour after 7 days, deleted after 90 days (adjust to your needs)"},
			"phases": map[string]any{
				"hot": map[string]any{
					"actions": map[string]any{
						"rollover": map[string]any{"max_age": "1d", "max_primary_shard_size": "50gb"},
					},
				},
				"warm": map[string]any{
					"min_age": "7d",
					"actions": map[string]any{"downsample": map[string]any{"fixed_interval": "1h"}},
				},
				"delete": map[string]any{
					"min_age": "90d",
					"actions": map[string]any{"delete": map[string]any{}},
				},
			},
		},
	}
}

// esEventsPolicy is for the journal.
func esEventsPolicy() map[string]any {
	return map[string]any{
		"policy": map[string]any{
			"_meta": map[string]any{"description": "koncierge (events): daily rollover, deleted after 30 days (adjust to your needs)"},
			"phases": map[string]any{
				"hot": map[string]any{
					"actions": map[string]any{
						"rollover": map[string]any{"max_age": "1d", "max_primary_shard_size": "50gb"},
					},
				},
				"delete": map[string]any{
					"min_age": "30d",
					"actions": map[string]any{"delete": map[string]any{}},
				},
			},
		},
	}
}

// esIndexTemplate makes the template of a data stream. With dimensions the stream
// is a time series one; only the dimensions of type keyword go to the routing.
func esIndexTemplate(name, policy string, mapping map[string]any, dimensions []string) map[string]any {
	settings := map[string]any{
		"index.lifecycle.name":   policy,
		"index.number_of_shards": 1,
		"index.codec":            "best_compression",
	}
	if len(dimensions) > 0 {
		var routing []string
		for _, path := range dimensions {
			if esMarkDimension(mapping, path)["type"] == "keyword" {
				routing = append(routing, path)
			}
		}
		settings["index.mode"] = "time_series"
		settings["index.routing_path"] = routing
	}
	return map[string]any{
		"index_patterns": []string{name},
		"data_stream":    map[string]any{},
		"priority":       200,
		"version":        esTemplateVersion,
		"_meta":          map[string]any{"managed_by": "koncierge"},
		"template": map[string]any{
			"settings": settings,
			"mappings": mapping,
		},
	}
}

// esMarkDimension marks the field at a dotted path and gives it; a path that the
// mapping lacks is a mistake of the program.
func esMarkDimension(mapping map[string]any, path string) map[string]any {
	props := mapping["properties"].(map[string]any)
	parts := strings.Split(path, ".")
	for _, p := range parts[:len(parts)-1] {
		props = props[p].(map[string]any)["properties"].(map[string]any)
	}
	field := props[parts[len(parts)-1]].(map[string]any)
	field["time_series_dimension"] = true
	return field
}

func esKeyword() map[string]any { return map[string]any{"type": "keyword", "ignore_above": 1024} }
func esLong() map[string]any    { return map[string]any{"type": "long"} }
func esInteger() map[string]any { return map[string]any{"type": "integer"} }
func esDouble() map[string]any  { return map[string]any{"type": "double"} }
func esBoolean() map[string]any { return map[string]any{"type": "boolean"} }
func esDate() map[string]any    { return map[string]any{"type": "date"} }
func esObj(props map[string]any) map[string]any {
	return map[string]any{"properties": props}
}

// esBase holds the fields that all the streams share. Strings that the mapping
// does not know are keywords.
func esBase(extra map[string]any) map[string]any {
	props := map[string]any{
		"@timestamp": esDate(),
		"event":      esObj(map[string]any{"dataset": esKeyword(), "module": esKeyword()}),
	}
	for k, v := range extra {
		props[k] = v
	}
	return map[string]any{
		"dynamic": true,
		"dynamic_templates": []map[string]any{
			{"strings_as_keyword": map[string]any{"match_mapping_type": "string", "mapping": esKeyword()}},
		},
		"properties": props,
	}
}

func esCluster() map[string]any {
	return esObj(map[string]any{"name": esKeyword(), "id": esKeyword()})
}

// esMetricsMapping holds the documents of the partition and consumergroup
// metricsets, with the names of Metricbeat, and those of the levels of Koncierge.
func esMetricsMapping() map[string]any {
	cluster := esCluster()
	for k, v := range map[string]any{
		"brokers_online": esInteger(), "brokers_lost": esInteger(), "topics": esInteger(), "partitions": esInteger(), "groups": esInteger(),
		"problems": esObj(map[string]any{"severe": esInteger(), "warn": esInteger(), "info": esInteger()}),
	} {
		cluster["properties"].(map[string]any)[k] = v
	}
	return esBase(map[string]any{
		"metricset": esObj(map[string]any{"name": esKeyword(), "period": esLong()}),
		"service":   esObj(map[string]any{"type": esKeyword(), "address": esKeyword()}),
		"host":      esObj(map[string]any{"name": esKeyword()}),
		"system":    esSystemMapping(),
		"kafka": esObj(map[string]any{
			"cluster": cluster,
			"host":    esObj(map[string]any{"brokers": esLong()}),
			"broker": esObj(map[string]any{
				"id": esLong(), "address": esKeyword(), "rack": esKeyword(), "host": esKeyword(), "online": esBoolean(),
				"partitions": esInteger(), "leaders": esInteger(),
				"disk": esObj(map[string]any{"used_bytes": esLong(), "total_bytes": esLong()}),
				// The broker metricset of Metricbeat, and what Koncierge adds to it.
				"messages_in": esDouble(),
				"net": esObj(map[string]any{
					"in":       esObj(map[string]any{"bytes_per_sec": esDouble()}),
					"out":      esObj(map[string]any{"bytes_per_sec": esDouble()}),
					"rejected": esObj(map[string]any{"bytes_per_sec": esDouble()}),
				}),
				"request": esObj(map[string]any{
					"produce":        esObj(map[string]any{"failed_per_second": esDouble(), "p99_ms": esDouble(), "mean_ms": esDouble(), "queue_ms": esDouble(), "local_ms": esDouble(), "remote_ms": esDouble(), "response_queue_ms": esDouble(), "send_ms": esDouble(), "throttle_ms": esDouble(), "per_second": esDouble()}),
					"fetch":          esObj(map[string]any{"failed_per_second": esDouble(), "per_second": esDouble()}),
					"fetch_consumer": esObj(map[string]any{"p99_ms": esDouble(), "mean_ms": esDouble()}),
					"fetch_follower": esObj(map[string]any{"p99_ms": esDouble(), "mean_ms": esDouble()}),
					"channel":        esObj(map[string]any{"queue": esObj(map[string]any{"size": esLong()})}),
					"handler":        esObj(map[string]any{"idle": esDouble()}),
				}),
				"replication": esObj(map[string]any{
					"leader_elections": esDouble(), "unclean_leader_elections": esDouble(), "isr_shrinks": esDouble(), "isr_expands": esDouble(),
					"under_replicated_partitions": esLong(), "offline_partitions": esLong(),
				}),
				"controller": esObj(map[string]any{"active": esLong()}),
				"network":    esObj(map[string]any{"idle": esDouble()}),
				"process":    esObj(map[string]any{"cpu": esDouble(), "open_fds": esLong(), "max_fds": esLong()}),
				"heap":       esObj(map[string]any{"used_bytes": esLong()}),
			}),
			"topic": esObj(map[string]any{
				"name": esKeyword(), "partitions": esInteger(), "size_bytes": esLong(), "produce_rate": esDouble(), "under_replicated": esInteger(),
			}),
			"partition": esObj(map[string]any{
				"id":              esLong(),
				"topic_id":        esKeyword(),
				"topic_broker_id": esKeyword(),
				"size_bytes":      esLong(),
				"produce_rate":    esDouble(),
				"offset":          esObj(map[string]any{"newest": esLong(), "oldest": esLong()}),
				"partition": esObj(map[string]any{
					"id":             esLong(),
					"leader":         esLong(),
					"replica":        esLong(),
					"insync_replica": esBoolean(),
					"is_leader":      esBoolean(),
				}),
			}),
			"consumergroup": esObj(map[string]any{
				"id": esKeyword(), "state": esKeyword(), "members": esInteger(),
				"topic": esKeyword(), "partition": esLong(), "offset": esLong(), "consumer_lag": esLong(),
				"lag_sum": esLong(), "consume_rate": esDouble(),
			}),
			"lag": esObj(map[string]any{"seconds_lower": esDouble(), "seconds_upper": esDouble()}),
			"problem": esObj(map[string]any{
				"id": esKeyword(), "kind": esKeyword(), "severity": esKeyword(), "subject": esKeyword(), "total": esInteger(), "since": esDate(),
			}),
		}),
	})
}

// esSystemMapping holds the fields of the system module that the metrics of the hosts fill.
func esSystemMapping() map[string]any {
	in, out := esObj(map[string]any{"bytes_per_sec": esDouble()}), esObj(map[string]any{"bytes_per_sec": esDouble()})
	return esObj(map[string]any{
		"cpu":    esObj(map[string]any{"cores": esInteger(), "total": esObj(map[string]any{"norm": esObj(map[string]any{"pct": esDouble()})})}),
		"memory": esObj(map[string]any{"total": esDouble(), "actual": esObj(map[string]any{"free": esDouble(), "used": esObj(map[string]any{"bytes": esDouble(), "pct": esDouble()})})}),
		"filesystem": esObj(map[string]any{
			"mount_point": esKeyword(), "total": esDouble(), "available": esDouble(), "used": esObj(map[string]any{"bytes": esDouble(), "pct": esDouble()}),
		}),
		"diskio": esObj(map[string]any{
			"name": esKeyword(), "read": esObj(map[string]any{"bytes_per_sec": esDouble()}), "write": esObj(map[string]any{"bytes_per_sec": esDouble()}),
			"busy": esObj(map[string]any{"pct": esDouble()}),
		}),
		"network": esObj(map[string]any{"name": esKeyword(), "in": in, "out": out}),
	})
}

// esLagMapping holds the documents of the groups on a topic: those of kafkabeat
// that the frame can fill.
func esLagMapping() map[string]any {
	return esBase(map[string]any{
		"kafka": esObj(map[string]any{
			"cluster":       esCluster(),
			"topic":         esObj(map[string]any{"name": esKeyword()}),
			"consumergroup": esObj(map[string]any{"id": esKeyword(), "state": esKeyword(), "members": esInteger()}),
			"lag": esObj(map[string]any{
				"offsets_sum":             esLong(),
				"seconds_lower":           esDouble(),
				"seconds_upper":           esDouble(),
				"method":                  esKeyword(),
				"consume_rate":            esDouble(),
				"produce_rate":            esDouble(),
				"commit_before_log_start": esBoolean(),
				"retention_ms":            esLong(),
			}),
		}),
	})
}

// esEventsMapping holds the journal. The fields of an event are strings under
// koncierge, which the dynamic template makes keywords. A value that looks like a
// date (a name, an offset, a time written in a field) is a keyword like the others:
// with date detection on, the first one to be seen would map the field as a date
// and refuse every other value.
func esEventsMapping() map[string]any {
	m := esBase(map[string]any{
		"event": esObj(map[string]any{
			"dataset": esKeyword(), "module": esKeyword(), "kind": esKeyword(), "id": esKeyword(),
			"type": esKeyword(), "severity": esKeyword(), "category": esKeyword(),
		}),
		"message": map[string]any{"type": "match_only_text"},
		"kafka":   esObj(map[string]any{"cluster": esObj(map[string]any{"name": esKeyword()})}),
		"url":     esObj(map[string]any{"path": esKeyword()}),
		"koncierge": esObj(map[string]any{
			"subject": esKeyword(),
		}),
	})
	m["date_detection"] = false
	return m
}
