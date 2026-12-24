package connect

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The other side of the grammar: what holds no secret is read whole. In doubt the mask takes more, and what it takes
// wrongly is in TestWhatTheMaskTakesInDoubt, so that a change of it is seen.
func TestWhatHoldsNoSecretIsReadWhole(t *testing.T) {
	for _, text := range []string{
		"org.apache.kafka.connect.errors.ConnectException: Exiting WorkerSinkTask due to unrecoverable exception.\n\tat org.apache.kafka.connect.runtime.WorkerSinkTask.deliverMessages(WorkerSinkTask.java:635)\n\tat java.base/java.lang.Thread.run(Thread.java:1583)\nCaused by: java.net.ConnectException: Connection refused\n\t... 10 more",
		"org.apache.kafka.common.errors.TopicAuthorizationException: Not authorized to access topics: [orders-1]",
		"org.apache.kafka.common.errors.GroupAuthorizationException: Not authorized to access group: connect-orders",
		"org.apache.kafka.common.errors.SaslAuthenticationException: Authentication failed: Invalid username or password",
		"org.apache.kafka.common.errors.DelegationTokenExpiredException: the token expired",
		"com.acme.InvalidTokenException: nothing to read at 12:30:45",
		"\tat com.acme.TokenFilter.doFilter(TokenFilter.java:55) ~[connect-token-1.2.jar:?]",
		"\tat io.confluent.kafka.schemaregistry.client.security.basicauth.UserInfoCredentialProvider.configure(UserInfoCredentialProvider.java:41)",
		"FATAL: password authentication failed for user \"bob\"",
		"ORA-01017: invalid username/password; logon denied",
		"Access denied for user 'bob'@'10.0.0.4' (using password)",
		"org.postgresql.util.PSQLException: Connection to db.shop:5432 refused. Check that the hostname and port are correct",
		"jdbc:postgresql://db.shop:5432/shop?user=connect&ssl=true",
		"jdbc:sqlserver://db.shop:1433;databaseName=shop;encrypt=true",
		"jdbc:oracle:thin:@//db.shop:1521/svc",
		"authorization: denied on topic x",
		"Authorization: Failed. The broker closed the connection",
		"authorization = none",
		"http.authorization.type=static",
		"aws.access.key.id=AKIAEXAMPLE",
		`{"type":"service_account","project_id":"shop","private_key_id":"77ab","client_email":"etl@shop.iam.gserviceaccount.com","token_uri":"https://oauth2.googleapis.com/token"}`,
		"Endpoint=sb://hub.servicebus.windows.net/;SharedAccessKeyName=root",
		"sasl.oauthbearer.token.endpoint.url=https://idp.shop/oauth2/token",
		"token.endpoint=https://idp.shop:8443/token",
		"credentials.provider=com.amazonaws.auth.DefaultAWSCredentialsProviderChain",
		`{"analyzer":{"tokenizer":"standard","filter":["lowercase"]}}`,
		"-----BEGIN CERTIFICATE-----\nMIIDdzCCAl+gAwIBAgIEAgAAuTANBg==\n-----END CERTIFICATE-----",
		"https://es1:9200,https://es2:9200,https://es3:9200/orders",
		"https://es1:9200, https://es2:9200 and http://[::1]:9200/x",
		"cannot reach https://es1:9200: Connection refused, write to ops@shop.com",
		"no answer from http://connect-1:8083.",
		"cannot reach https://es1:9200 (write to ops@shop.com)",
		"kafka1:9092,kafka2:9092;kafka3:9092",
		"1@controller-1:9093,2@controller-2:9093,3@10.0.0.3:9093",
		"contact ops@shop.com, or Ops <ops@shop.com>",
		`{"mail":"ops@shop.com","name":"ops"}`,
		`{"url":"https://es1:9200","mail":"ops@shop.com"}`,
		`{"url":"https://es1:9200/x","hosts":["https://es2:9200"],"mail":"ops@shop.com"}`,
		`{\"url\":\"https://es1:9200\",\"mail\":\"ops@shop.com\"}`,
		"the address 'https://es1:9200' is down, write to 'ops@shop.com'",
		"<url>https://es1:9200</url><mail>ops@shop.com</mail>",
		"Invalid Authorization header: missing",
		"Invalid Authorization header: token is expired",
		"Unsupported record header: key is missing",
		"Invalid Authorization header: token has expired",
		"Map(authorization=false,topics=a)",
		`Unsupported record header: "key is missing"`,
		"Invalid value null for configuration azure.account.key: must be set",
		"Invalid value [hidden] for configuration ssl.key.password: Invalid password, too short",
		"Invalid value ${file:/etc/kc:pw} for configuration azure.account.key: must be Base64",
		"Invalid value 0 for configuration tasks.max: Value must be at least 1",
		"<ns:mail>bob@shop.com</ns:mail>",
		"Unexpected end of header value: 42",
		"Map(topics -> orders, tasks.max -> 2)",
		"Map(token.endpoint.url -> https://idp.shop/token, topics -> a)",
		"value.converter.basic.auth.credentials.source=USER_INFO",
		`{"url":"jdbc:oracle:thin:/","mail":"ops@shop.com"}`,
		"cannot read /opt/kafka@3/plugins:/data/u@h and file:/srv/a@b",
		"Field 'customer_key' of record with key: 42 and value: {\"id\":42,\"info\":\"x\"} is not known",
		"org.elasticsearch.ElasticsearchStatusException: [mapper_parsing_exception] failed to parse field [price] of type [long] in document with id '7'",
		"100% of 12 tasks, %20 encoded, 5%",
	} {
		if got := hideIn(text, nil); got != text {
			t.Errorf("%q\n gives %q", text, got)
		}
		if got, secrets := MaskConfig(map[string]string{"a.setting": text}); got["a.setting"] != text || len(secrets) > 0 {
			t.Errorf("as a setting, %q\n gives %q, secrets %q", text, got["a.setting"], secrets)
		}
	}
}

// The traces of testdata, but for the password that one of them holds.
func TestTheRecordedTracesAreReadWhole(t *testing.T) {
	n := 0
	err := filepath.WalkDir("testdata/traces", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		n++
		raw = bytes.ReplaceAll(raw, []byte("Sup3r-S3cret-Pw"), []byte(Masked)) // the one of target_auth.txt
		if got := hideIn(string(raw), nil); got != string(raw) {
			was, is := strings.Split(string(raw), "\n"), strings.Split(got, "\n")
			for i := range min(len(was), len(is)) {
				if was[i] != is[i] {
					t.Errorf("%s:%d\n %s\n %s", path, i+1, was[i], is[i])
				}
			}
		}
		return nil
	})
	if err != nil || n == 0 {
		t.Fatalf("%d traces, %v", n, err)
	}
}

// What the mask takes though it may be no secret: the form does not tell, and a leak costs more than a word.
func TestWhatTheMaskTakesInDoubt(t *testing.T) {
	for text, want := range map[string]string{
		"x.Z: Invalid value in column 3\n\tat a.B.c(B.java:1)\nCaused by: x.Y: no default for field password": "x.Z: Invalid value " + Masked + "\n\tat a.B.c(B.java:1)\nCaused by: x.Y: no default for field password",
		"Unexpected value for header [Authorization]: [Bearer x] from host es1":                               "Unexpected value for header [Authorization]: " + Masked,
		"Invalid value specified for configuration db.password, none was specified":                           "Invalid value " + Masked + " for configuration db.password, none was specified",
		"Invalid value Zq7wKVb8 for configuration azure.account.key: must be Base64":                          "Invalid value " + Masked + " for configuration azure.account.key: must be Base64",
		"Invalid value for configuration azure.account.key: Zq7wKVb8":                                         "Invalid value for configuration azure.account.key: " + Masked,
		`invalid header value: "Bearer Zq7wKVb8nM4t"`:                                                         `invalid header value: "` + Masked + `"`,
		"Authorization value: Bearer eyJhbGci\njava.lang.IllegalStateException":                               "Authorization value: Bearer " + Masked + "\njava.lang.IllegalStateException",
		"https://bob@es1:9200/x":                        "https://" + Masked + "@es1:9200/x",
		"https://bob:Autre-9@es1/x@y":                   "https://bob:" + Masked + "@y",
		"Authorization: abc-123 is not valid":           "Authorization: " + Masked,
		`{"authorization":"denied"}`:                    `{"authorization":"` + Masked + `"}`,
		"password.min.length=8":                         "password.min.length=" + Masked,
		"invalid password: must hold a digit":           "invalid password: " + Masked + " hold a digit",
		"password=null":                                 "password=" + Masked,
		"user:bob@shop.com":                             "user:" + Masked + "@shop.com",
		"password=abc12,def34 and 5":                    "password=" + Masked + " and 5",
		"jdbc:sqlserver://db:1433;user=a;password=x@yz": "jdbc:sqlserver://db:" + Masked,
	} {
		if got := hideIn(text, nil); got != want {
			t.Errorf("%q gives %q, want %q", text, got, want)
		}
	}
}

// A text made of refused settings is read once by value, not once by setting.
func TestRefusedSettingsAreLookedForOnceByValue(t *testing.T) {
	const n = 5000
	text := strings.Repeat("Invalid value Zq7wKVb8 for key token\n", n)
	if out, _ := refusedSpans(nil, text); len(out) > 3*n {
		t.Errorf("%d spans for %d settings", len(out), n)
	}
	if got := hideIn(text, nil); strings.Contains(got, "Zq7wKVb8") || strings.Count(got, Masked) != n {
		t.Errorf("%d masks for %d settings", strings.Count(got, Masked), n)
	}
}
