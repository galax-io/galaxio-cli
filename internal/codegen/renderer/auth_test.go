package renderer

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen/parser"
)

func TestRendererRenderWritesThePlaceOfAnAuthorization(t *testing.T) {
	t.Parallel()

	const source = "auth.postman_collection.json"
	collection, err := os.ReadFile(filepath.Join("testdata", source))
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", source, err)
	}
	spec, err := parser.NewPostmanParser().Parse(context.Background(), collection)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	output, err := NewRenderer().Render(spec, RenderOptions{Package: "org.example", Source: source})

	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	golden := os.DirFS(filepath.Join("testdata", "golden", "auth"))
	var want []string
	err = fs.WalkDir(golden, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			want = append(want, name)
		}
		return err
	})
	if err != nil {
		t.Fatalf("WalkDir() error = %v", err)
	}
	got := make([]string, 0, len(output.Files))
	for _, file := range output.Files {
		got = append(got, file.Path)
		content, err := fs.ReadFile(golden, file.Path)
		if err != nil {
			t.Errorf("ReadFile(%q) error = %v", file.Path, err)
			continue
		}
		if string(file.Content) != string(content) {
			t.Errorf("unexpected output for %s\nwant:\n%s\ngot:\n%s", file.Path, content, file.Content)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
	settings := []string{"token", "accessToken", "basicUsername", "basicPassword", "jwt", "apiKey", "userId", "exec", "jwtPrivateKeyFile", "type"}
	if !slices.Equal(output.Settings, settings) {
		t.Errorf("settings = %q, want %q", output.Settings, settings)
	}
}
