package fake

import (
	"encoding/json"
	"fmt"
)

// avroIncompatibilities checks a new schema against an older one in the
// direction of a level: BACKWARD means the new schema reads what the old one
// wrote, FORWARD that the old one reads what the new one writes, FULL both. It
// reads the fields of records and their types, nothing more; the schemas of
// other types are let through.
func avroIncompatibilities(direction string, old, updated schema) []string {
	if old.typ != updated.typ {
		return []string{fmt.Sprintf("Incompatibility{type:TYPE_MISMATCH, location:/, message:the type of the schema changes from %s to %s}", old.typ, updated.typ)}
	}
	if updated.typ != Avro {
		return nil
	}
	var o, n any
	if json.Unmarshal([]byte(old.text), &o) != nil || json.Unmarshal([]byte(updated.text), &n) != nil {
		return nil
	}
	var out []string
	if direction == "BACKWARD" || direction == "FULL" {
		out = append(out, avroReads(n, o, "")...)
	}
	if direction == "FORWARD" || direction == "FULL" {
		out = append(out, avroReads(o, n, "")...)
	}
	return out
}

// avroReads says why a reader cannot read what a writer wrote: a field it
// needs that the writer lacks and that has no default, or a type that differs.
func avroReads(reader, writer any, loc string) []string {
	r, rok := record(reader)
	w, wok := record(writer)
	if rok && wok {
		written := map[string]map[string]any{}
		for _, f := range fields(w) {
			written[fmt.Sprint(f["name"])] = f
		}
		var out []string
		for i, f := range fields(r) {
			name, at := fmt.Sprint(f["name"]), fmt.Sprintf("%s/fields/%d", loc, i)
			wf, ok := written[name]
			if !ok {
				if _, has := f["default"]; !has {
					out = append(out, fmt.Sprintf("Incompatibility{type:READER_FIELD_MISSING_DEFAULT_VALUE, location:%s, message:%s}", at, name))
				}
				continue
			}
			out = append(out, avroReads(f["type"], wf["type"], at+"/type")...)
		}
		return out
	}
	rn, wn := typeName(reader), typeName(writer)
	if rn == wn || promotes(wn, rn) {
		return nil
	}
	return []string{fmt.Sprintf("Incompatibility{type:TYPE_MISMATCH, location:%s, message:reader type: %s not compatible with writer type: %s}", loc, rn, wn)}
}

func record(x any) (map[string]any, bool) {
	m, ok := x.(map[string]any)
	return m, ok && m["type"] == "record"
}

func fields(record map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := record["fields"].([]any)
	for _, f := range list {
		if m, ok := f.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// typeName names a type: "string" for "string" and for {"type": "string"}, the
// JSON of the others.
func typeName(x any) string {
	if m, ok := x.(map[string]any); ok && len(m) == 1 {
		x = m["type"]
	}
	if s, ok := x.(string); ok {
		return s
	}
	b, _ := json.Marshal(x)
	return string(b)
}

// promotes says that Avro reads a value written as one type as another.
func promotes(writer, reader string) bool {
	switch writer {
	case "int":
		return reader == "long" || reader == "float" || reader == "double"
	case "long":
		return reader == "float" || reader == "double"
	case "float":
		return reader == "double"
	case "string":
		return reader == "bytes"
	case "bytes":
		return reader == "string"
	}
	return false
}
