package smoke

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func init() {
	// Read-only root, nonroot: the public listener answers the health check and upgrades a
	// WebSocket handshake at /socketcluster/ (ws runs), and the internal listener serves /stats
	// only to a request signed with the shared key: unsigned and wrongly signed calls get 401.
	register("fleetbase-socket", func(t *T) {
		const key = "smoke-fleetbase-socket-key-0123456789"
		u := t.User("1001")
		name := t.Name("srv")
		t.Start(name, []string{"--read-only", "-p", "127.0.0.1:18179:8000", "-p", "127.0.0.1:18180:8001",
			"-e", "SOCKETCLUSTER_AUTH_KEY=" + key})
		t.WaitHTTP("http://127.0.0.1:18179/health-check", 60, name)
		t.Logf("health-check ok as uid %s", u)

		c, err := net.DialTimeout("tcp", "127.0.0.1:18179", 10*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		fmt.Fprint(c, "GET /socketcluster/ HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		line, _ := bufio.NewReader(c).ReadString('\n')
		c.Close()
		t.Contains(line, " 101 ", "WebSocket upgrade")

		mac := func(k, msg string) string {
			h := hmac.New(sha256.New, []byte(k))
			h.Write([]byte(msg))
			return hex.EncodeToString(h.Sum(nil))
		}
		stats := func(sig string) (int, string) {
			req, _ := http.NewRequest("GET", "http://127.0.0.1:18180/stats", nil)
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			req.Header.Set("X-Fleetbase-Timestamp", ts)
			if sig == "" {
				sig = mac(mac(key, "fleetbase-socket:publish"), ts+".")
			}
			if sig != "none" {
				req.Header.Set("X-Fleetbase-Signature", sig)
			}
			r, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
			if err != nil {
				t.Fatalf("stats: %v", err)
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(b)
		}
		if code, _ := stats("none"); code != 401 {
			t.Fatalf("unsigned /stats answered %d, want 401", code)
		}
		if code, _ := stats(strings.Repeat("0", 64)); code != 401 {
			t.Fatalf("wrongly signed /stats answered %d, want 401", code)
		}
		code, body := stats("")
		if code != 200 {
			t.Fatalf("signed /stats answered %d: %s", code, body)
		}
		t.Contains(body, "{", "stats JSON")
		t.Logf("signed /stats ok, unsigned and bad signatures refused")
	})
}
