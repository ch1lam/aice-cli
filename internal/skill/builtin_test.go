package skill

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuiltinSkillsAreValidAndDocumented(t *testing.T) {
	t.Parallel()

	skills, diags, err := Builtin()
	if err != nil {
		t.Fatalf("Builtin() error = %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Builtin() diags = %#v, want none", diags)
	}
	if len(skills) == 0 {
		t.Fatal("Builtin() returned no skills")
	}
	doc, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "The builtin skills are ")
	section, _, _ = strings.Cut(section, "\n\n")
	for _, item := range skills {
		if item.Source != SourceBuiltin || item.Dir != "" || item.Description == "" || item.Body == "" {
			t.Errorf("builtin %q = source %q, dir %q, description %d bytes, body %d bytes",
				item.Name, item.Source, item.Dir, len(item.Description), len(item.Body))
		}
		if !strings.Contains(section, "`"+item.Name+"`") {
			t.Errorf("docs/configuration.md builtin skills paragraph does not name %q", item.Name)
		}
	}
}

func TestBuiltinMatchesMapFSScan(t *testing.T) {
	t.Parallel()

	fixture := fstest.MapFS{}
	err := fs.WalkDir(builtinFS, "builtin", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(builtinFS, path)
		if err != nil {
			return err
		}
		fixture[strings.TrimPrefix(path, "builtin/")] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	embedded, embedDiags, err := Builtin()
	if err != nil {
		t.Fatalf("Builtin() error = %v", err)
	}
	mapped, mapDiags, err := Scan(fixture, SourceBuiltin, "")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}

	if len(embedDiags) != len(mapDiags) {
		t.Fatalf("diags embed=%#v map=%#v", embedDiags, mapDiags)
	}
	if len(embedded) != len(mapped) {
		t.Fatalf("skills embed=%#v map=%#v", embedded, mapped)
	}
	if len(embedded) == 0 {
		t.Fatal("no skills to compare")
	}
	if embedded[0].Name != mapped[0].Name ||
		embedded[0].Description != mapped[0].Description ||
		embedded[0].Source != mapped[0].Source ||
		embedded[0].Dir != mapped[0].Dir ||
		embedded[0].Body != mapped[0].Body {
		t.Fatalf("embed %#v != map %#v", embedded[0], mapped[0])
	}
}
