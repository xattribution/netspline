package main

// `netspline app`: the program on someone's own computer. The same server as on
// a NAS, with three differences: folders are shared one by one from anywhere on the
// disk, the app is a window on a loopback address, and the network port only answers
// paired and account devices and share links.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"netspline/internal/broker"
	"netspline/internal/kept"
	"netspline/internal/setting"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"netspline/internal/product"
)

const appPort = "47825"

// appStateDir is where the app keeps its keys and database.
func appStateDir() (string, error) {
	if v := env("NETSPLINE_STATE", ""); v != "" {
		return filepath.Abs(v)
	}
	var base string
	var err error
	if runtime.GOOS == "windows" {
		if base = os.Getenv("LocalAppData"); base == "" { // not roaming: the device key belongs to this computer
			return "", errors.New("%LocalAppData% isn't set")
		}
	} else if base, err = os.UserConfigDir(); err != nil {
		return "", err
	}
	return filepath.Join(base, product.Name), nil
}

// appRun is written next to the database while the app runs, so a second start (or
// the desktop shell) can open the one already running. Readable by this user only.
type appRun struct {
	Addr   string `json:"addr"`
	Secret string `json:"secret"`
	PID    int    `json:"pid"`
	// Version is missing in what 0.1.5 and before wrote.
	Version string `json:"version,omitempty"`
}

// runningApp finds the Netspline that is already running. Another user could sit on its
// port after a crash, so it has to prove it knows the secret; ours is never sent.
func runningApp(state string) (appRun, bool) {
	var r appRun
	b, err := os.ReadFile(filepath.Join(state, "app.json"))
	if err != nil || json.Unmarshal(b, &r) != nil || r.Addr == "" || r.Secret == "" {
		return r, false
	}
	return r, r.alive()
}

var runClient = &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (r appRun) alive() bool {
	n := randToken(24)
	resp, err := runClient.Get("http://" + r.Addr + "/healthz?n=" + n)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return hmacEqual(string(b), kept.Alive+" "+proof(r.Secret, "alive", n))
}

// ask gets an address from the running server that opens it once.
func (r appRun) ask(where string) (string, error) {
	if !r.alive() {
		return "", errors.New(product.Name + " stopped")
	}
	b, _ := json.Marshal(map[string]string{"go": where})
	req, err := http.NewRequest("POST", "http://"+r.Addr+"/ticket", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	r.prove(req, "ticket")
	resp, err := runClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct{ URL string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out) != nil || out.URL == "" {
		return "", errors.New(product.Name + " didn't answer")
	}
	return out.URL, nil
}

// standIn answers the desktop shell on behalf of a server that was started some other
// way, until that one ends or the shell does.
func standIn(r appRun, say func(any), orphan <-chan struct{}) error {
	u, err := r.ask("")
	if err != nil {
		return err
	}
	say(map[string]any{"url": u})
	lines := make(chan string)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return nil
			}
			var in struct{ Cmd, Go string }
			if json.Unmarshal([]byte(l), &in) == nil && in.Cmd == "url" {
				if u, err := r.ask(in.Go); err == nil {
					say(map[string]any{"url": u})
				}
			}
		case <-orphan:
			return nil
		case <-t.C:
			if !r.alive() {
				return nil // the shell starts one of its own
			}
		}
	}
}

// appMain runs `netspline app [--shell] [--open]`. With --shell it prints one line of
// JSON with the address to show, then lives as long as its stdin: the desktop shell
// holds the other end, so closing the shell for good also stops Netspline. Lines the
// shell sends, like {"cmd":"url","go":"devices"}, are answered on stdout.
func appMain(args []string) error {
	shell, open, files := false, false, false
	parent := os.Getppid()
	for _, a := range args {
		switch {
		case a == "--remove-drive": // the uninstaller
			state, err := appStateDir()
			if err != nil {
				return err
			}
			return removeDrive(state)
		case strings.HasPrefix(a, "--interrupt="): // see interrupt in os_windows.go
			return interruptConsole(strings.TrimPrefix(a, "--interrupt="))
		case a == "--shell":
			shell = true
		case a == "--open":
			open = true
		case a == "--files": // the shell can show the drive as a location in Finder
			files = true
		case strings.HasPrefix(a, product.Links): // the system passes links this way; the UI asks before acting on one
		default:
			return fmt.Errorf("unknown option %s", a)
		}
	}
	state, err := appStateDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	var sayMu sync.Mutex
	say := func(v any) {
		b, _ := json.Marshal(v)
		sayMu.Lock()
		defer sayMu.Unlock()
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	orphan := make(chan struct{})
	if shell {
		go func() { // its input ends with the shell as well, unless some other process holds that open
			untilGone(parent)
			close(orphan)
		}()
	}
	r, over, unlock, err := onlyOne(state)
	if err != nil {
		return err
	}
	if over {
		if shell {
			return standIn(r, say, orphan)
		}
		u, err := r.ask("")
		if err == nil {
			openBrowser(u)
		}
		return err
	}
	defer unlock()

	cfg := loadConfig()
	cfg.StateDir = state
	cfg.DataDir = filepath.Join(state, "library") // stays empty: folders are shared by name
	cfg.DropDir = filepath.Join(state, "drop")
	cfg.PublicAddr = ""
	for _, d := range []string{cfg.DataDir, cfg.DropDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	if cfg.DataDir, err = filepath.EvalSymlinks(cfg.DataDir); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		select {
		case <-orphan:
			stop()
		case <-ctx.Done():
		}
	}()
	cfg.App = true
	n, err := startNode(ctx, cfg, platformKind(), true)
	if err != nil {
		return err
	}
	defer n.close()
	_, _ = n.st.exec(`DELETE FROM sessions`) // a window's session lasts as long as this run

	ln, err := listenLoopback(appPort)
	if err != nil {
		return err
	}
	run := appRun{Addr: ln.Addr().String(), Secret: randToken(32), PID: os.Getpid(), Version: version}
	b, _ := json.Marshal(run)
	if err := writePrivate(filepath.Join(state, "app.json"), b); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(state, "app.json"))
	s := &appServer{a: n.a, c: n.a.acct, secret: run.Secret, host: run.Addr, open: openBrowser, drive: newDriveCtl(n.a, state), end: stop}
	s.goOn()
	n.a.acct.goOnCopies()
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 15 * time.Second, MaxHeaderBytes: 64 << 10, ErrorLog: quietLog}
	log.Printf("%s %s: app on http://%s", product.Name, version, run.Addr)
	if shell {
		s.shell = &shellLink{say: say, wait: map[int]chan shellAnswer{}}
		if d, ok := s.drive.(*driveMount); ok && files {
			s.drive = newDriveFiles(n.a, state, d, s.shell)
		}
		say(map[string]any{"url": s.openURL("")})
		go func() {
			sc := bufio.NewScanner(os.Stdin)
			sc.Buffer(nil, 4<<20)
			for sc.Scan() {
				var in struct {
					Cmd, Go string
					All     json.RawMessage
					shellAnswer
				}
				if json.Unmarshal(sc.Bytes(), &in) != nil {
					continue
				}
				switch in.Cmd {
				case "url":
					say(map[string]any{"url": s.openURL(in.Go)})
				case "answer":
					s.shell.answer(in.shellAnswer)
				case "waiting":
					if d, ok := s.drive.(*driveFiles); ok {
						d.waiting(in.All)
					}
				case "watching":
					networkWatched()
				case "moved":
					networkMoved()
				}
			}
			stop()
		}()
	} else if open {
		openBrowser(s.openURL(""))
	}
	if n.a.acct.driveWanted() && s.drive != nil {
		go func() {
			for try := 0; try < 4 && n.a.acct.driveWanted(); try++ { // after the computer started, Finder may not be ready
				err := s.drive.Set(true)
				n.a.acct.changed()
				if err == nil {
					return
				}
				log.Printf("drive: %v", err)
				if !sleep(ctx, 15*time.Second) {
					return
				}
			}
		}()
	} else if d, ok := s.drive.(*driveFiles); ok {
		go d.clear()
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }() // connections made since listening have been waiting
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	stop()
	// told once more, it still ends cleanly: endMost is what limits it
	signal.Notify(make(chan os.Signal, 1), os.Interrupt, syscall.SIGTERM)
	last := time.AfterFunc(endMost, func() { log.Fatal("took too long to end") })
	defer last.Stop()
	s.stopSends()
	if s.drive != nil {
		s.drive.Stop()
	}
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	return err
}

func (c *acct) driveWanted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase == phaseReady && c.s.Drive
}

// node is a running server without main's listeners.
type node struct {
	a       *App
	st      *Store
	servers []*http.Server
}

// startNode opens the database and starts the background work. With listen it also
// answers on the network, with what the public port serves: account and paired
// devices, and share links. The settings pages stay on the loopback address.
func startNode(ctx context.Context, cfg Config, kind string, listen bool) (*node, error) {
	cache := 64 << 10
	if cfg.App {
		cache = 4 << 10
	}
	st, err := openStoreWith(databaseFile(cfg.StateDir), cache)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	a, err := newApp(cfg, st)
	if err != nil {
		return nil, err
	}
	n := &node{a: a, st: st}
	if a.certs, err = newCertSource(cfg); err != nil {
		return nil, err
	}
	a.tlsCfg = tlsConfig(a.certs, cfg.PQOnly)
	if listen {
		ln, err := net.Listen("tcp", cfg.Addr)
		if err != nil { // another program has the port: any other works, since devices are told which
			host, _, _ := net.SplitHostPort(cfg.Addr)
			if ln, err = net.Listen("tcp", net.JoinHostPort(host, "0")); err != nil {
				return nil, err
			}
		}
		a.cfg.Addr = ln.Addr().String()
		srv := &http.Server{Handler: a.publicRoutes(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10, ErrorLog: quietLog}
		n.servers = append(n.servers, srv)
		go func() { _ = serveTLSOnly(srv, ln, a.moreLines(a.tlsCfg)) }()
	}
	if a.acct, err = newAcct(a, kind); err != nil {
		return nil, err
	}
	go a.idx.run(ctx)
	go a.maintain(ctx)
	go a.sweepQuick(ctx)
	a.acct.leftSoon()
	if a.acct.on() {
		a.acct.start()
	}
	return n, nil
}

func (n *node) close() {
	n.a.stopUploads()
	n.a.acct.stop()
	n.a.acct.putDown()
	n.a.rx.live.closeSocket()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, s := range n.servers {
		_ = s.Shutdown(sctx)
	}
	n.a.tether.stop()
	n.a.stopUploads()
	_ = broker.CloseDB(n.st.db)
}

// shareMounts shares every top folder of the library.
func (a *App) shareMounts() {
	var all []string
	for _, r := range a.availableRoots() {
		all = append(all, r.Name)
	}
	a.saveRoots(all)
	a.idx.Rescan()
}

// joinOnStart signs a server in with the join code in NETSPLINE_JOIN, once. If
// nobody set this server up before, every top folder of the library is shared, now
// and after each start: mounting it into the container is the choice.
func (a *App) joinOnStart(ctx context.Context) error {
	c, err := newAcct(a, "nas")
	if err != nil {
		return err
	}
	if err := a.settingsFromEnv(); err != nil {
		return err
	}
	if n := env("NETSPLINE_NAME", ""); n != "" {
		c.s.Name = trunc(n, 60)
	}
	a.acct = c
	c.leftSoon()
	if c.on() {
		c.start()
		return nil
	}
	code := env("NETSPLINE_JOIN", "")
	if code == "" || c.phase == phaseRemoved {
		return nil
	}
	fresh := !a.setupDone()
	go func() {
		for try := 0; ctx.Err() == nil; try++ {
			jctx, cancel := context.WithTimeout(ctx, time.Minute)
			err := c.join(jctx, code)
			cancel()
			if err == nil {
				if fresh {
					a.st.set("share_mounts", "1")
					a.shareMounts()
					c.publishSoon()
				}
				return
			}
			log.Printf("account: could not join: %v", err)
			if !errors.Is(err, errConnectDown) {
				return // the code won't get better by itself
			}
			sleep(ctx, min(time.Duration(try+1)*5*time.Second, time.Minute))
		}
	}()
	return nil
}

// settingsFromEnv is what a server on an account takes from the container's settings,
// whether it is on someone else's or runs its own (connecthost.go).
func (a *App) settingsFromEnv() error {
	if v := env("NETSPLINE_LAN_URL", ""); v != "" {
		us, err := parseHomeURLs(v)
		if err != nil || len(us) == 0 || len(us) > homeMost {
			return errors.New(setting.Words("NETSPLINE_LAN_URL must look like https://192.168.1.20:47823"))
		}
		if len(us) > 1 || a.st.get("lan_url") != us[0] { // else more may have been added in Settings
			a.setHomeURLs(us)
		}
	}
	if a.st.get("share_mounts") == "1" {
		a.shareMounts() // folders mounted into the container since last time
	}
	return nil
}
