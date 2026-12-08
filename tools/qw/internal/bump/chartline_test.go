package bump

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/quenchworks/images/tools/qw/internal/core"
)

// The 2026-12-08 case: victoriametrics-operator pins the victoriametrics image on the 1.156 line.
func TestChartLineDroppedOtherChart(t *testing.T) {
	core.ImagesRoot = "../../../.." // tools/qw/internal/bump -> the images checkout
	if _, err := os.Stat(filepath.Join(core.ImagesRoot, "..", "charts", "quench", "victoriametrics-operator", "values.yaml")); err != nil {
		t.Skip("no charts checkout beside images")
	}
	if got := chartLineDropped("victoriametrics", []string{"1.153.0", "1.157.0", "1.158.0"}); got != "victoriametrics-operator 1.156.0" {
		t.Fatalf("got %q, want the operator's 1.156.0 pin", got)
	}
	if got := chartLineDropped("victoriametrics", []string{"1.153.0", "1.156.0", "1.157.0", "1.158.0"}); got != "" {
		t.Fatalf("got %q with the line kept", got)
	}
}
