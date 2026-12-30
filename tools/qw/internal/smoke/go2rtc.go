package smoke

import (
	"encoding/base64"
	"image/jpeg"
	"net/url"
	"strings"
	"time"
)

func init() {
	// On a read-only rootfs: no start without a password; a test picture from ffmpeg comes out as JPEG, MP4 and RTSP, and
	// goes to a second server over WebRTC. No password means no stream, from inside the container too. Another website
	// cannot write, programs other than ffmpeg do not start, and a stream survives a restart.
	register("go2rtc", func(t *T) {
		const base, far, pw = "http://127.0.0.1:19013", "http://127.0.0.1:19014", "Smoke-Admin-2026"
		u := t.User("1001")
		t.Contains(t.RunAny("-version"), t.Want, "go2rtc -version")
		for _, args := range [][]string{nil, {"-config", "api.username=admin"}, {"-config", "{api: {username: admin, password: only-the-api}}"}} {
			if out, code := t.RunCode([]string{"--read-only"}, args...); code == 0 || !strings.Contains(out, "has no password: set GO2RTC_PASSWORD") {
				t.Fatalf("it starts without a password %v: %d\n%s", args, code, out)
			}
		}

		network, a, b, data := t.Name("net"), t.Name("a"), t.Name("b"), t.Name("data")
		t.Docker("network", "create", network)
		t.Cleanup(func() { docker("rm", "-f", a, b); docker("volume", "rm", data); docker("network", "rm", network) })
		flags := []string{"--read-only", "--network", network, "-e", "GO2RTC_PASSWORD=" + pw}
		t.Start(a, append(flags, "-v", data+":/config", "-p", "127.0.0.1:19013:1984"))
		basic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+pw))}
		up := func(name, base string) {
			t.waitFor(30, time.Second, name, "/api never answered", func() bool { c, _ := DoH("GET", base+"/api", "", basic); return c == 200 })
		}
		up(a, base)

		wrong := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:guess"))}
		for _, p := range []string{"/", "/api", "/api/config", "/api/streams", "/api/frame.jpeg?src=cam"} {
			for _, h := range []map[string]string{nil, wrong} {
				if c, _ := DoH("GET", base+p, "", h); c != 401 {
					t.Fatalf("%s without the password: %d, want 401", p, c)
				}
			}
		}
		_, page := DoH("GET", base+"/", "", basic)
		t.Contains(page, "go2rtc", "the web page")

		cam := base + "/api/streams?name=cam&src=" + url.QueryEscape("ffmpeg:virtual?video&size=640x360&rate=10#video=h264")
		other := map[string]string{"Authorization": basic["Authorization"], "Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}
		if c, _ := DoH("PUT", cam, "", other); c != 403 {
			t.Fatalf("another website adds a stream: %d, want 403", c)
		}
		if c, b := DoH("PUT", base+"/api/streams?name=run&src="+url.QueryEscape("exec:/usr/bin/go2rtc"), "", basic); c != 400 {
			t.Fatalf("a program as a stream over the API: %d %s", c, b)
		}
		if c, b := DoH("PUT", cam, "", basic); c != 200 {
			t.Fatalf("add a stream: %d %s\n%s", c, b, t.Logs(a))
		}

		frame := func(when, name, base, src string) {
			t.waitFor(20, time.Second, name, when+": no picture", func() bool {
				_, b := DoH("GET", base+"/api/frame.jpeg?src="+src, "", basic)
				img, err := jpeg.Decode(strings.NewReader(b))
				return err == nil && img.Bounds().Dx() == 640
			})
		}
		frame("first start", a, base, "cam")
		if c, b := DoH("GET", base+"/api/stream.mp4?src=cam&duration=2", "", basic); c != 200 || len(b) < 5000 || !strings.Contains(b[:32], "ftyp") {
			t.Fatalf("two seconds of MP4: %d, %d bytes\n%s", c, len(b), t.Logs(a))
		}
		probe := func(login string) string {
			out, _ := docker("run", "--rm", "--network", network, "--entrypoint", "/usr/bin/ffprobe", t.Image, "-v", "error", "-rtsp_transport", "tcp",
				"-show_entries", "stream=codec_name,width", "-of", "csv=p=0", "rtsp://"+login+a+":8554/cam")
			return out
		}
		t.Contains(probe("admin:"+pw+"@"), "h264,640", "the stream over RTSP")
		for _, login := range []string{"", "admin:guess@"} {
			if out := probe(login); !strings.Contains(out, "401") {
				t.Fatalf("RTSP with the login %q: %s", login, out)
			}
		}
		if out, _ := docker("exec", a, "/usr/bin/ffprobe", "-v", "error", "http://127.0.0.1:1984/api/stream.mp4?src=cam"); !strings.Contains(out, "401") {
			t.Fatalf("from inside the container without a password: %s", out)
		}

		t.Start(b, append(flags, "--tmpfs", "/config:rw,uid=1001,gid=1001", "-p", "127.0.0.1:19014:1984"),
			"-config", "streams.far=webrtc:http://admin:"+pw+"@"+a+":1984/api/webrtc?src=cam")
		up(b, far)
		frame("over WebRTC to a second server", b, far, "far")

		if c, b := DoH("PATCH", base+"/api/config", "streams: {run: \"exec:/usr/bin/go2rtc -version\"}\n", basic); c != 200 {
			t.Fatalf("change the config: %d %s", c, b)
		}
		t.Docker("restart", a)
		up(a, base)
		frame("after a restart", a, base, "cam")
		// a stream that does not start gives an empty 200
		if _, b := DoH("GET", base+"/api/frame.jpeg?src=run", "", basic); strings.HasPrefix(b, "\xff\xd8") {
			t.Fatalf("a program from the config gives a picture")
		}
		logs := t.Logs(a)
		t.Contains(logs, "bin not in allow_paths", "the program from the config is refused")
		if strings.Contains(logs, pw) {
			t.Fatalf("the password is in the log")
		}
		t.Logf("smoke test passed (go2rtc %s: no start without a password; one stream as JPEG, MP4, RTSP and over WebRTC to a second server, kept across a restart; strangers, other websites and programs beside ffmpeg refused; password not logged; user %s)", t.Want, u)
	})
}
