package main

// One program runs for one state folder. A start that finds another one either hands over to
// it or takes its place: a newer version replaces an older one, however that was started,
// because the app and the program it talks to have to be of the same version. An older
// version, and one that can't tell which is newer, leaves the running one alone.

import (
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"netspline/internal/kept"
	"netspline/internal/product"
)

var (
	endWait  = 45 * time.Second // for a replaced one to send what waits and take its drive down
	endMost  = 60 * time.Second // after this a program that should end is ended
	lockWait = endMost + 5*time.Second
)

var numbers = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+)*$`)

// replaces reports whether a start of version mine takes the place of a running one. One
// that doesn't say its version is 0.1.5 or before. For no two versions is it true both ways,
// or two apps would go on replacing each other's program.
func replaces(mine, running string) bool {
	switch {
	case mine == running:
		return false
	case running == "":
		return true
	case !numbers.MatchString(running): // a build someone made
		return false
	case !numbers.MatchString(mine):
		return true
	}
	a, b := strings.Split(strings.TrimPrefix(mine, "v"), "."), strings.Split(strings.TrimPrefix(running, "v"), ".")
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x, _ = strconv.Atoi(a[i])
		}
		if i < len(b) {
			y, _ = strconv.Atoi(b[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// onlyOne gives either the program to hand over to, with over, or the lock on the state folder.
func onlyOne(state string) (r appRun, over bool, unlock func(), err error) {
	for end := time.Now().Add(lockWait); ; time.Sleep(100 * time.Millisecond) {
		if r, ok := runningApp(state); ok {
			if !replaces(version, r.Version) {
				return r, true, nil, nil
			}
			unlock, err := r.replace(state)
			if unlock != nil || err != nil {
				return r, false, unlock, err
			}
			continue
		}
		if unlock, err := lockState(state); err == nil {
			return r, false, unlock, nil
		}
		if time.Now().After(end) { // one that was ending has had its time
			return r, false, nil, errors.New(product.Name + " is already starting or stopping; try again in a moment")
		}
	}
}

// replace ends a running program and gives its lock, or neither a lock nor an error if there
// is another one by now. Versions up to 0.1.5 can't be asked to end, but they do so cleanly
// when the system tells them to.
//
// The process is ours for certain: it wrote its number into a file only this user can read,
// next to a secret made for that one run, and what answers on its address knows the secret.
// So the number is that of a process which is there now, not one that got it later.
func (r appRun) replace(state string) (func(), error) {
	failed := errors.New("an older " + product.Name + " is running and couldn't be ended. Restart the computer")
	if r.PID <= 1 || r.PID == os.Getpid() {
		return nil, failed
	}
	p, err := os.FindProcess(r.PID) // before asking: where the system can, this holds on to the process itself
	if err != nil {
		return nil, nil
	}
	defer func() { _ = p.Release() }()
	if !r.alive() {
		return nil, nil
	}
	log.Printf("%s %s takes the place of %s (process %d)", product.Name, version, orElse(r.Version, "an older version"), r.PID)
	wait := endWait
	if !r.askQuit() {
		wait = min(wait, interruptWait)
		if !interrupt(p) {
			wait = 0
		}
	}
	for _, kill := range []bool{false, true} {
		if kill {
			log.Printf("process %d didn't end by itself", r.PID)
			if p.Kill() != nil {
				if exited(p) {
					return nil, nil
				}
				return nil, failed
			}
			wait = 5 * time.Second
		}
		for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if unlock, err := lockState(state); err == nil {
				return unlock, nil
			}
			if exited(p) { // someone else has the lock, and the number may be given out again
				return nil, nil
			}
		}
	}
	return nil, failed
}

func orElse(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// askQuit asks the running one to end.
func (r appRun) askQuit() bool {
	if r.Version == "" {
		return false
	}
	req, err := http.NewRequest("POST", "http://"+r.Addr+"/quit", nil)
	if err != nil {
		return false
	}
	r.prove(req, "quit")
	resp, err := runClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// prove shows the running one that this is its own user.
func (r appRun) prove(req *http.Request, use string) {
	n := randToken(24)
	req.Header.Set(kept.Header+"-Nonce", n)
	req.Header.Set(kept.Header+"-Proof", proof(r.Secret, use, n))
}

// proven checks what prove sent.
func (s *appServer) proven(r *http.Request, use string) bool {
	n := r.Header.Get(kept.Header + "-Nonce")
	return aNonce(n) && hmacEqual(r.Header.Get(kept.Header+"-Proof"), proof(s.secret, use, n))
}

// handleQuit ends this program for a newer one.
func (s *appServer) handleQuit(w http.ResponseWriter, r *http.Request) {
	if !s.proven(r, "quit") || s.end == nil {
		http.NotFound(w, r)
		return
	}
	ok(w)
	s.end()
}
