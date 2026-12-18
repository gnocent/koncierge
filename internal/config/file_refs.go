package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

// FileRefs lists the files that the configuration names, by the YAML key of each (`_file` and `_files` keys:
// secrets, certificates, keystores, headers), the paths cleaned. A list, or a map of files, gives one entry per
// path. It opens nothing.
func FileRefs(cfg *Config) map[string][]string {
	out := map[string][]string{}
	if cfg == nil {
		return out
	}
	var walk func(v reflect.Value, path string, depth int)
	walk = func(v reflect.Value, path string, depth int) {
		for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
			if v.IsNil() {
				return
			}
			v = v.Elem()
		}
		if depth > 8 {
			return
		}
		switch {
		case v.Kind() == reflect.Struct && v.Type() != reflect.TypeOf(time.Time{}):
			for i := 0; i < v.NumField(); i++ {
				if name := yamlName(v.Type().Field(i)); name != "" {
					walk(v.Field(i), join(path, name), depth+1)
				}
			}
		case v.Kind() == reflect.Slice && isStructy(v.Type().Elem()):
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), path, depth+1)
			}
		case strings.HasSuffix(path, "_file") || strings.HasSuffix(path, "_files"):
			add := func(s string) {
				if s = strings.TrimSpace(s); s != "" {
					out[path] = append(out[path], filepath.Clean(s))
				}
			}
			switch v.Kind() {
			case reflect.String:
				add(v.String())
			case reflect.Slice:
				for i := 0; i < v.Len(); i++ {
					add(v.Index(i).String())
				}
			case reflect.Map:
				for _, k := range v.MapKeys() {
					add(v.MapIndex(k).String())
				}
			}
		}
	}
	walk(reflect.ValueOf(cfg), "", 0)
	return out
}
