package fake

import "time"

// VideoTrace is the trace of the task that VideoAnalytics fails: the bucket of the sink is gone.
const VideoTrace = `org.apache.kafka.connect.errors.ConnectException: Exiting WorkerSinkTask due to unrecoverable exception.
	at org.apache.kafka.connect.runtime.WorkerSinkTask.deliverMessages(WorkerSinkTask.java:632)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.poll(WorkerSinkTask.java:350)
	at org.apache.kafka.connect.runtime.WorkerTask.doRun(WorkerTask.java:204)
	at java.base/java.lang.Thread.run(Thread.java:840)
Caused by: org.apache.kafka.connect.errors.ConnectException: com.amazonaws.services.s3.model.AmazonS3Exception: The specified bucket does not exist (Service: Amazon S3; Status Code: 404; Error Code: NoSuchBucket)
	at io.confluent.connect.s3.S3SinkTask.put(S3SinkTask.java:284)
	at org.apache.kafka.connect.runtime.WorkerSinkTask.deliverMessages(WorkerSinkTask.java:601)
	... 10 more`

// FailTaskAt makes a running task fail with the trace when the clock of the Connect reaches at, and fail again each time it is restarted
// (its cause stays, as Poison does): a failure that has a date in the history of a simulated cluster.
func (c *Connect) FailTaskAt(name string, id int, trace string, at time.Time) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil || id < 0 || id >= len(cn.tasks) {
		panic("fake connect: no such task")
	}
	cn.tasks[id].poison, cn.tasks[id].delay, cn.tasks[id].failAt = trace, PoisonDelay, at
}

// VideoAnalytics is the Connect cluster of the cluster video-analytics (the demo of the video): a sink of the sessionized clickstream
// to S3 whose task 1 fails at J-1 3:00 (Paris) and does not heal, a source of the accounts of the CRM and a sink of the campaigns to
// Elasticsearch, both running. now is the clock of the simulated cluster, end the date of the end of its replay (J0).
func VideoAnalytics(now func() time.Time, end time.Time) *Connect {
	c := New()
	c.SetClock(now)
	c.Add(Spec{
		Name: "s3-sink-clickstream", Type: "sink", Tasks: 2, Topics: []string{"web.clickstream.sessionized.v1"},
		Config: map[string]string{
			"connector.class": "io.confluent.connect.s3.S3SinkConnector", "tasks.max": "2", "topics": "web.clickstream.sessionized.v1",
			"s3.bucket.name": "shop-analytics-clickstream", "s3.region": "eu-west-3", "flush.size": "50000",
			"storage.class": "io.confluent.connect.s3.storage.S3Storage", "format.class": "io.confluent.connect.s3.format.parquet.ParquetFormat",
		},
	})
	c.Add(Spec{
		Name: "jdbc-source-crm-accounts", Type: "source", Tasks: 1, Topics: []string{"crm.accounts.snapshot.v1"},
		Config: map[string]string{
			"connector.class": "io.confluent.connect.jdbc.JdbcSourceConnector", "tasks.max": "1", "mode": "timestamp",
			"connection.url": "jdbc:postgresql://crm-db.shop.internal:5432/crm", "connection.user": "connect",
			"connection.password": "${file:/etc/connect/secrets/crm.properties:password}", "table.whitelist": "accounts",
			"timestamp.column.name": "updated_at", "topic.prefix": "crm.accounts.snapshot.v1",
		},
	})
	c.Add(Spec{
		Name: "elasticsearch-sink-campaigns", Type: "sink", Tasks: 2, Topics: []string{"marketing.campaign-events.v1"},
		Config: map[string]string{
			"connector.class": "io.confluent.connect.elasticsearch.ElasticsearchSinkConnector", "tasks.max": "2",
			"topics": "marketing.campaign-events.v1", "connection.url": "https://es.shop.internal:9200", "key.ignore": "true",
		},
	})
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		paris = time.UTC
	}
	e := end.In(paris)
	c.FailTaskAt("s3-sink-clickstream", 1, VideoTrace, time.Date(e.Year(), e.Month(), e.Day()-1, 3, 0, 0, 0, paris))
	return c
}
