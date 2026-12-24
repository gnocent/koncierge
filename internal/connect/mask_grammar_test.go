package connect

import (
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The texts are not chosen: a small grammar composes them, and none may show a part of the secret it holds. What the
// form of a text cannot tell is left out of the grammar, and said where it is.

// usefulPart is how many characters of a secret in a row are a part worth having.
const usefulPart = 4

// leaked gives a useful part of the secret that the text shows.
func leaked(text, secret string) string {
	for i := 0; i+usefulPart <= len(secret); i++ {
		if strings.Contains(text, secret[i:i+usefulPart]) {
			return secret[i : i+usefulPart]
		}
	}
	return ""
}

// solid are the secrets without a space: each alphabet, then each sign inside, in front and behind.
// Two signs that write the next parameter (Zq7,Kw=x) are left out: nothing tells them from one.
func solid() []string {
	out := []string{"QwertzuiopAsdf", "zxcvbnmlkjhg", "XKCDQZWV", "48151623421337", "S3cr3tZ9x"}
	for _, sign := range strings.Split("/ : @ , ; # % + = & $ ! | . - _ ~ * ? ( ) [ ] { } ^ \\", " ") {
		out = append(out, "Zq7wK"+sign+"Vb8nM4t")
	}
	for _, sign := range strings.Split("/ : @ , ; # % + = & $ !", " ") {
		out = append(out, sign+"Zq7wKVb8", "Zq7wKVb8"+sign)
	}
	return append(out, "Zq7w/Kx:Vb8n@M4t#c", "Zq7w%2FKxVb%40M4tc")
}

// spaced are those that only quotes hold.
var spaced = []string{"Zq7wK Vb8nM4t Lp2x", "Zq7wK, Vb8nM4t; Lp2x=Rt5y", "Zq7wK\nVb8nM4t"}

// around are the texts that a secret is met in.
var surroundings = [][2]string{
	{"", ""},
	{"login failed for bob, ", " and no retry"},
	{"Connector config {user=bob, ", ", host=h1} contains no type"},
	{"\tat com.acme.Sink.open(Sink.java:42) ", "\nCaused by: java.io.IOException: closed"},
	{"cannot open jdbc:postgresql://db:5432/shop?user=bob&", "&ssl=true"},
}

// grammar calls try with each text, the secret it holds and the family it comes from.
func grammar(try func(family, text, secret string)) {
	secrets := solid()
	in := func(family, form, secret string) {
		for _, a := range surroundings {
			try(family, a[0]+form+a[1], secret)
		}
	}

	// A name, a separator, a value.
	var names []string
	add := func(words ...string) {
		for _, sep := range []string{".", "_", "-", "", " "} {
			name := strings.Join(words, sep)
			title := ""
			for i, w := range words {
				if i > 0 {
					title += sep
				}
				title += strings.ToUpper(w[:1]) + w[1:]
			}
			names = append(names, name, strings.ToUpper(name), title)
			if len(words) == 1 {
				names = append(names, "trustStore"+title, "db."+name)
				return
			}
		}
	}
	for _, w := range sensitiveWords {
		add(w)
	}
	for _, p := range [][]string{{"user", "info"}, {"private", "key"}, {"api", "key"}, {"account", "key"}, {"keystore", "key"}} {
		if !slices.Contains(sensitivePairs, strings.Join(p, "")) {
			panic("a pair that the grammar does not know")
		}
		add(p...)
	}
	names = append(names, "Authorization", "http.headers.authorization", "Proxy-Authorization", "aws.secret.access.key", "SharedAccessKey", "password.old", "tokens", "token.value", "client_secret_v2")
	for _, name := range names {
		for _, s := range secrets {
			for _, sep := range []string{"=", ":", " = ", ": ", " => ", " -> ", "->"} {
				in("name, bare value", name+sep+s, s)
			}
		}
		for _, s := range append(secrets, spaced...) {
			for _, q := range []string{`"`, `'`, `\"`, `\\\"`} {
				if strings.Contains(s, `\`) && q != `"` {
					continue // a backslash before a closing quote escapes it: only written so by mistake
				}
				try("name, quoted value", "refused "+name+"="+q+s+q+", next=1", s)
				try("name, quoted value", "refused "+name+": "+q+s+q, s)
				try("name, quoted value", "Map("+name+" -> "+q+s+q+", topics -> a)", s)
				try("name, JSON", "{"+q+"a"+q+":1,"+q+name+q+":"+q+s+q+","+q+"b"+q+":2}", s)
				try("name, JSON", "{ "+q+name+q+" : "+q+s+q+" }", s)
				try("name and value apart", "<add key="+q+name+q+" value="+q+s+q+"/>", s)
				try("name and value apart", "{"+q+"name"+q+":"+q+name+q+","+q+"value"+q+":"+q+s+q+"}", s)
			}
		}
	}
	for _, s := range secrets {
		if !strings.ContainsAny(s, "[]{}()") {
			in("in brackets", "headers={Authorization=[Basic "+s+"], a=[b]}", s)
			in("in brackets", `{"password":["`+s+`","`+s+`"]}`, s)
			in("in brackets", `{"secret":{"value":"`+s+`"}}`, s)
		}
		in("tag", "<password>"+s+"</password>", s)
	}

	// A header of an account, of any scheme.
	for _, name := range []string{"Authorization", "authorization", "AUTHORIZATION", "Proxy-Authorization", "http.headers.authorization"} {
		for _, scheme := range []string{"", "Basic", "Bearer", "bearer", "Digest", "Token", "ApiKey", "Api-Key", "api_key", "X-Token", "AWS4-HMAC-SHA256", "Negotiate", "NTLM", "GenieKey", "Maison", "Maison-2", "maison", "MACHIN", "Token Bearer"} {
			for _, s := range secrets {
				word := strings.TrimPrefix(scheme+" "+s, " ")
				for _, sep := range []string{": ", "=", ":", " : "} {
					in("header, "+scheme, name+sep+word, s)
				}
				for _, q := range []string{`"`, `'`, `\"`} {
					if strings.HasSuffix(s, `\`) {
						continue
					}
					in("header quoted, "+scheme, q+name+q+":"+q+word+q, s)
					in("header quoted whole, "+scheme, "-H "+q+name+": "+word+q, s)
				}
				if scheme != "" && scheme != "Basic" && scheme != "bearer" && scheme != "Bearer" {
					in("header with parameters, "+scheme, name+": "+scheme+` id="bob", realm="a b", response="`+s+`"`, s)
					in("header with parameters, "+scheme, name+": "+scheme+" Credential=AK/x, SignedHeaders=a;b, Signature="+s, s)
				}
			}
		}
	}
	for _, name := range []string{"X-Auth-Token", "x-api-key", "token"} {
		for _, scheme := range []string{"Basic", "Bearer", "Token", "ApiKey", "Api-Key", "api_key", "Digest", "Negotiate"} {
			for _, s := range secrets {
				in("other header, "+scheme, name+": "+scheme+" "+s, s)
			}
		}
	}

	// An address, alone or at each place of a list. A password of one to five digits and a slash is left out: it is a port and a path.
	for _, scheme := range []string{"https://", "jdbc:postgresql://", "mongodb+srv://", "//", ""} {
		for _, user := range []string{"admin", "", "me@corp.com", "svc-1.x"} {
			for _, host := range []string{"es2", "db.shop", "10.0.0.1", "[::1]"} {
				for _, tail := range []string{"", ":9200", ":9200/v1/x", "/db?a=b&c=d#e"} {
					for _, s := range secrets {
						if scheme == "" && s[0] == '/' {
							continue // file:/srv/a@b, plugins:/data/u@h: without a scheme it is a path
						}
						one := scheme + user + ":" + s + "@" + host + tail
						family := "address, scheme " + scheme
						try(family, one, s)
						try(family, "cannot reach "+one+" (refused)", s)
						try(family, `{"url":"`+one+`","mail":"a@b.c"}`, s)
						if host != "es2" {
							continue
						}
						for _, sep := range []string{",", ";", "|", " ", ", "} {
							for _, other := range []string{"es1", "es1:9200", "admin:Autre-9@es1:9200", "[::2]:9200", "es1/v1"} {
								if scheme == "" && (other == "es1/v1" || strings.Contains(s, "@") && strings.ContainsAny(s, ":,;|")) {
									continue // the @ of the password would end the account of a list as well as its own
								}
								o := scheme + other
								try("list, first, scheme "+scheme, one+sep+o, s)
								try("list, last, scheme "+scheme, o+sep+one, s)
								try("list, middle, scheme "+scheme, o+sep+one+sep+o, s)
								try("list, one scheme "+scheme, scheme+other+sep+strings.TrimPrefix(one, scheme), s)
							}
						}
					}
				}
			}
		}
	}
	for _, s := range secrets {
		if !strings.Contains(s, "@") { // the @ of the password would be taken for the one that ends the account
			try("address, cut before its end", "cannot reach https://es1,https://admin:"+s+"…", s)
		}
	}
	for _, s := range spaced[:1] {
		try("address, quoted with a space", "https://admin:Zq\""+s+"\"@es2:9200/x", s)
		try("address, quoted with a space", `{"url":"https://admin:`+s+`@es2:9200/x"}`, s)
	}
	for _, s := range secrets {
		if !strings.ContainsAny(s, ":/?#") {
			in("address, a token for account", "https://"+s+"@git.shop/x.git", s)
			in("address, a token for account", "https://"+s+":@git.shop/x.git", s)
		}
	}

	// A quote or an angle bracket in the password of an address, in any place of it. Without a scheme, one that starts
	// the password is left out: user:'bob@shop.com' is a name and an address. So are the figures and the @ before it.
	for _, sign := range []string{`"`, `'`, "`", "<", ">", `\"`} {
		for _, s := range []string{"Zq7wK" + sign + "Vb8nM4t", "2024" + sign + "Vb8nM4t", "Zq7w" + sign + "Kx9c" + sign + "Vb8n", "Zq7wKVb8" + sign, "2024" + sign, sign + "Zq7wKVb8", "Zq7w@Kx" + sign + "'Vb8nM4t", "Zq7wK" + sign + "}Vb8nM4t", "Zq7wK" + sign + "/Vb8nM4t", "Zq7wK!" + sign + "#Vb8nM4t"} {
			for _, user := range []string{"admin", "", "me@corp.com"} {
				for _, host := range []string{"es2", "db.shop:9200", "10.0.0.1:9200/v1/x"} {
					one := user + ":" + s + "@" + host
					for _, scheme := range []string{"https://", "jdbc:postgresql://"} {
						in("address, quote", scheme+one, s)
						try("address, quote", `{"url":"`+scheme+one+`","mail":"a@b.c"}`, s)
						try("address, quote", "'"+scheme+one+"' refused", s)
						for _, sep := range []string{",", ";", "|", " ", ", "} {
							for _, o := range []string{scheme + "es1", scheme + "es1:9200", scheme + "u:Autre-9@es1:9200"} {
								try("list, quote", o+sep+scheme+one, s)
								try("list, quote", scheme+one+sep+o, s)
								try("list, quote", o+sep+scheme+one+sep+o, s)
							}
						}
					}
					if !strings.HasPrefix(s, sign) && !strings.HasPrefix(s, "2024") && !strings.Contains(s, "@") {
						try("no scheme, quote", "cannot reach "+one, s)
						try("no scheme, quote", "es1:9200,"+one+",es3:9200", s)
					}
				}
			}
		}
	}

	// The signature of an address signed before, and its token.
	for _, s := range secrets {
		for _, name := range []string{"sig", "X-Amz-Signature", "Signature", "X-Goog-Signature", "x-amz-security-token", "X-Amz-Security-Token"} {
			in("signature", "https://acct.blob.core.windows.net/c/x?sv=2022-11-02&sp=rw&"+name+"="+s, s)
			in("signature", "403 for URL: https://b.s3.amazonaws.com/x?"+name+"="+s+"&X-Amz-Expires=60", s)
		}
	}

	// What the clients of HTTP say of a header that they refuse, a line break in it.
	for _, start := range []string{"Illegal character(s) in message header value: ", "Unexpected char 0x0a at 12 in Authorization value: ", "Invalid Authorization header: ", "Invalid value for header [Authorization]: ", "Authorization header value: ", "bad request header: ", "bad Proxy-Authorization header = "} {
		for _, scheme := range []string{"Basic", "Bearer", "Token", "Api-Key", "Digest", "Negotiate"} {
			for _, s := range secrets {
				in("header in a message, "+scheme, start+scheme+" "+s, s)
			}
		}
		for _, nl := range []string{"\n", "\r\n"} {
			s := "YWRtaW46WnE3d0tW" + nl + "Yjg3TXhQcVpr" + nl + "Mx3cLp9dRt=="
			try("header in a message, two lines", "java.lang.IllegalArgumentException: "+start+"Basic "+s+"\n\tat java.base/x.Y.z(Y.java:1)", s)
			try("header in a message, two lines", start+"Basic "+s, s)
			// A token has points, and its second line may be a long one.
			for _, more := range []string{"OiJIUzI1.eyJzdWIi.Zq7wKVb8", "i9.Zq7wKVb8nM4t", "eyJzdWIi.Zq7wKVb8", strings.Repeat("Zq7wKVb8nM4t", 40), "Zq7wKVb8.nM4tLp2x" + nl + "Rt5yMx3c"} {
				s := "eyJhbGci" + nl + more
				try("header in a message, a token on lines", start+"Bearer "+s+"\n\tat java.base/x.Y.z(Y.java:1)", s)
				try("header in a message, a token on lines", start+"Bearer "+s, s)
			}
		}
	}
	// The same between quotes or brackets, as the client of the JDK does.
	for _, start := range []string{"java.lang.IllegalArgumentException: invalid header value: ", "bad request header: ", "Invalid Authorization header: ", "Unexpected value for header [Authorization]: "} {
		for _, q := range [][2]string{{`"`, `"`}, {`'`, `'`}, {`\"`, `\"`}, {"[", "]"}, {"(", ")"}} {
			for _, scheme := range []string{"Basic", "Bearer", "Token", "Key", "Api-Key", "Digest"} {
				for _, s := range secrets {
					in("header in a message, quoted", start+q[0]+scheme+" "+s+q[1], s)
				}
				two := "YWRtaW46\nWnE3d0tWYjg="
				try("header in a message, quoted, two lines", start+q[0]+scheme+" "+two+q[1]+"\n\tat java.base/x.Y.z(Y.java:1)", two)
			}
		}
	}

	// What Kafka says of a setting that it refuses: the value first, then the name, and again in the reason.
	for _, s := range append(secrets, spaced...) {
		for _, name := range []string{"azure.account.key", "db.password", "x.secret"} {
			for _, q := range []string{"", "'", `"`} {
				for _, why := range []string{"", ": must be Base64", ": " + s + " is not Base64", ": String must be one of: a, b"} {
					in("the value first", "org.apache.kafka.common.config.ConfigException: Invalid value "+q+s+q+" for configuration "+name+why, s)
				}
				in("the value first", "Illegal value "+q+s+q+" for property '"+name+"'", s)
			}
		}
	}
	// An exception in another one, and the name in the cause.
	for _, s := range secrets {
		for _, x := range [][2]string{{"", ": invalid value specified for configuration db.password"}, {"", ": invalid value [hidden] for configuration db.password: must be hex"},
			{"", " (unexpected value type) for configuration db.password"}, {"", "\n\tat a.B.c(B.java:1)\nCaused by: x.Y: bad format for configuration db.password"},
			{"in column 3\n\tat a.B.c(B.java:1)\nCaused by: x.Y: Invalid value ", " for configuration db.password: must be hex"}} {
			try("the value first, in another exception", "java.lang.X: Invalid value "+x[0]+s+x[1], s)
		}
		try("a header in parentheses, then its parameters", `Authorization: (Digest) username="u", response="`+s+`"`, s)
	}
	// What follows the name is the value too, when it does not start as a reason does.
	for _, s := range secrets {
		for _, name := range []string{"token", "db.password", "http.headers.authorization"} {
			for _, v := range []string{"", "[hidden]", "null", "found", "in response"} {
				for _, scheme := range []string{"", "Bearer ", "Basic "} {
					try("the value after a refused name", "Invalid value "+v+" for configuration "+name+": "+scheme+s, s)
					try("the value after a refused name", "Unexpected value "+v+" for key '"+name+"': "+scheme+s+" at line 3", s)
				}
			}
		}
	}

	// Two signs in the secret, after letters or a figure. Left out, for nothing tells them from what surrounds the secret:
	// the next parameter (Zq7;Kx=y), and in a list without a scheme the end of an account (Zq7@Kx,y).
	signs := strings.Split("/ : @ , ; # % + = & $ ! |", " ")
	for _, start := range []string{"Zq7wK", "4", "7Zq"} {
		for _, a := range signs {
			for _, b := range signs {
				s := start + a + "Vb8n" + b + "M4tLp"
				if !strings.Contains(",;&|", a) || b != "=" {
					in("two signs, a value", "password="+s, s)
					in("two signs, a header", "Authorization: Bearer "+s, s)
					in("two signs, a parameter", "https://es1/x?a=1&token="+s+"&b=2", s)
				}
				try("two signs, an address", "https://es1:9200,https://admin:"+s+"@es2:9200/x,https://es3", s)
				in("two signs, Oracle", "jdbc:oracle:thin:scott/"+s+"@db:1521:orcl", s)
				if a != "@" || !strings.Contains(",;|", b) {
					try("two signs, no scheme", "es1:9200,admin:"+s+"@es2:9200,es3:9200", s)
				}
			}
		}
	}

	// Oracle, JAAS, a private key.
	for _, s := range append(secrets, "Zq7wK Vb8nM4t", "Zq7wK'Vb8n<M4t>x") {
		if strings.Contains(s, `\`) {
			continue
		}
		for _, q := range []string{`"`, `\"`} {
			for _, user := range []string{"scott", q + "Scott" + q, ""} {
				in("Oracle, quoted", "jdbc:oracle:thin:"+user+"/"+q+s+q+"@db:1521:orcl", s)
				try("Oracle, quoted and cut", "refused jdbc:oracle:thin:"+user+"/"+q+s, s)
				in("Oracle, quoted", "jdbc:oracle:oci:"+user+"/"+q+s+q+"@//db:1521/svc", s)
			}
		}
	}
	for _, s := range secrets {
		for _, host := range []string{"db:1521:orcl", "//db:1521/svc", "(DESCRIPTION=(ADDRESS=(HOST=db)(PORT=1521)))", "tns_name"} {
			in("Oracle", "jdbc:oracle:thin:scott/"+s+"@"+host, s)
			in("Oracle", "url=JDBC:ORACLE:oci:scott/"+s+"@"+host, s)
		}
		for _, q := range []string{`"`, `'`, `\"`} {
			if strings.HasSuffix(s, `\`) {
				continue
			}
			module := "org.apache.kafka.common.security.plain.PlainLoginModule required username=" + q + "u" + q + " password=" + q + s + q + ";"
			in("JAAS", module, s)
			in("JAAS", "sasl.jaas.config="+module, s)
			in("JAAS", "sasl.jaas.config = x.LoginModule required entry="+q+s+q+" b="+q+"c"+q+";", s)
		}
	}
	for _, kind := range []string{"", "RSA ", "ENCRYPTED ", "EC "} {
		for _, nl := range []string{"\n", `\n`, " ", "\r\n"} {
			body := "MIIEvQIBADANBg" + nl + "kqhkiG9w0BAQ+/EFAASC=="
			for _, end := range []string{nl + "-----END " + kind + "PRIVATE KEY-----", "", nl + "-----EN"} {
				key := "-----BEGIN " + kind + "PRIVATE KEY-----" + nl + body + end
				try("private key", "bad key "+key, body)
				try("private key", "ssl.keystore.key="+key, body)
				try("private key", `{"private_key":"`+key+`"}`, body)
			}
		}
	}
}

// encoded writes as %xx all that is neither a letter nor a digit.
func encoded(text string) string {
	var out strings.Builder
	for i := range len(text) {
		if isAlnum(text[i]) {
			out.WriteByte(text[i])
		} else {
			fmt.Fprintf(&out, "%%%02X", text[i])
		}
	}
	return out.String()
}

func TestNoTextOfTheGrammarShowsItsSecret(t *testing.T) {
	type composed struct {
		n                    int
		family, text, secret string
	}
	type failure struct {
		times, first int
		shown        string
	}
	var mu sync.Mutex
	failed := map[string]failure{}
	fail := func(c composed, family, shown string) {
		mu.Lock()
		defer mu.Unlock()
		f, ok := failed[family]
		if f.times++; !ok || c.n < f.first {
			f.first, f.shown = c.n, shown
		}
		failed[family] = f
	}
	check := func(c composed) {
		got := hideIn(c.text, nil)
		if leaked(got, c.secret) != "" {
			fail(c, c.family, fmt.Sprintf("%q gives %q", c.text, got))
			return
		}
		// What is masked and read again (the events already recorded are) is not masked further.
		if again := hideIn(got, nil); again != got {
			fail(c, "read twice", fmt.Sprintf("%q gives %q then %q", c.text, got, again))
		}
	}
	start, texts := time.Now(), 0
	batches := make(chan []composed, 64)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for batch := range batches {
				for _, c := range batch {
					check(c)
				}
			}
		})
	}
	var batch []composed
	grammar(func(family, text, secret string) {
		texts++
		if batch = append(batch, composed{texts, family, text, secret}); len(batch) == 1024 {
			batches <- batch
			batch = nil
		}
	})
	batches <- batch
	close(batches)
	workers.Wait()
	t.Logf("%d texts in %s", texts, time.Since(start).Round(time.Millisecond))
	for _, family := range slices.Sorted(maps.Keys(failed)) {
		t.Errorf("%s: %d texts, the first: %s", family, failed[family].times, failed[family].shown)
	}
}

// What is encoded as %xx is read decoded, in the text and in what is left of it.
func TestNoEncodedTextShowsItsSecret(t *testing.T) {
	for _, s := range solid() {
		for _, text := range []string{
			"GET /cb?to=" + encoded("https://admin:"+s+"@es2:9200/x") + "&b=1 failed",
			"body user%3Dbob%26password%3D" + encoded(s) + "%26ssl%3Dtrue",
			`{"error":"password\u003d` + strings.ReplaceAll(s, "&", `\u0026`) + `\u0026ssl\u003dtrue"}`,
			"https://admin:" + encoded(s) + "@es2:9200/x",
			"https://es1/x?token=" + encoded(s) + "&b=1",
		} {
			got := hideIn(text, nil)
			plain, _ := unescape(got)
			if leaked(got, s) != "" || leaked(plain, s) != "" {
				t.Errorf("%q gives %q", text, got)
			}
		}
	}
}

// BenchmarkHideIn masks a trace of 2 KiB whose connector has three secrets: the search of the journal reads thousands.
func BenchmarkHideIn(b *testing.B) {
	var trace strings.Builder
	trace.WriteString("java.sql.SQLException: login failed for https://admin:S3cret@es2:9200, password=S3cret-2 and token: abc123")
	for i := 0; trace.Len() < 2048; i++ {
		fmt.Fprintf(&trace, "\n\tat org.apache.kafka.connect.runtime.WorkerSinkTask.poll(WorkerSinkTask.java:%d)", i)
	}
	for name, secrets := range map[string][]string{"form": nil, "form and values": {"S3cret-2", "Autre-mot-9", "abc123"}} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(trace.Len()))
			for b.Loop() {
				hideIn(trace.String(), secrets)
			}
		})
	}
}
