package config_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ch1lam/aice-cli/internal/web"
	"github.com/ch1lam/aice-cli/internal/web/deepseek"
	"github.com/ch1lam/aice-cli/internal/web/exa"
)

// webConfigurationSection returns the Configuration section of docs/web.md,
// whose example and defaults the tests below hold to the code.
func webConfigurationSection(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "web.md"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows checkouts can use CRLF.
	document := strings.ReplaceAll(string(data), "\r\n", "\n")
	_, section, ok := strings.Cut(document, "\n## Configuration\n")
	if !ok {
		t.Fatal("web.md: missing ## Configuration")
	}
	section, _, ok = strings.Cut(section, "\n## ")
	if !ok {
		t.Fatal("web.md: Configuration is the last section")
	}
	return section
}

// exampleWebSettings is the documented example's web object, so tests built
// on it fail when the example stops loading.
func exampleWebSettings() map[string]any {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "web.md"))
	if err != nil {
		panic(err)
	}
	document := strings.ReplaceAll(string(data), "\r\n", "\n")
	_, block, ok := strings.Cut(document, "\n## Configuration\n")
	if ok {
		_, block, ok = strings.Cut(block, "```json\n")
	}
	if ok {
		block, _, ok = strings.Cut(block, "```")
	}
	if !ok {
		panic("web.md: Configuration has no json example")
	}
	var example struct {
		Web map[string]any `json:"web"`
	}
	if err := json.Unmarshal([]byte(block), &example); err != nil {
		panic(fmt.Sprintf("web.md: example: %v", err))
	}
	return example.Web
}

func TestWebDocumentationMatchesDefaults(t *testing.T) {
	section := webConfigurationSection(t)
	// Request paths are pinned by the adapters' exact-request tests.
	for _, provider := range []struct{ id, api, baseURL string }{
		{exa.ProviderID, exa.APIID, exa.DefaultBaseURL},
		{deepseek.ProviderID, deepseek.APIID, deepseek.DefaultBaseURL},
	} {
		row := fmt.Sprintf("| `%s` | `%s` | `%s` |", provider.id, provider.api, provider.baseURL)
		if !strings.Contains(section, row) {
			t.Errorf("web.md: provider defaults lack the row %q", row)
		}
	}
	pattern := "`" + strings.TrimSuffix(strings.TrimPrefix(web.InstanceIDPattern.String(), "^"), "$") + "`"
	if !strings.Contains(section, "Instance IDs match "+pattern) {
		t.Errorf("web.md: instance ID pattern is not %s", pattern)
	}
	bounds := fmt.Sprintf("`default_max_results` is %d–%d (default %d); the model may request %d–%d",
		web.MinResults, web.MaxResults, web.DefaultMaxResults, web.MinResults, web.MaxResults)
	if !strings.Contains(strings.Join(strings.Fields(section), " "), bounds) {
		t.Errorf("web.md: result bounds differ from %q", bounds)
	}
}
