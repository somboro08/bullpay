package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The published contract and the routes of the code must be the same set.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	route := regexp.MustCompile(`"(GET|POST|PUT|DELETE) (/[^"]*)"`)
	code := map[string]bool{}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		for _, m := range route.FindAllStringSubmatch(string(raw), -1) {
			code[m[1]+" "+m[2]] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../packages/openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec, path := map[string]bool{}, ""
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "  /") {
			path = strings.TrimSuffix(line[2:], ":")
		}
		for _, m := range []string{"get", "post", "put", "delete"} {
			if line == "    "+m+":" {
				spec[strings.ToUpper(m)+" "+path] = true
			}
		}
	}
	for r := range code {
		if !spec[r] {
			t.Errorf("route missing from openapi.yaml: %s", r)
		}
	}
	for r := range spec {
		if !code[r] {
			t.Errorf("openapi.yaml documents an unknown route: %s", r)
		}
	}
}
