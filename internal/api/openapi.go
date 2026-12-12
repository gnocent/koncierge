package api

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// openapiFiles holds the fragments of the API document: head.yaml (everything before the paths),
// components.yaml (the components other than the schemas) and domains/<domain>.yaml, one per domain, each a
// valid YAML document of its own: "paths:" with its paths, then "components:" and "  schemas:" with its schemas.
// Adding a domain is adding a file.
//
//go:embed openapi
var openapiFiles embed.FS

// OpenAPI is the API document, served on /api/v1/openapi.yaml: the fragments assembled once, at start-up, by
// concatenation of their text (head, paths of the domains in the order of their file names, components, schemas
// of the domains in the same order). A fragment of the wrong shape panics here.
var OpenAPI = assembleOpenAPI()

func assembleOpenAPI() []byte {
	read := func(name string) string {
		b, err := openapiFiles.ReadFile("openapi/" + name)
		if err != nil {
			panic("api: openapi fragment: " + err.Error())
		}
		s := string(b)
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		return s
	}
	entries, err := fs.ReadDir(openapiFiles, "openapi/domains")
	if err != nil {
		panic("api: openapi fragments: " + err.Error())
	}
	var paths, schemas strings.Builder
	for _, e := range entries {
		name := "domains/" + e.Name()
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			panic(fmt.Sprintf("api: openapi fragment %s: only domain files <name>.yaml are expected", name))
		}
		// The shape: "paths:", the paths (indented), "components:", "  schemas:", the schemas (indented).
		lines := strings.Split(strings.TrimSuffix(read(name), "\n"), "\n")
		cut := slices.Index(lines, "components:")
		if lines[0] != "paths:" || cut < 0 || cut+1 >= len(lines) || lines[cut+1] != "  schemas:" {
			panic(fmt.Sprintf("api: openapi fragment %s: must hold \"paths:\", then \"components:\" and \"  schemas:\" and nothing else", name))
		}
		for _, l := range slices.Concat(lines[1:cut], lines[cut+2:]) {
			if l != "" && l[0] != ' ' {
				panic(fmt.Sprintf("api: openapi fragment %s: %q is not indented under paths or schemas (only paths and components.schemas belong in a domain)", name, l))
			}
		}
		for _, l := range lines[1:cut] {
			paths.WriteString(l + "\n")
		}
		for _, l := range lines[cut+2:] {
			schemas.WriteString(l + "\n")
		}
	}
	return []byte(read("head.yaml") + "paths:\n" + paths.String() + read("components.yaml") + "  schemas:\n" + schemas.String())
}
