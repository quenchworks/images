package smoke

import (
	"strings"
	"time"
)

func init() {
	register("postgis", func(t *T) {
		postgresLike(t)
		const pw = "qw-smoke-pass"
		name := t.Name("gis")
		t.Start(name, []string{"-e", "POSTGRES_PASSWORD=" + pw, "-e", "POSTGRES_DB=qwapp"})
		q := func(sql string) (string, error) {
			return docker("exec", "-e", "PGPASSWORD="+pw, name, "psql", "-h", "/var/run/postgresql", "-U", "postgres", "-d", "qwapp", "-v", "ON_ERROR_STOP=1", "-qtAc", sql)
		}
		t.waitFor(60, time.Second, name, "postgres did not become ready", func() bool { o, _ := q("select 1"); return o == "1" })
		out, err := q("create extension postgis; create extension postgis_topology; create extension vector; select postgis_full_version();")
		if err != nil {
			t.Fatalf("create extension: %v\n%s", err, out)
		}
		for _, w := range []string{"GEOS=", "PROJ=", "LIBXML=", "LIBJSON="} {
			t.Contains(out, w, "postgis_full_version")
		}
		// PROJ's database: a WGS84 point reprojected to Web Mercator
		if out, err = q("select round(st_x(st_transform(st_setsrid(st_makepoint(35.93, 31.95), 4326), 3857)))"); err != nil || lastLine(out) != "3999709" {
			t.Fatalf("st_transform 4326 -> 3857 gave %q (%v), want 3999709", out, err)
		}
		// GEOS and a GiST index: the nearest of two points, and a geography distance in km
		out, err = q("create table places (id int, g geometry(Point, 4326)); insert into places values (1, 'SRID=4326;POINT(35.93 31.95)'), (2, 'SRID=4326;POINT(2.35 48.86)');" +
			"create index on places using gist (g); select id from places order by g <-> 'SRID=4326;POINT(36 32)'::geometry limit 1;")
		if err != nil || lastLine(out) != "1" {
			t.Fatalf("GiST nearest neighbour wrong: %s %v", out, err)
		}
		if out, err = q("select round(st_distance(a.g::geography, b.g::geography) / 1000) from places a, places b where a.id = 1 and b.id = 2"); err != nil || !strings.HasPrefix(lastLine(out), "33") {
			t.Fatalf("Amman to Paris distance %q (%v), want 33xx km", out, err)
		}
		if out, err = q("select st_isvalid(st_buffer('POINT(0 0)'::geometry, 1)), st_asgeojson('POINT(1 2)'::geometry)"); err != nil || !strings.Contains(out, `t|{"type":"Point","coordinates":[1,2]}`) {
			t.Fatalf("GEOS buffer / GeoJSON: %q (%v)", out, err)
		}
		t.Logf("smoke test passed (postgres checks, PostGIS: full version, st_transform via PROJ, GiST nearest neighbour, geography distance, GEOS, GeoJSON)")
	})
}
