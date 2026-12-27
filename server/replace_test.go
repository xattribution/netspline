package main

// Starts of the program that find another one running, each a process of its own.
// NETSPLINE_TEST_APP=<program> puts a built one in place of this code, and
// NETSPLINE_TEST_OLD_APPS=<program>,<program> older ones in place of the stand-in.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"netspline/internal/broker/brokertest"
	"netspline/internal/kept"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "app": // the program itself
			if v := os.Getenv("TEST_VERSION"); v != "" {
				version = v
			}
			if d, err := time.ParseDuration(os.Getenv("TEST_END_WAIT")); err == nil {
				endWait = d
			}
			if err := appMain(os.Args[2:]); err != nil {
				println(err.Error())
				os.Exit(1)
			}
			os.Exit(0)
		case "old-app":
			oldApp()
			os.Exit(0)
		case "crash": // a shell that starts the program and is gone
			c := exec.Command(os.Args[2], "app", "--shell")
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := c.Start(); err != nil {
				os.Exit(1)
			}
			for range 600 { // the test says when, by a file
				if _, err := os.Stat(filepath.Join(os.Getenv("NETSPLINE_STATE"), "crash")); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// oldApp does what the program did up to 0.1.5 when another start looked for it.
func oldApp() {
	state := os.Getenv("NETSPLINE_STATE")
	unlock, err := lockState(state)
	if err != nil {
		os.Exit(1)
	}
	defer unlock()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	secret := randToken(32)
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/ticket" {
				writeJSON(w, map[string]string{"url": "http://" + r.Host + "/open?k=old"})
				return
			}
			if r.URL.Path != "/healthz" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, kept.Alive+" "+proof(secret, "alive", r.URL.Query().Get("n")))
		}))
	}()
	b, _ := json.Marshal(map[string]any{"addr": ln.Addr().String(), "secret": secret, "pid": os.Getpid()})
	_ = writePrivate(filepath.Join(state, "app.json"), b)
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin) // the test is over
		os.Exit(0)
	}()
	<-ctx.Done()
	if os.Getenv("TEST_STUBBORN") != "" {
		select {}
	}
	time.Sleep(300 * time.Millisecond) // an upload that is on its way
	_ = os.WriteFile(filepath.Join(state, "ended"), nil, 0o600)
	_ = os.Remove(filepath.Join(state, "app.json"))
}

type started struct {
	*exec.Cmd
	in  io.WriteCloser
	out chan string
	end chan struct{}
}

func startApp(t *testing.T, state, bin string, args []string, env ...string) *started {
	t.Helper()
	c := exec.Command(bin, args...)
	c.Env = append(os.Environ(), "NETSPLINE_STATE="+state, "BURROW_STATE="+state, "NETSPLINE_ADDR=127.0.0.1:0", "BURROW_ADDR=127.0.0.1:0", "HOME="+state)
	c.Env = append(c.Env, env...)
	ownConsole(c)
	stdin, in, err := os.Pipe() // not StdinPipe, which closes when the process ends
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	c.Stdin, c.Stdout, c.Stderr = stdin, w, os.Stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	stdin.Close()
	w.Close()
	s := &started{c, in, make(chan string, 20), make(chan struct{})}
	go func() {
		for sc := bufio.NewScanner(r); sc.Scan(); {
			s.out <- sc.Text()
		}
		r.Close()
	}()
	go func() { _ = c.Wait(); close(s.end) }()
	t.Cleanup(func() {
		_ = in.Close()
		select {
		case <-s.end:
		case <-time.After(10 * time.Second):
			_ = c.Process.Kill()
			<-s.end
		}
	})
	return s
}

func (s *started) running() bool {
	select {
	case <-s.end:
		return false
	default:
		return true
	}
}

func self(t *testing.T) string {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func theApp(t *testing.T) string {
	if v := os.Getenv("NETSPLINE_TEST_APP"); v != "" {
		return v
	}
	return self(t)
}

// opens waits for the address the shell gets.
func (s *started) opens(t *testing.T) {
	t.Helper()
	select {
	case l := <-s.out:
		if !strings.Contains(l, "/open?k=") {
			t.Fatal("said ", l)
		}
	case <-s.end:
		t.Fatal("it ended")
	case <-time.After(20 * time.Second):
		t.Fatal("no address")
	}
}

func appWithin(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened: ", what)
		}
	}
}

func isRunning(t *testing.T, state string) appRun {
	t.Helper()
	var r appRun
	appWithin(t, "it runs", func() (ok bool) { r, ok = runningApp(state); return })
	return r
}

func TestAppTakesTheOldersPlace(t *testing.T) {
	type old struct {
		bin  string
		args []string
	}
	olds := []old{{self(t), []string{"old-app"}}}
	for _, b := range strings.Split(os.Getenv("NETSPLINE_TEST_OLD_APPS"), ",") {
		if b != "" {
			olds = append(olds, old{b, []string{"app", "--shell"}})
		}
	}
	for _, x := range olds {
		state := t.TempDir()
		o := startApp(t, state, x.bin, x.args)
		if r := isRunning(t, state); r.PID != o.Process.Pid {
			t.Fatal("another program: ", r.PID)
		}
		n := startApp(t, state, theApp(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.6")
		n.opens(t)
		if r := isRunning(t, state); r.PID != n.Process.Pid {
			t.Fatalf("%s: the new app works with the old program", x.bin)
		}
		appWithin(t, "the old one ends", func() bool { return !o.running() })
		if _, err := os.Stat(filepath.Join(state, "ended")); x.bin == self(t) && err != nil {
			t.Fatal("the old one was cut off instead of asked to end")
		}
	}
}

func TestAppEndsAnOlderOneThatHangs(t *testing.T) {
	state := t.TempDir()
	o := startApp(t, state, self(t), []string{"old-app"}, "TEST_STUBBORN=1")
	isRunning(t, state)
	n := startApp(t, state, theApp(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.6", "TEST_END_WAIT=1s")
	n.opens(t)
	if o.running() || isRunning(t, state).PID != n.Process.Pid {
		t.Fatal("the old one goes on")
	}
}

func TestAppHandsOver(t *testing.T) {
	for _, v := range [][2]string{{"0.1.6", "0.1.6"}, {"0.1.7", "0.1.6"}, {"dev", "0.1.6"}} {
		state := t.TempDir()
		a := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION="+v[0])
		a.opens(t)
		b := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION="+v[1])
		b.opens(t)
		if r := isRunning(t, state); r.PID != a.Process.Pid || !a.running() || r.Version != v[0] {
			t.Fatalf("%v: %+v", v, r)
		}
	}
	state := t.TempDir() // from this version on it is asked, not signalled
	a := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.6")
	a.opens(t)
	b := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.7")
	b.opens(t)
	appWithin(t, "the older one ends", func() bool { return !a.running() })
	if r := isRunning(t, state); r.PID != b.Process.Pid || a.ProcessState.ExitCode() != 0 {
		t.Fatalf("%+v, the older one ended with %v", r, a.ProcessState)
	}
}

// A number in app.json proves nothing by itself: it may be left from a crash, and belong to
// some other program by now.
func TestAppEndsNoStranger(t *testing.T) {
	stranger := startApp(t, t.TempDir(), self(t), []string{"old-app"})
	liar := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, kept.Alive+" "+proof("a guess", "alive", r.URL.Query().Get("n")))
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = liar.Serve(ln) }()
	defer liar.Close()
	for _, addr := range []string{"127.0.0.1:1", ln.Addr().String()} {
		state := t.TempDir()
		r := appRun{Addr: addr, Secret: "left from before", PID: stranger.Process.Pid}
		b, _ := json.Marshal(r)
		if err := writePrivate(filepath.Join(state, "app.json"), b); err != nil {
			t.Fatal(err)
		}
		if unlock, err := r.replace(state); unlock != nil || err != nil {
			t.Fatal("it took the place of nobody", err)
		}
		n := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.6")
		n.opens(t)
		if !stranger.running() {
			t.Fatal("a stranger's process was ended")
		}
	}
}

// When the shell crashes, its end of the input can still be open somewhere else.
func TestAppEndsWithItsShell(t *testing.T) {
	state := t.TempDir()
	s := startApp(t, state, self(t), []string{"crash", theApp(t)})
	s.opens(t)
	r := isRunning(t, state)
	if err := os.WriteFile(filepath.Join(state, "crash"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	appWithin(t, "the shell is gone", func() bool { return !s.running() })
	appWithin(t, "the program ends too", func() bool { return !r.alive() })
	appWithin(t, "and lets go of its folder", func() bool {
		unlock, err := lockState(state)
		if err == nil {
			unlock()
		}
		return err == nil
	})
}

func TestAppQuitNeedsProof(t *testing.T) {
	d := newDevice(t, brokertest.NewTest(t), "A", "linux", true)
	ended := 0
	d.s.end = func() { ended++ }
	r := appRun{Addr: d.s.host, Secret: d.s.secret, Version: "0.1.6"}
	n := randToken(24)
	for _, p := range []string{"", proof(r.Secret, "alive", n), proof(r.Secret, "ticket", n), proof("x", "quit", n)} {
		req, _ := http.NewRequest("POST", "http://"+r.Addr+"/quit", nil)
		req.Header.Set(kept.Header+"-Nonce", n)
		req.Header.Set(kept.Header+"-Proof", p)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 || ended != 0 {
			t.Fatalf("%q ended it: %d", p, resp.StatusCode)
		}
	}
	if !r.askQuit() || ended != 1 {
		t.Fatal("its own user can't end it")
	}
	if d.s.quit.Store(true); r.alive() {
		t.Fatal("one that is ending takes over from a new start")
	}
}

func TestAppVersionsReplace(t *testing.T) {
	all := []string{"0.1.5", "v0.1.6", "0.1.10", "0.2", "1.0.0", "dev", "preview-1a2b"}
	for _, c := range []struct {
		mine, running string
		want          bool
	}{{"0.1.6", "", true}, {"dev", "", true}, {"0.1.6", "0.1.6", false}, {"0.1.10", "0.1.9", true}, {"0.1.9", "0.1.10", false}, {"0.2", "0.1.9", true}, {"0.2", "0.2.0", false}, {"0.1.6", "dev", false}, {"dev", "0.1.6", true}} {
		if replaces(c.mine, c.running) != c.want {
			t.Errorf("%q over %q", c.mine, c.running)
		}
	}
	for _, a := range all {
		for _, b := range all {
			if replaces(a, b) && replaces(b, a) {
				t.Errorf("%q and %q replace each other without end", a, b)
			}
		}
	}
}

// The Mac app tells its program to end a second time after eight seconds, and a Mac that shuts
// down tells everyone. The drive can take longer than that to send what waits.
func TestAppEndsCleanlyWhenToldTwice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there are no signals")
	}
	state := t.TempDir()
	a := startApp(t, state, self(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.6")
	r := isRunning(t, state)
	c, err := net.Dial("tcp", r.Addr) // a request that isn't over keeps it for a while
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "POST /ticket HTTP/1.1\r\nHost: "+r.Addr+"\r\n")
	time.Sleep(200 * time.Millisecond)
	_ = a.in.Close()
	time.Sleep(time.Second)
	if !a.running() {
		t.Fatal("it was too quick for this test")
	}
	if err := a.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	<-a.end
	if a.ProcessState.ExitCode() != 0 {
		t.Fatal("it was cut off: ", a.ProcessState)
	}
	if _, err := os.Stat(filepath.Join(state, "app.json")); err == nil {
		t.Fatal("it left app.json")
	}
}

// It can end by itself between the last look and being told to.
func TestAppReplacesOneThatJustEnded(t *testing.T) {
	gone := startApp(t, t.TempDir(), self(t), []string{"old-app"})
	pid := gone.Process.Pid
	_ = gone.Process.Kill()
	<-gone.end
	const secret = "a secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, kept.Alive+" "+proof(secret, "alive", r.URL.Query().Get("n")))
	}))
	defer srv.Close()
	r := appRun{Addr: strings.TrimPrefix(srv.URL, "http://"), Secret: secret, PID: pid}
	if unlock, err := r.replace(t.TempDir()); err != nil {
		t.Fatal(err)
	} else if unlock != nil {
		unlock()
	}
}

// What an older program was sending goes on in the newer one, and arrives whole.
func TestAppGoesOnSendingForTheOlder(t *testing.T) {
	srv := brokertest.NewTest(t)
	a := newDevice(t, srv, "Desk", "mac", true)
	a.signIn(srv, "ann@example.test")
	a.ready()
	a.do("POST", "/api/app/folders", map[string]string{"path": filepath.Dir(a.write("In/x", "x"))}, 200, nil)
	appWithin(t, "a tunnel", a.n.a.acct.isTunneled)
	olds := []string{self(t)}
	for _, b := range strings.Split(os.Getenv("NETSPLINE_TEST_OLD_APPS"), ",") {
		if b != "" && !strings.HasSuffix(b, "0.1.1") { // that one couldn't send yet
			olds = append(olds, b)
		}
	}
	for i, bin := range olds {
		in := "In " + strconv.Itoa(i)
		a.do("POST", "/api/app/folders", map[string]string{"path": filepath.Dir(a.write(in+"/x", "x"))}, 200, nil)
		var sh Share
		a.do("POST", "/api/peer/this/api/shares", map[string]any{"mode": "receive", "path": in}, 200, &sh)
		src, state := things(t, 300, 400<<20), t.TempDir()
		api := func(open, method, at string, body, out any) {
			t.Helper()
			jar, _ := cookiejar.New(nil)
			c := &http.Client{Jar: jar, Timeout: 20 * time.Second}
			resp, err := c.Get(open)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			u, _ := url.Parse(open)
			b, _ := json.Marshal(body)
			req, _ := http.NewRequest(method, "http://"+u.Host+at, bytes.NewReader(b))
			req.Header.Set(kept.Header, "1") // which every version knows
			req.Header.Set("Origin", "http://"+u.Host)
			if resp, err = c.Do(req); err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if b, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || json.Unmarshal(b, out) != nil {
				t.Fatal(bin, at, resp.Status, string(b))
			}
		}
		opens := func(p *started) string {
			t.Helper()
			var v struct{ URL string }
			select {
			case l := <-p.out:
				_ = json.Unmarshal([]byte(l), &v)
			case <-time.After(20 * time.Second):
			}
			if v.URL == "" {
				t.Fatal("no address")
			}
			return v.URL
		}
		o := startApp(t, state, bin, []string{"app", "--shell"}, "TEST_VERSION=0.1.6")
		var v sendView
		was := opens(o)
		again := func(r appRun) string {
			t.Helper()
			u, err := r.ask("")
			if err != nil {
				t.Fatal(err)
			}
			return u
		}
		api(was, "POST", "/api/app/sends", map[string]any{"code": sh.URL, "paths": []string{src}}, &v)
		to := filepath.Join(a.dir, in)
		appWithin(t, "some of it is there", func() bool { return treeSize(to) > 20<<20 })
		if i == 0 { // else it can be done before the new one is there. With a real older one it just runs
			api(again(isRunning(t, state)), "POST", "/api/app/sends/"+v.ID, map[string]string{"action": "pause"}, &v)
		}
		n := startApp(t, state, theApp(t), []string{"app", "--shell"}, "TEST_VERSION=0.1.7")
		open := opens(n)
		if o.running() && isRunning(t, state).PID != n.Process.Pid {
			t.Fatal("the old one goes on")
		}
		var l struct{ Sends []sendView }
		if api(open, "GET", "/api/app/sends", nil, &l); len(l.Sends) != 1 || l.Sends[0].ID != v.ID {
			t.Fatalf("%s: the new one knows of %+v", bin, l.Sends)
		} else if l.Sends[0].Ended != 0 && i == 0 {
			t.Fatal("it was sent before the new one came, so this tried nothing")
		} else if i == 0 {
			api(again(isRunning(t, state)), "POST", "/api/app/sends/"+v.ID, map[string]string{"action": "resume"}, &v)
		}
		appWithin(t, "all of it is there", func() bool {
			if r, ok := runningApp(state); ok {
				u, err := r.ask("")
				if err != nil {
					return false
				}
				api(u, "GET", "/api/app/sends", nil, &l)
			}
			return len(l.Sends) == 1 && l.Sends[0].Ended != 0
		})
		if x := l.Sends[0]; x.Error != "" || x.FailedCount != 0 {
			t.Fatalf("%+v", x)
		}
		sameTree(t, src, filepath.Join(to, "Trip"))
	}
}

func treeSize(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}
