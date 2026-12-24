package connect

import (
	"testing"
)

// Each form of a secret written in a text: what is read back holds none of it.
func TestNoFormOfSecretStaysInAText(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"quoted with spaces":       {`password="mon secret long" x`, `password="********" x`},
		"quoted with a comma":      {`{"password":"a,b"}`, `{"password":"********"}`},
		"quoted on two lines":      {"password='first\nsecond' x", "password='********' x"},
		"an escaped quote":         {`password="ab\"cd ef" x`, `password="********" x`},
		"no closing quote":         {"password=\"mon secret\nnext line", "password=\"********\nnext line"},
		"escaped JSON":             {`{\"password\":\"S3 cret\",\"a\":1}`, `{\"password\":\"********\",\"a\":1}`},
		"account without scheme":   {"cannot reach compte:motdepasse@hote:5432", "cannot reach compte:********@hote:5432"},
		"empty account, bare":      {"cannot reach :motdepasse@hote", "cannot reach :********@hote"},
		"empty account":            {"redis://:S3cret@hote:6379", "redis://:********@hote:6379"},
		"slash in the password":    {"amqp://u:pa/ss@h/v", "amqp://u:********@h/v"},
		"at in the password":       {"amqp://u:p@ss@h/v", "amqp://u:********@h/v"},
		"at in a bare password":    {"login u:p@ss@h", "login u:********@h"},
		"secret access key":        {"aws.secret.access.key=abcd1234", "aws.secret.access.key=********"},
		"secretKey":                {"secretKey=abcd1234", "secretKey=********"},
		"bearer":                   {"Authorization: Bearer eyJhbGci.x", "Authorization: Bearer ********"},
		"basic":                    {"Authorization: Basic dXNlcjpwdw==", "Authorization: Basic ********"},
		"token bearer":             {"token: Bearer eyJhbGci.x", "token: Bearer ********"},
		"list with accounts":       {"http://u1:p1xx@es1:9200,http://u2:p2xx@es2:9200", "http://u1:********@es1:9200,http://u2:********@es2:9200"},
		"list, spaces":             {"http://u1:p1xx@es1:9200, http://u2:p2xx@es2:9200", "http://u1:********@es1:9200, http://u2:********@es2:9200"},
		"list, the second only":    {"http://es1:9200,http://u:p2xx@es2:9200", "http://es1:9200,http://u:********@es2:9200"},
		"list, slash inside":       {"http://u1:p1/x@es1:9200;http://u2:p2/x@es2:9200", "http://u1:********@es1:9200;http://u2:********@es2:9200"},
		"list without schemes":     {"u1:p1xx@h1,u2:p2xx@h2:9200;u3:p3xx@h3", "u1:********@h1,u2:********@h2:9200;u3:********@h3"},
		"list, one scheme":         {"mongodb://u1:p1xx@h1:27017,h2:27017/db", "mongodb://u1:********@h1:27017,h2:27017/db"},
		"API key header":           {"Authorization: ApiKey abc123", "Authorization: ApiKey ********"},
		"Splunk header":            {"authorization=Splunk abcdef", "authorization=Splunk ********"},
		"unknown scheme":           {"Authorization: Maison abc-123, next", "Authorization: Maison ********, next"},
		"no scheme":                {"Authorization: abc-123", "Authorization: ********"},
		"parameters":               {"Authorization: AWS4-HMAC-SHA256 Credential=AK/x, Signature=fe5f\nnext", "Authorization: AWS4-HMAC-SHA256 ********\nnext"},
		"quoted header, no scheme": {`{"authorization":"abc123"}`, `{"authorization":"********"}`},
		"quoted header":            {`"Authorization":"Bearer eyJhbGci.x"`, `"Authorization":"********"`},
		"user info":                {"basic.auth.user.info=compte:motdepasse", "basic.auth.user.info=********"},
		"passphrase":               {"snowflake.private.key.passphrase=abcd", "snowflake.private.key.passphrase=********"},
		"API key":                  {"datadog.api_key=abcd1234 and apiKey: abcd", "datadog.api_key=******** and apiKey: ********"},
		"Azure":                    {"Endpoint=sb://h/;SharedAccessKeyName=root;SharedAccessKey=ab+c/d==;AccountKey=x==", "Endpoint=sb://h/;SharedAccessKeyName=root;SharedAccessKey=********;AccountKey=********"},
		"private key in JSON":      {`{"private_key_id":"77","private_key":"-----BEGIN PRIVATE KEY-----\nMIIab\n-----END PRIVATE KEY-----\n"}`, `{"private_key_id":"77","private_key":"********"}`},
		"private key":              {"bad key -----BEGIN RSA PRIVATE KEY-----\nMIIab\nMIIcd\n-----END RSA PRIVATE KEY----- here", "bad key -----BEGIN RSA PRIVATE KEY-----********-----END RSA PRIVATE KEY----- here"},
		"private key cut":          {"bad key -----BEGIN PRIVATE KEY-----\nMIIab", "bad key -----BEGIN PRIVATE KEY-----********"},
		// What is no secret stays readable.
		"certificate":       {"-----BEGIN CERTIFICATE-----\nMIIab\n-----END CERTIFICATE-----", ""},
		"a sentence":        {"password authentication failed for user X", ""},
		"no account":        {"http://hote:8083/connectors/a@b and https://h/x?mail=a@b", ""},
		"list of addresses": {"http://a:8083,http://b:8083/x@y", ""},
		"a file path":       {"cannot read /opt/kafka@3/plugins:/data/u@h and file:/srv/a@b", ""},
		"voters":            {"1@localhost:9093,2@h2:9093", ""},
		"oracle no account": {"jdbc:oracle:thin:@db:1521:orcl", ""},
		"authorization":     {"Authorization: denied on topic x", ""},
		"authorization, 1":  {"Authorization: denied", ""},
		"authorization, 2":  {"authorization:\nCaused by: x", ""},
		"authorization, 3":  {"TopicAuthorizationException: Not authorized to access topics: [x-1]", ""},
		"authorization, 4":  {"http.authorization.type=static", ""},
		"token, a password": {"password=token retry=3", "password=******** retry=3"},
		"no value":          {`password="" token.endpoint=https://idp/token`, ""},
	} {
		want := c.want
		if want == "" {
			want = c.in
		}
		if got := hideIn(c.in, nil); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		if got := scrub(c.in, nil); got != want {
			t.Errorf("%s (trace): %q, want %q", name, got, want)
		}
	}
}

func TestTheNameOfASettingSaysThatItIsASecret(t *testing.T) {
	for _, name := range []string{"value.converter.basic.auth.user.info", "producer.override.ssl.keystore.key", "snowflake.private.key", "azblob.account.key", "datadog.api_key", "apiKey", "http.headers.authorization", "headers.Authorization"} {
		if got, _ := MaskConfig(map[string]string{name: "motdepasse"}); got[name] != Masked {
			t.Errorf("%s = %q", name, got[name])
		}
	}
	for _, name := range []string{"key.converter", "aws.access.key.id", "ssl.truststore.certificates", "pk.fields", "message.key.columns", "table.name.format", "http.authorization.type"} {
		if got, _ := MaskConfig(map[string]string{name: "id"}); got[name] != "id" {
			t.Errorf("%s is hidden", name)
		}
	}
}

// A secret that starts another one is not replaced first, whatever the order of the settings.
func TestTheLongestSecretIsReplacedFirst(t *testing.T) {
	for _, secrets := range [][]string{{"changeit", "changeit2026"}, {"changeit2026", "changeit"}} {
		if got := hideIn("refused changeit2026 and changeit", secrets); got != "refused "+Masked+" and "+Masked {
			t.Errorf("%v: %s", secrets, got)
		}
	}
}
