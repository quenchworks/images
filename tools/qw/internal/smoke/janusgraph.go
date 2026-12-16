package smoke

import (
	"strings"
	"time"
)

func init() {
	// JanusGraph Server on a read-only root with the default in-memory graph: Gremlin over HTTP reports the
	// version, writes two vertices and an edge, traverses it, and builds a composite index.
	register("janusgraph", func(t *T) {
		t.User("1001")
		name := t.Name("")
		t.Start(name, []string{"--read-only", "--tmpfs", "/tmp", "-p", "127.0.0.1:18182:8182"})
		const base = "http://127.0.0.1:18182/"
		q := func(gremlin string) (int, string) {
			return Post(base, "application/json", `{"gremlin":"`+gremlin+`"}`)
		}
		t.waitFor(120, time.Second, name, "Gremlin over HTTP never answered 200", func() bool {
			c, _ := q("1")
			return c == 200
		})
		if c, b := q("JanusGraph.version()"); c != 200 || (t.Want != "" && !strings.Contains(b, `"`+t.Want+`"`)) {
			t.Fatalf("JanusGraph.version(): %d %s (want %s)", c, b, t.Want)
		}
		if c, b := q("g.addV('person').property('name','ada').next(); g.addV('person').property('name','bob').as('b').V().has('name','ada').addE('knows').to('b').iterate(); g.tx().commit(); g.V().has('name','ada').out('knows').values('name')"); c != 200 || !strings.Contains(b, `"bob"`) {
			t.Fatalf("write and traverse: %d %s", c, b)
		}
		if c, b := q("mgmt=graph.openManagement(); mgmt.buildIndex('byName',Vertex.class).addKey(mgmt.getPropertyKey('name')).buildCompositeIndex(); mgmt.commit(); 'indexed'"); c != 200 || !strings.Contains(b, "indexed") {
			t.Fatalf("composite index: %d %s", c, b)
		}
	})
}
