package fake

import (
	"net/http"
	"time"

	"koncierge/internal/restclient"
)

// SimURL is the address that a simulated Connect is joined at: nothing listens
// there, the requests are served in the process by Transport.
const SimURL = "http://connect.sim"

// Secret is the password that Demo puts in the configuration of orders-source:
// nothing downstream of the client may ever show it.
const Secret = "pg-p4ssw0rd-do-not-leak"

// SinkConnector is the sink of Demo whose consumer group, connect-<name>, a
// simulated cluster has: its link to the group works.
const SinkConnector = "warehouse-sink"

// FailedTrace is the trace of the task that Demo fails, a Java stack as Connect
// gives it: a record that cannot be deserialized, for a schema that the registry
// does not have.
const FailedTrace = `org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded in error handler
	at org.apache.kafka.connect.runtime.errors.RetryWithToleranceOperator.execAndHandleError(RetryWithToleranceOperator.java:260)
	at org.apache.kafka.connect.runtime.errors.RetryWithToleranceOperator.execute(RetryWithToleranceOperator.java:180)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.convertAndTransformRecord(WorkerSinkTask.java:512)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.convertMessages(WorkerSinkTask.java:492)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.poll(WorkerSinkTask.java:332)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.iteration(WorkerSinkTask.java:234)
	at org.apache.kafka.connect.runtime.WorkerTask.doRun(WorkerTask.java:204)
	at java.base/java.lang.Thread.run(Thread.java:840)
Caused by: org.apache.kafka.connect.errors.DataException: Failed to deserialize data for topic audit-log to Avro:
	at io.confluent.connect.avro.AvroConverter.toConnectData(AvroConverter.java:124)
	at org.apache.kafka.connect.storage.Converter.toConnectData(Converter.java:87)
	... 13 more
Caused by: org.apache.kafka.common.errors.SerializationException: Error retrieving Avro value schema for id 7
Caused by: io.confluent.kafka.schemaregistry.client.rest.exceptions.RestClientException: Schema 7 not found; error code: 40403
	at io.confluent.kafka.schemaregistry.client.rest.RestService.sendHttpRequest(RestService.java:297)
	... 20 more`

// PoisonDelay is how long the failed task of Demo runs after a restart before it
// fails again, a restart not mending its cause.
const PoisonDelay = 8 * time.Second

// Demo is a Connect cluster with the connectors of a simulated cluster, on the
// topics of its presets: a source that reads a database (its configuration holds
// a password and a reference to a secret), a sink with a consumer group of its
// own, a connector that is paused, and a sink with a task that has failed, whose
// cause stays: restarted, the task runs and fails again after PoisonDelay.
func Demo() *Connect {
	c := New()
	c.Add(Spec{
		Name: "orders-source", Type: "source", Tasks: 2, Topics: []string{"orders"},
		Offsets: []Offset{{Partition: map[string]any{"protocol": "1", "table": "orders"}, Offset: map[string]any{"incrementing": float64(48120)}}},
		Config: map[string]string{
			"connector.class":          "io.confluent.connect.jdbc.JdbcSourceConnector",
			"tasks.max":                "2",
			"connection.url":           "jdbc:postgresql://db.shop.internal:5432/shop",
			"connection.user":          "connect",
			"connection.password":      Secret,
			"mode":                     "incrementing",
			"incrementing.column.name": "id",
			"table.whitelist":          "orders",
			"topic.prefix":             "",
		},
	})
	c.Add(Spec{
		Name: SinkConnector, Type: "sink", Tasks: 2, Topics: []string{"payments"},
		Config: map[string]string{
			"connector.class":     "io.confluent.connect.jdbc.JdbcSinkConnector",
			"tasks.max":           "2",
			"topics":              "payments",
			"connection.url":      "jdbc:postgresql://wh.shop.internal:5432/warehouse",
			"connection.user":     "warehouse",
			"connection.password": "${file:/etc/connect/secrets/warehouse.properties:password}",
			"insert.mode":         "upsert",
			"auto.create":         "false",
		},
	})
	c.Add(Spec{
		Name: "clickstream-archive", Type: "sink", Tasks: 1, Topics: []string{"clickstream"},
		Config: map[string]string{
			"connector.class":       "io.confluent.connect.s3.S3SinkConnector",
			"tasks.max":             "1",
			"topics":                "clickstream",
			"s3.bucket.name":        "shop-clickstream",
			"s3.region":             "eu-west-1",
			"aws.secret.access.key": "AKIA-demo-secret-access-key",
			"flush.size":            "10000",
			"storage.class":         "io.confluent.connect.s3.storage.S3Storage",
			"format.class":          "io.confluent.connect.s3.format.json.JsonFormat",
		},
	})
	c.Pause("clickstream-archive")
	c.Add(Spec{
		Name: "audit-sink", Type: "sink", Tasks: 2, Topics: []string{"audit-log"},
		Config: map[string]string{
			"connector.class":                     "io.confluent.connect.elasticsearch.ElasticsearchSinkConnector",
			"tasks.max":                           "2",
			"topics":                              "audit-log",
			"connection.url":                      "https://es.shop.internal:9200",
			"key.ignore":                          "true",
			"value.converter":                     "io.confluent.connect.avro.AvroConverter",
			"value.converter.schema.registry.url": "http://schema-registry:8081",
		},
	})
	c.FailTask("audit-sink", 1, FailedTrace)
	c.Poison("audit-sink", 1, PoisonDelay)
	return c
}

// Transport serves the requests of an http.Client to the Connect cluster without
// any network, whatever the address: for a simulated cluster.
func (c *Connect) Transport() http.RoundTripper { return restclient.InProcess(c) }
