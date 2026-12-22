package bump

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/quenchworks/images/tools/qw/internal/core"
)

// The 2026-12-08 case: another chart (victoriametrics-operator) pins the victoriametrics image on the 1.156 line.
func TestChartLineDroppedOtherChart(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		p := filepath.Join(root, "charts", "quench", path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("victoriametrics/Chart.yaml", "appVersion: \"1.158.0\"\n")
	write("victoriametrics-operator/values.yaml", "  repository: ghcr.io/quenchworks/images/victoriametrics\n  tag: 1.156.0\n")
	old := core.ImagesRoot
	core.ImagesRoot = filepath.Join(root, "images")
	t.Cleanup(func() { core.ImagesRoot = old })
	if got := chartLineDropped("victoriametrics", []string{"1.153.0", "1.157.0", "1.158.0"}); got != "victoriametrics-operator 1.156.0" {
		t.Fatalf("got %q, want the operator's 1.156.0 pin", got)
	}
	if got := chartLineDropped("victoriametrics", []string{"1.153.0", "1.156.0", "1.157.0", "1.158.0"}); got != "" {
		t.Fatalf("got %q with the line kept", got)
	}
}
