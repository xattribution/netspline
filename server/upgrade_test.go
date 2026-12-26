package main

// One state folder under a released version, this one as its own Connect server, the
// released one again and this one again. Everything made at the start has to work each
// time. ci/upgrade-test.sh builds the two programs and runs this.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"netspline/internal/kept"
)

type release struct {
	t            *testing.T
	dir          string
	home, public string
	cmd          *exec.Cmd
	log          *os.File
}

func (r *release) start(program string, env ...string) {
	r.t.Helper()
	cmd := exec.Command(program)
	// both programs get the settings as people have them from before
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.dir, "TZ=UTC", "BURROW_ADDR=" + r.home, "BURROW_PUBLIC_ADDR=" + r.public, "BURROW_SCAN_HOURS=6",
		"BURROW_DATA=" + r.dir + "/data", "BURROW_DROP=" + r.dir + "/data/Drop", "BURROW_STATE=" + r.dir + "/state"}, env...)
	cmd.Stdout, cmd.Stderr = r.log, r.log
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	r.cmd = cmd
	c := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	if err := soon(func() error {
		resp, err := c.Get("https://" + r.home + "/healthz")
		if err == nil {
			resp.Body.Close()
		}
		return err
	}); err != nil {
		r.t.Fatal(program, "doesn't start:", err)
	}
}

func (r *release) stop() {
	if r.cmd == nil {
		return
	}
	_ = r.cmd.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() { done <- r.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		_ = r.cmd.Process.Kill()
		r.t.Error("it didn't stop when asked to")
		<-done
	}
	r.cmd = nil
}

// upgrade gives the two programs, a state folder with some files next to it, and a client for
// the three names this server has.
func upgrade(t *testing.T) (older, newer string, r *release, h *hostEnv) {
	t.Helper()
	older, newer = os.Getenv("NETSPLINE_TEST_OLDER"), os.Getenv("NETSPLINE_TEST_NEWER")
	if older == "" || newer == "" {
		t.Skip("run ci/upgrade-test.sh")
	}
	free := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		return ln.Addr().String()
	}
	r = &release{t: t, dir: t.TempDir(), home: free(), public: free()}
	for f, body := range map[string]string{"DOCS/plan.txt": "the plan", "DOCS/taxes/2025.txt": "taxes", "PHOTOS/cat.txt": "a cat", "Drop/.keep": ""} {
		p := filepath.Join(r.dir, "data", f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(filepath.Join(r.dir, "state"), 0o755)
	var err error
	if r.log, err = os.Create(filepath.Join(r.dir, "log")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.stop()
		if t.Failed() {
			b, _ := os.ReadFile(r.log.Name())
			t.Logf("what they said:\n%s", b)
		}
	})
	h = &hostEnv{t: t, header: kept.Header, tr: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		to := r.public
		if strings.HasPrefix(addr, "home.test:") {
			to = r.home
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", to)
	}}}
	return older, newer, r, h
}

// setupKey is the one the last start printed.
func (r *release) setupKey() string {
	r.t.Helper()
	logged, _ := os.ReadFile(r.log.Name())
	key := regexp.MustCompile(`Setup key: (\S+)`).FindSubmatch(logged)
	if key == nil {
		r.t.Fatalf("no setup key in the log: %s", logged)
	}
	return string(key[1])
}

func TestUpgrade(t *testing.T) {
	older, newer, r, h := upgrade(t)

	// ---- the released version, as someone uses it ----
	r.start(older)
	ben := h.browser("192.168.5.7")
	ben.want(200, "POST", homeURL+"/api/setup", map[string]any{"user": "ben", "password": goodPass, "public_url": shareURL, "roots": []string{"DOCS", "PHOTOS", "Drop"}, "key": r.setupKey()})
	ben.want(200, "POST", homeURL+"/api/users", map[string]any{"username": "anna", "password": goodPass, "grants": []Grant{{Path: "PHOTOS", Read: true}}})
	share := func(in map[string]any) string {
		t.Helper()
		var s Share
		ben.want(200, "POST", homeURL+"/api/shares", in).into(t, &s)
		if s.URL != shareURL+"/s/"+s.ID {
			t.Fatal(s.URL)
		}
		return s.URL
	}
	link := share(map[string]any{"path": "DOCS/plan.txt", "expires_hours": -1})
	locked := share(map[string]any{"path": "DOCS/taxes", "expires_hours": -1, "password": "sesame open"})
	drop := share(map[string]any{"mode": "drop", "label": "From Mom", "expires_hours": -1})
	box := share(map[string]any{"mode": "collection", "label": "Trip", "items": []string{"PHOTOS/cat.txt"}, "expires_hours": -1})
	var tok struct{ Token string }
	ben.want(200, "POST", homeURL+"/api/tokens", map[string]any{"name": "script"}).into(t, &tok)
	var pair struct{ Link string }
	ben.want(200, "POST", homeURL+"/api/devices/pair", map[string]any{}).into(t, &pair)
	phone, code, err := pairWith(t, &http.Client{Transport: h.tr}, homeURL, pair.Link, "Fold")
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	var fa struct{ Secret string }
	ben.want(200, "POST", homeURL+"/api/2fa/start", nil).into(t, &fa)
	raw, _ := b32.DecodeString(fa.Secret)
	var codes struct {
		R []string `json:"recovery_codes"`
	}
	ben.want(200, "POST", homeURL+"/api/2fa/enable", map[string]string{"code": totpCode(raw, uint64(time.Now().Unix()/30)), "password": goodPass}).into(t, &codes)
	twofa := func(base string) *browser { // each code is good for one sign-in
		t.Helper()
		b := h.browser("192.168.5.8")
		if g := b.try(base, "ben", goodPass, ""); g.code != 401 || !strings.Contains(g.body, "need_code") {
			t.Fatal("no second step:", g.code, g.body)
		}
		if g := b.try(base, "ben", goodPass, codes.R[0]); g.code != 200 {
			t.Fatal(g.code, g.body)
		}
		codes.R = codes.R[1:]
		return b
	}

	// one long upload to the file drop, a quarter under each version
	film := bytes.Repeat([]byte("sixteen bytes..\n"), 256<<10)
	var up struct {
		ID     string
		Offset int
		Done   bool
	}
	mom := h.browser("198.51.100.7")
	sends := mom.send("POST", drop+"/upload-start", map[string]any{"name": "film.mkv", "size": len(film)}) // 1.3.3 can't do that yet
	if sends.code != 404 {
		sends.into(t, &up)
	}
	goOn := func(what string) {
		t.Helper()
		if up.ID == "" {
			return
		}
		mom.want(200, "GET", drop+"/upload-state?u="+up.ID, nil).into(t, &up)
		from, to := up.Offset, up.Offset+len(film)/4
		if g := mom.send("PUT", fmt.Sprintf("%s/upload-part?u=%s&offset=%d", drop, up.ID, from), film[from:to]); g.code != 200 {
			t.Fatal(what, "half an upload:", g.code, g.body)
		} else if g.into(t, &up); up.Offset != to || up.Done != (to == len(film)) {
			t.Fatalf("%s half an upload: %+v", what, up)
		}
	}

	uploads := 0
	works := func(what string) {
		t.Helper()
		// strangers with links, under the name in them
		x := h.browser("198.51.100.7")
		if g := x.want(200, "GET", link+"/raw", nil); g.body != "the plan" {
			t.Fatal(what, "link:", g.body)
		}
		if g := x.want(401, "GET", locked, nil); strings.Contains(g.body, "2025") {
			t.Fatal(what, "a link with a password opens without it")
		}
		if g := x.want(303, "POST", locked+"/auth", url.Values{"password": {"sesame open"}}); g.h.Get("Set-Cookie") == "" {
			t.Fatal(what, "the password isn't taken")
		}
		if g := x.want(200, "GET", locked+"/raw?p=2025.txt", nil); g.body != "taxes" {
			t.Fatal(what, "locked link:", g.body)
		}
		if g := x.want(200, "GET", box, nil); !strings.Contains(g.body, "cat.txt") {
			t.Fatal(what, "shared folder:", g.body)
		}
		x.want(200, "GET", drop, nil)
		var form bytes.Buffer
		mw := multipart.NewWriter(&form)
		uploads++
		w, _ := mw.CreateFormFile("files", fmt.Sprintf("photo %d.txt", uploads))
		_, _ = io.WriteString(w, "from mom")
		mw.Close()
		if g := x.send("POST", drop+"/upload", form.Bytes(), "Content-Type", mw.FormDataContentType()); g.code != 200 {
			t.Fatal(what, "file drop:", g.code, g.body)
		}
		if got, _ := filepath.Glob(filepath.Join(r.dir, "data", "Drop", "*", "photo *.txt")); len(got) != uploads {
			t.Fatal(what, "file drop:", got)
		}
		goOn(what)
		x.want(404, "GET", shareURL+"/", nil)
		x.want(404, "GET", shareURL+"/api/state", nil)
		// the session from the first day, the two users, the token
		if g := ben.want(200, "GET", homeURL+"/api/ls?path=", nil); lsNames(t, g) != "DOCS,Drop,PHOTOS" {
			t.Fatal(what, g.body)
		}
		var all []Share
		if ben.want(200, "GET", homeURL+"/api/shares", nil).into(t, &all); len(all) != 4 {
			t.Fatal(what, len(all), "links")
		}
		twofa(homeURL).want(200, "GET", homeURL+"/api/search?q=plan", nil)
		if g := h.browser("192.168.5.9").login(homeURL, "anna").want(200, "GET", homeURL+"/api/ls?path=", nil); lsNames(t, g) != "PHOTOS" {
			t.Fatal(what, "anna sees", g.body)
		}
		script := h.browser("192.168.5.10")
		bearer := []string{"Authorization", "Bearer " + tok.Token}
		if g := script.send("GET", homeURL+"/api/raw?path=DOCS%2Fplan.txt", nil, bearer...); g.body != "the plan" {
			t.Fatal(what, "token:", g.code, g.body)
		}
		if g := script.send("POST", homeURL+"/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "read_text_file", "arguments": map[string]any{"path": "DOCS/plan.txt"}}}, bearer...); g.code != 200 || !strings.Contains(g.body, "the plan") {
			t.Fatal(what, "MCP:", g.code, g.body)
		}
		// the phone, at home and away
		for _, base := range []string{homeURL, shareURL} {
			phone.base = base
			if c := phone.hello(); c != 200 {
				t.Fatal(what, "phone:", base, c)
			}
			if g := phone.do("GET", "/api/raw?path=DOCS%2Fplan.txt", nil, nil); g.status != 200 || string(g.body) != "the plan" {
				t.Fatalf("%s phone: %+v", what, g)
			}
		}
	}
	works("released version:")
	r.stop()

	// ---- the new image and the one new line ----
	serve := "BURROW_SERVE_CONNECT=" + netURL
	r.start(newer, serve)
	works("upgraded:")
	web := twofa(netURL)
	pc := h.pc("Office PC", false)
	id := web.addBySignin(netURL, pc)
	if g := web.want(200, "GET", netURL+"/api/peer/"+id+"/api/raw?path=Docs%2Fplan.txt", nil); g.body != "the plan of Office PC" {
		t.Fatal(g.body)
	}
	nas := web.devices(netURL).Devices[0].ID
	if code, body, _ := pc.req("GET", "/api/peer/"+nas+"/api/raw?path=DOCS%2Fplan.txt", nil); code != 200 || string(body) != "the plan" {
		t.Fatal(code, string(body))
	}
	var far struct{ Token string } // for folders on the PC only
	web.want(200, "POST", netURL+"/api/tokens", map[string]any{"name": "far", "scope": map[string]any{"tools": map[string]string{"list_directory": "on", "read_text_file": "on"}, "api": true, "none_here": true, "devices": map[string][]string{id: {"Docs"}}}}).into(t, &far)
	r.stop()

	// ---- back to the old image, which may not know the line ----
	r.start(older, serve)
	works("gone back:")
	if g := h.browser("198.51.100.7").send("GET", netURL+"/v1/config", nil); g.code != 404 && !strings.Contains(g.body, `"self_hosted":true`) { // unless it knows the line already
		t.Fatal(g.code, g.body)
	}
	x := h.browser("192.168.5.10")
	if g := x.send("GET", homeURL+"/api/raw?path=DOCS%2Fplan.txt", nil, "Authorization", "Bearer "+far.Token); g.code == 200 {
		t.Fatal("a token without folders on the NAS reads all of them in the old version")
	}
	if g := x.send("GET", homeURL+"/api/search?q=plan", nil, "Authorization", "Bearer "+far.Token); g.code == 200 && lsNames(t, g) != "" {
		t.Fatal("it finds", g.body)
	}
	r.stop()

	// ---- and forward again ----
	r.start(newer, serve)
	works("forward again:")
	if up.ID == "" {
		t.Log("that version can't go on with half an upload")
	} else if got, _ := filepath.Glob(filepath.Join(r.dir, "data", "Drop", "*", "film.mkv")); len(got) != 1 {
		t.Fatal("the film:", got)
	} else if b, _ := os.ReadFile(got[0]); !bytes.Equal(b, film) {
		t.Fatal("the film is damaged")
	}
	if err := soon(func() error {
		if g := web.send("GET", netURL+"/api/peer/"+id+"/api/ls?path=", nil); g.code != 200 {
			return fmt.Errorf("%d %s", g.code, g.body)
		}
		_, err := lists(pc.n.a.acct, nas)
		return err
	}); err != nil {
		t.Fatal("the PC isn't back:", err)
	}
}

// What people have on a server with accounts: AIs that signed in, keys, one for a program with
// several AIs, what lies in the drop-off, half an upload, and what is in Recently deleted.
func TestUpgradeAccounts(t *testing.T) {
	older, newer, r, h := upgrade(t)
	serve := "BURROW_SERVE_CONNECT=" + netURL
	r.start(older, serve)
	ben := h.browser("192.168.5.7")
	ben.want(200, "POST", homeURL+"/api/setup", M{"user": "ben", "password": goodPass, "public_url": shareURL, "roots": []string{"DOCS", "PHOTOS", "Drop"}, "key": r.setupKey()})
	if ben.send("GET", homeURL+"/api/ai", nil).code == 404 {
		t.Skip("that version has no server for AIs")
	}
	web := h.browser("192.168.5.7").login(netURL, "ben") // stays signed in all the way
	web.want(200, "PUT", netURL+"/api/settings", M{"public_mcp": true})
	web.want(200, "PATCH", netURL+"/api/ai/settings", M{"files_on": true, "share_on": true})
	web.want(200, "POST", netURL+"/api/favorites", M{"path": "PHOTOS/cat.txt"})

	e := &aiEnv{hostEnv: h, t: t, b: web}
	var reg struct {
		ID string `json:"client_id"`
	}
	back := "http://localhost:7777/callback"
	if g := h.browser("160.79.104.9").want(201, "POST", netURL+"/oauth/register", M{"client_name": "Helper", "redirect_uris": []string{back}}); json.Unmarshal([]byte(g.body), &reg) != nil {
		t.Fatal(g.body)
	}
	signedIn := func(server, name string) *ai {
		t.Helper()
		id := strings.TrimPrefix(web.want(303, "GET", e.authorizeURL(server, reg.ID, back), nil).to(), "/?connect=")
		web.want(200, "GET", netURL+"/api/ai/asks/"+id, nil)
		in := M{"allow": true, "name": name}
		if server == aiFiles {
			in["scope"] = M{"folders": []string{"DOCS"}, "tools": readScope}
		}
		a := &ai{e: e, server: server, client: reg.ID, back: back, from: h.browser("160.79.104.9"), code: e.consent(web, id, in).Get("code")}
		if g := a.token(url.Values{"grant_type": {"authorization_code"}, "code": {a.code}, "client_id": {reg.ID}, "redirect_uri": {back}, "code_verifier": {aiVerifier}, "resource": {netURL + aiPaths[server]}}); !a.take(g) {
			t.Fatalf("no token: %d %s", g.code, g.body)
		}
		return a
	}
	reader, one, two := signedIn(aiFiles, "Reader"), signedIn(aiShares, "One"), signedIn(aiShares, "Two")
	two.id = two.ok("agents", nil)["you"].(M)["id"].(string)
	var tok struct{ Token string }
	web.want(200, "POST", netURL+"/api/tokens", M{"name": "Crew", "scope": M{"folders": []string{"DOCS"}, "tools": readScope, "dropoff": true, "hub": true}}).into(t, &tok)
	crew := &crew{ai: &ai{e: e, server: aiFiles, access: tok.Token, from: h.browser("160.79.104.9")}}
	editor, called := "", ""
	if out := crew.as("m-1", "Editor", "dropoff_agents", nil); strings.Contains(out.text(), "unknown tool") {
		t.Log("that version knows no programs with several AIs")
	} else {
		crew.has("m-1", "Editor", "m-2", "Checker")
		editor, called = crew.you("m-1", "Editor")
	}

	gifts := 0
	gift := func(what string) (id, text string) { // One leaves something for Two
		t.Helper()
		gifts++
		text = fmt.Sprintf("gift %d", gifts)
		return one.ok("share", M{"title": what, "files": textFile("a.txt", text), "to": []string{two.id}, "end_when_received": false})["id"].(string), text
	}
	first, text := gift("first")

	remove := func(name string) string { // to Recently deleted
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.dir, "data", "PHOTOS", name), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		var out []struct {
			Trash string `json:"trash_id"`
		}
		web.want(200, "POST", netURL+"/api/fs/delete", M{"paths": []string{"PHOTOS/" + name}}).into(t, &out)
		if len(out) != 1 || out[0].Trash == "" {
			t.Fatalf("%s isn't in Recently deleted: %+v", name, out)
		}
		return out[0].Trash
	}
	gone := remove("old.txt")
	restore := func(what, id, name string) {
		t.Helper()
		web.want(200, "POST", netURL+"/api/trash/"+id+"/restore", M{})
		if g := web.want(200, "GET", netURL+"/api/raw?path=PHOTOS%2F"+name, nil); g.body != "hello" {
			t.Fatal(what, "restored:", g.body)
		}
	}

	film := bytes.Repeat([]byte("sixteen bytes..\n"), 64<<10)
	var up struct {
		ID     string
		Offset int
	}
	web.want(200, "POST", netURL+"/api/uploads", M{"dir": "PHOTOS", "name": "film.mkv", "size": len(film)}).into(t, &up)
	quarter := func(what string) {
		t.Helper()
		web.want(200, "GET", netURL+"/api/uploads/"+up.ID, nil).into(t, &up)
		from := up.Offset
		if g := web.send("PUT", fmt.Sprintf("%s/api/uploads/%s?offset=%d", netURL, up.ID, from), film[from:from+len(film)/4]); g.code != 200 {
			t.Fatal(what, "half an upload:", g.code, g.body)
		}
	}

	works := func(what string) {
		t.Helper()
		if s := web.devices(netURL); s.Phase != "ready" || len(s.Devices) != 1 {
			t.Fatalf("%s the account: %+v", what, s)
		}
		if g := web.want(200, "GET", netURL+"/api/favorites", nil); !strings.Contains(g.body, "PHOTOS/cat.txt") {
			t.Fatal(what, "favorites:", g.body)
		}
		for _, a := range []*ai{reader, one, two} {
			if g := a.rpc(a.server, "tools/list", M{}); g.code != 200 {
				t.Fatal(what, "an AI is signed out:", g.code, g.body)
			}
			if !a.take(a.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.refresh}, "client_id": {reg.ID}})) {
				t.Fatal(what, "an AI can't stay signed in")
			}
		}
		if out := reader.call("read_text_file", M{"path": "DOCS/plan.txt"}); out.Result.IsError || !strings.Contains(fmt.Sprint(out), "the plan") {
			t.Fatal(what, "the AI reads", out)
		}
		if out := reader.call("list_directory", M{"path": "PHOTOS"}); !out.Result.IsError {
			t.Fatal(what, "the AI sees a folder it wasn't given")
		}
		if editor != "" {
			if id, name := crew.you("m-1", "Editor"); id != editor || name != called {
				t.Fatal(what, "an AI of the program is another one:", id, name)
			}
		}
		if out := crew.as("m-2", "Checker", "read_text_file", M{"path": "DOCS/plan.txt"}); out.Result.IsError || !strings.Contains(out.text(), "the plan") {
			t.Fatal(what, "the program's key reads", out)
		}
		id, t2 := gift(what)
		for i, want := range map[string]string{first: text, id: t2} {
			if out := two.call("get_share", M{"id": i}); !strings.Contains(fmt.Sprint(out), want) {
				t.Fatal(what, "drop-off:", out)
			}
		}
		quarter(what)
	}
	works("released version:")
	r.stop()

	r.start(newer, serve)
	works("upgraded:")
	restore("upgraded:", gone, "old.txt")
	gone = remove("new.txt")
	r.stop()

	r.start(older, serve)
	works("gone back:")
	restore("gone back:", gone, "new.txt")
	r.stop()

	r.start(newer, serve)
	works("forward again:")
	web.want(200, "POST", netURL+"/api/uploads/"+up.ID+"/finish", M{})
	if b, _ := os.ReadFile(filepath.Join(r.dir, "data", "PHOTOS", "film.mkv")); !bytes.Equal(b, film) {
		t.Fatal("the film is damaged")
	}
	if left, _ := filepath.Glob(filepath.Join(r.dir, "data", "*", ".*burrow-part*")); len(left) != 0 {
		t.Fatal("left behind:", left)
	}
}
