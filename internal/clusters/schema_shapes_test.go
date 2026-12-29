package clusters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// shapeRegistry holds one subject, "s-value", whose version i has the fields texts[i-1] says.
type shapeRegistry struct {
	mu     sync.Mutex
	texts  []int // how many fields each version has
	id     int   // the identifier of the first version
	cut    bool  // the connection is cut on the text of a numbered version
	texted int   // how many numbered texts were asked
}

func (s *shapeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch path := r.URL.Path; {
	case path == "/subjects":
		fmt.Fprint(w, `["s-value"]`)
	case path == "/config":
		fmt.Fprint(w, `{"compatibilityLevel":"BACKWARD"}`)
	case path == "/mode":
		fmt.Fprint(w, `{"mode":"READWRITE"}`)
	case path == "/subjects/s-value/versions":
		list := make([]string, len(s.texts))
		for i := range list {
			list[i] = strconv.Itoa(i + 1)
		}
		fmt.Fprint(w, "["+strings.Join(list, ",")+"]")
	case strings.HasPrefix(path, "/subjects/s-value/versions/"):
		v := len(s.texts)
		if last := path[strings.LastIndex(path, "/")+1:]; last != "latest" {
			v, _ = strconv.Atoi(last)
			s.texted++
			if s.cut {
				panic(http.ErrAbortHandler)
			}
		}
		var fields []string
		for i := range s.texts[v-1] {
			fields = append(fields, fmt.Sprintf(`{\"name\":\"f%d\",\"type\":\"string\"}`, i))
		}
		fmt.Fprintf(w, `{"subject":"s-value","version":%d,"id":%d,"schema":"{\"type\":\"record\",\"name\":\"R\",\"fields\":[%s]}"}`, v, s.id+v, strings.Join(fields, ","))
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error_code":40408,"message":"no config"}`)
	}
}

func shapeRig(t *testing.T, texts ...int) (*rig, *shapeRegistry) {
	t.Helper()
	stub := &shapeRegistry{texts: texts, id: 10}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	r := newRig(t)
	r.run(2)
	cfg := config.SchemaRegistry{URLs: []string{srv.URL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, nil); err != nil {
		t.Fatal(err)
	}
	r.c.schemaSt = schemaState{}
	r.c.schemaTx = schemaTexts{}
	return r, stub
}

// shapes writes the counts of the versions, "?" for one not counted.
func (r *rig) shapes() string {
	var out []string
	for _, sh := range r.c.schemaSnapshot().subject["s-value"].Detail.Shapes {
		if sh.Fields == nil {
			out = append(out, "?")
		} else {
			out = append(out, strconv.Itoa(*sh.Fields))
		}
	}
	return strings.Join(out, " ")
}

func (r *rig) pass() {
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
}

func TestShapesAreReadOnceAndKept(t *testing.T) {
	r, stub := shapeRig(t, 2, 3, 1)
	r.pass()
	if got := r.shapes(); got != "2 3 1" || stub.texted != 3 {
		t.Fatalf("%s, %d texts", got, stub.texted)
	}
	v3 := r.c.schemaSnapshot().subject["s-value"].Detail.Shapes[2]
	if v3.Removed != 2 || v3.Added != 0 || v3.Backward == nil || !*v3.Backward || *v3.Forward {
		t.Errorf("%+v", v3)
	}
	r.c.schemaTx = schemaTexts{} // a restart forgets the texts, not the shapes
	r.c.schemaSt = schemaState{}
	r.pass()
	if got := r.shapes(); got != "2 3 1" || stub.texted != 3 {
		t.Errorf("after a restart: %s, %d texts", got, stub.texted)
	}
}

func TestShapesStayInTheirBudget(t *testing.T) {
	defer func(n int) { schemaShapeBudget = n }(schemaShapeBudget)
	schemaShapeBudget = 3
	r, stub := shapeRig(t, 1, 2, 3, 4, 5)
	r.pass()
	if got := r.shapes(); got != "? ? ? 4 5" || stub.texted != 3 {
		t.Fatalf("%s, %d texts", got, stub.texted)
	}
	r.pass()
	r.pass()
	if got := r.shapes(); got != "1 2 3 4 5" || stub.texted != 5 {
		t.Errorf("%s, %d texts", got, stub.texted)
	}
}

func TestShapesStopAtAnUnreachableText(t *testing.T) {
	r, stub := shapeRig(t, 1, 2, 3)
	stub.mu.Lock()
	stub.cut = true
	stub.mu.Unlock()
	r.pass()
	if got := r.shapes(); got != "? ? ?" || r.c.schemaSt.err != nil {
		t.Fatalf("%s, %v", got, r.c.schemaSt.err)
	}
	for _, sh := range r.c.schemaSnapshot().subject["s-value"].Detail.Shapes {
		if sh.Unread {
			t.Errorf("marked unreadable: %+v", sh)
		}
	}
	stub.mu.Lock() // the handler of the text that was cut may still be on its way out
	stub.cut = false
	stub.mu.Unlock()
	r.pass()
	if got := r.shapes(); got != "1 2 3" {
		t.Errorf("%s", got)
	}
}

func TestShapesOfASubjectMadeAgainAreReadAgain(t *testing.T) {
	r, stub := shapeRig(t, 1, 2)
	r.pass()
	stub.mu.Lock()
	stub.texts, stub.id = []int{4, 6}, 20
	stub.mu.Unlock()
	r.pass()
	if got := r.shapes(); got != "4 6" {
		t.Errorf("%s", got)
	}
}

func TestAGestureKeepsTheShapes(t *testing.T) {
	r, stub := shapeRig(t, 1, 2)
	r.pass()
	stub.mu.Lock()
	stub.texts = []int{1, 2, 3}
	stub.mu.Unlock()
	r.c.refreshSchemaSubject(r.ctx, "s-value")
	// the new version is left to the next pass, the known shapes are there
	if got := r.shapes(); got != "1 2 ?" {
		t.Errorf("%s", got)
	}
	r.pass()
	if got := r.shapes(); got != "1 2 3" {
		t.Errorf("then: %s", got)
	}
}
