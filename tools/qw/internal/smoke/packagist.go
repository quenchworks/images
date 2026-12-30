package smoke

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Packagist lists advisories for Composer packages that Trivy does not know: Trivy reads GitHub's reviewed list only
// (images#364). Every PHP image is checked here after its boot test, so locally and in the build before publishing.
// apps/<app>/packagist-holds has the exceptions, one a line: "<advisory id> <date> <why>".

var phpVer = regexp.MustCompile(`(?i)^v?(\d+(?:\.\d+)*)(?:[-.]?(alpha|beta|rc|patch|pl|p)\.?(\d*))?`)
var phpCond = regexp.MustCompile(`(>=|<=|!=|==|<|>|=)?\s*(v?\d[^\s,|]*)`)

// phpKey turns a version into something that sorts, or nil for a branch such as dev-main.
func phpKey(v string) []int {
	m := phpVer.FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	k := make([]int, 7)
	for i, s := range strings.Split(m[1], ".") {
		if i < 5 {
			k[i], _ = strconv.Atoi(s)
		}
	}
	switch strings.ToLower(m[2]) {
	case "alpha":
		k[5] = -3
	case "beta":
		k[5] = -2
	case "rc":
		k[5] = -1
	case "patch", "pl", "p":
		k[5] = 1
	}
	k[6], _ = strconv.Atoi(m[3])
	return k
}

// phpAffected says whether a version is in a range such as ">=3.0.0,<=3.0.59|>=4.0.0,<4.0.5".
func phpAffected(k []int, spec string) bool {
	for _, alt := range strings.Split(strings.ReplaceAll(spec, "||", "|"), "|") {
		ok := true
		for _, c := range phpCond.FindAllStringSubmatch(alt, -1) {
			d := slices.Compare(k, phpKey(c[2]))
			switch c[1] {
			case ">=":
				ok = ok && d >= 0
			case "<=":
				ok = ok && d <= 0
			case "<":
				ok = ok && d < 0
			case ">":
				ok = ok && d > 0
			case "!=":
				ok = ok && d != 0
			default:
				ok = ok && d == 0
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func packagistGet(u string, into any) error {
	var err error
	for i := range 3 {
		time.Sleep(time.Duration(i*5) * time.Second)
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("User-Agent", "quenchworks-gate")
		var r *http.Response
		if r, err = (&http.Client{Timeout: time.Minute}).Do(req); err != nil {
			continue
		}
		b, e := io.ReadAll(r.Body)
		r.Body.Close()
		if err = e; err == nil && r.StatusCode != 200 {
			err = fmt.Errorf("HTTP %d", r.StatusCode)
		}
		if err == nil {
			return json.Unmarshal(b, into)
		}
	}
	return err
}

type composerPkg struct{ Name, Version string }

// composerPackages reads every vendor/composer/installed.json in the image.
func (t *T) composerPackages() []composerPkg {
	id := t.Docker("create", t.Image, "/nonexistent")
	defer docker("rm", id)
	c := exec.Command("docker", "export", id)
	r, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatalf("docker export: %v", err)
	}
	seen := map[composerPkg]bool{}
	for tr := tar.NewReader(r); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("docker export: %v", err)
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, "composer/installed.json") {
			continue
		}
		b, _ := io.ReadAll(tr)
		var list struct{ Packages []composerPkg }
		if json.Unmarshal(b, &list) != nil {
			json.Unmarshal(b, &list.Packages) // Composer 1 wrote the bare list
		}
		for _, p := range list.Packages {
			seen[p] = true
		}
	}
	io.Copy(io.Discard, r)
	c.Wait()
	out := make([]composerPkg, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name+out[i].Version < out[j].Name+out[j].Version })
	return out
}

func (t *T) packagist() {
	dir := filepath.Join("..", "..", "apps", t.App)
	if recipe, _ := os.ReadFile(filepath.Join(dir, "melange.yaml")); !bytes.Contains(recipe, []byte("php")) {
		return
	}
	pkgs := t.composerPackages()
	if len(pkgs) == 0 {
		return
	}
	holds, _ := os.ReadFile(filepath.Join(dir, "packagist-holds"))
	vex, _ := os.ReadFile(filepath.Join(dir, "vex.openvex.json"))
	type advisory struct {
		AdvisoryID, AffectedVersions, Title string
		CVE                                 string
		Sources                             []struct{ RemoteID string }
	}
	known := map[string][]advisory{}
	for part := range slices.Chunk(pkgs, 80) {
		q := url.Values{}
		for _, p := range part {
			q.Add("packages[]", p.Name)
		}
		var raw struct{ Advisories json.RawMessage }
		if err := packagistGet("https://packagist.org/api/security-advisories/?"+q.Encode(), &raw); err != nil {
			t.Fatalf("Packagist did not answer: %v", err)
		}
		some := map[string][]advisory{}
		json.Unmarshal(raw.Advisories, &some) // an empty answer is [] and not {}
		for n, a := range some {
			known[n] = a
		}
	}
	var open []string
	held := 0
	for _, p := range pkgs {
		k := phpKey(p.Version)
		if k == nil {
			continue // a branch has no place in a range
		}
		for _, a := range known[p.Name] {
			if !phpAffected(k, a.AffectedVersions) {
				continue
			}
			ids := []string{a.AdvisoryID, a.CVE}
			for _, s := range a.Sources {
				ids = append(ids, s.RemoteID)
			}
			if slices.ContainsFunc(ids, func(id string) bool {
				return id != "" && (bytes.Contains(holds, []byte(id+" ")) || bytes.Contains(vex, []byte(`"`+id+`"`)))
			}) {
				held++
				continue
			}
			// like the Trivy gate: only what a released version fixes stops the build
			var meta struct{ Packages map[string][]composerPkg }
			if err := packagistGet("https://repo.packagist.org/p2/"+p.Name+".json", &meta); err != nil {
				t.Fatalf("Packagist did not answer for %s: %v", p.Name, err)
			}
			var fix []int
			name := ""
			for _, r := range meta.Packages[p.Name] {
				if x := phpKey(r.Version); x != nil && x[5] >= 0 && slices.Compare(x, k) > 0 && !phpAffected(x, a.AffectedVersions) && (fix == nil || slices.Compare(x, fix) < 0) {
					fix, name = x, r.Version
				}
			}
			if fix != nil {
				open = append(open, fmt.Sprintf("%s %s -> %s  %s  %s", p.Name, p.Version, name, strings.Join(slices.DeleteFunc(ids, func(s string) bool { return s == "" }), " "), a.Title))
			}
		}
	}
	if len(open) > 0 {
		t.Fatalf("Packagist: %d open advisories with a fix (hold one with a dated reason in apps/%s/packagist-holds):\n%s", len(open), t.App, strings.Join(open, "\n"))
	}
	t.Logf("Packagist: %d Composer packages, no open advisory with a fix, %d held", len(pkgs), held)
}
