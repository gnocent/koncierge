package clusters

import (
	"testing"

	"koncierge/internal/connect"
)

// What is at the other end is told by the class and the settings, and never carries a password.
func TestOutsideOf(t *testing.T) {
	for _, c := range []struct {
		class, key, value, system, place string
	}{
		{"io.confluent.connect.s3.S3SinkConnector", "s3.bucket.name", "shop-clicks", "s3", "shop-clicks"},
		{"io.confluent.connect.s3.S3SinkConnector", "", "", "s3", ""},
		{"io.confluent.connect.elasticsearch.ElasticsearchSinkConnector", "connection.url", "https://es:9200, http://u:S3cret@es2:9200", "elasticsearch", "es:9200,es2:9200"},
		{"io.confluent.connect.jdbc.JdbcSinkConnector", "connection.url", "jdbc:postgresql://wh:5432/warehouse?user=u&password=S3cret", "database", "postgresql://wh:5432/warehouse"},
		{"io.confluent.connect.jdbc.JdbcSourceConnector", "connection.url", "jdbc:postgresql://u:S3/cr@t@db/shop", "database", "postgresql://db/shop"},
		{"io.confluent.connect.jdbc.JdbcSourceConnector", "connection.url", "jdbc:sqlserver://db:1433;databaseName=x;password=S3cret", "database", "sqlserver://db:1433"},
		{"io.confluent.connect.jdbc.JdbcSourceConnector", "connection.url", "jdbc:oracle:thin:scott/S3:cret@//db:1521/svc", "database", "oracle:thin://db:1521/svc"},
		{"io.confluent.connect.jdbc.JdbcSourceConnector", "connection.url", "jdbc:oracle:thin:@db:1521:sid", "database", "oracle:thin:@db:1521:sid"},
		// Whatever is not read for sure as a protocol, a host, a port and a database says nothing.
		{"x.JdbcSinkConnector", "connection.url", "jdbc:db2://wh:50000/DWH:user=dw_app;password=x;", "database", ""},
		{"x.JdbcSinkConnector", "connection.url", "jdbc:db2://wh:50000/DWH:password=ab&cd;", "database", ""},
		{"x.JdbcSinkConnector", "connection.url", "jdbc:db2://wh:50000/DWH:password=ab@cd;", "database", ""},
		{"x.JdbcSinkConnector", "connection.url", "jdbc:mysql://address=(host=h)(user=u)/shop", "database", ""},
		{"x.JdbcSinkConnector", "connection.url", "jdbc:postgresql://u:p/a?s@db", "database", ""},
		{"x.JdbcSinkConnector", "connection.url", "jdbc:postgresql://u:123/a?s@db", "database", ""},
		{"x.ElasticsearchSinkConnector", "connection.url", "es:9200,token=S3cret", "elasticsearch", "es:9200"},
		{"io.debezium.connector.mysql.MySqlConnector", "database.hostname", "mysql.internal", "database", "mysql.internal"},
		{"org.apache.kafka.connect.file.FileStreamSinkConnector", "file", "/tmp/x", "other", "FileStreamSinkConnector"},
	} {
		got := outsideOf(connect.Connector{Class: c.class, Config: map[string]string{c.key: c.value}})
		if got.System != c.system || got.Place != c.place {
			t.Errorf("%s %q: %+v, want %s %q", c.class, c.value, got, c.system, c.place)
		}
	}
}
