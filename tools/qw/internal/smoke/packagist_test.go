package smoke

import "testing"

func TestPhpAffected(t *testing.T) {
	for _, c := range []struct {
		v, spec string
		want    bool
	}{
		{"4.0.4", ">=3.0.0,<=3.0.59|>=4.0.0,<=4.0.4", true}, {"v4.4.14", ">=4.3.2,<4.4.14", false}, {"2.0.0-beta1", "<2.0.0", true},
		{"3.0.60", ">=3.0.0,<=3.0.59|>=4.0.0,<4.0.5", false}, {"1.2", "=1.2.0", true}, {"1.2.0-p1", "<=1.2.0", false}, {"1.10.0", "<1.9", false},
	} {
		if got := phpAffected(phpKey(c.v), c.spec); got != c.want {
			t.Errorf("%s in %q: %v, want %v", c.v, c.spec, got, c.want)
		}
	}
	if phpKey("dev-main") != nil {
		t.Error("a branch has a key")
	}
}
