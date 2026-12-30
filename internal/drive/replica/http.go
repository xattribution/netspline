package replica

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"netspline/internal/drive"
)

// Handler answers the extension that shows the files in Finder. It is for an address on
// loopback, and every request has to carry the secret, which only this person's app hands out.
//
// An error is {"error": a sentence, "code": what it means}. What takes long answers with
// lines of JSON: {"sent":…,"size":…} while it is on its way, then the item or an error.
func (s *Store) Handler(host, secret string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /item", s.apiItem)
	m.HandleFunc("GET /children", s.apiChildren)
	m.HandleFunc("GET /all", s.apiAll)
	m.HandleFunc("GET /anchor", func(w http.ResponseWriter, r *http.Request) { say(w, map[string]string{"anchor": s.Anchor()}) })
	m.HandleFunc("GET /changes", s.apiChanges)
	m.HandleFunc("GET /content", s.apiContent)
	m.HandleFunc("GET /thumbnail", s.apiThumbnail)
	m.HandleFunc("POST /take", s.apiTake)
	m.HandleFunc("DELETE /take", s.apiDrop)
	m.HandleFunc("POST /create", s.apiCreate)
	m.HandleFunc("POST /replace", s.apiReplace)
	m.HandleFunc("POST /move", s.apiMove)
	m.HandleFunc("POST /extra", s.apiExtra)
	m.HandleFunc("GET /find", s.apiFind)
	m.HandleFunc("POST /look", s.apiLook)
	m.HandleFunc("POST /package", s.apiPackage)
	m.HandleFunc("POST /remove", s.apiRemove)
	want := []byte("Bearer " + secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		began := time.Now()
		m.ServeHTTP(w, r)
		if s.opt.Trace {
			q := r.URL.Query()
			s.opt.Log("files: %s %s id %s, limit %s, after %s%s: %v", r.Method, r.URL.Path, q.Get("id"), q.Get("limit"), q.Get("after"), q.Get("anchor"), time.Since(began).Round(time.Millisecond))
		}
	})
}

func say(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// Code says what an error means for the system.
func Code(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, drive.ErrOffline), errors.Is(err, drive.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return "offline"
	case errors.Is(err, ErrNoParent):
		return "noparent"
	case errors.Is(err, ErrDenied):
		return "denied"
	case errors.Is(err, drive.ErrNotExist):
		return "missing"
	case errors.Is(err, drive.ErrChanged):
		return "changed"
	case errors.Is(err, drive.ErrReadOnly), errors.Is(err, drive.ErrFixed):
		return "readonly"
	case errors.Is(err, drive.ErrNoSpace):
		return "space"
	case errors.Is(err, drive.ErrName), errors.Is(err, drive.ErrNotDir), errors.Is(err, drive.ErrIsDir), errors.Is(err, drive.ErrExist):
		return "refused"
	case errors.Is(err, drive.ErrNotEmpty):
		return "full"
	case errors.Is(err, ErrJunk):
		return "junk"
	case errors.Is(err, ErrExpired):
		return "expired"
	}
	return "again"
}

type fault struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func (s *Store) fault(err error, p string) fault {
	f := fault{Code: Code(err)}
	f.Error = Sentence(err, p, s.opt.DeviceName)
	if f.Code == "again" && !errors.Is(err, ErrBusy) {
		s.opt.Log("files: %v", drive.Why(err))
	}
	return f
}

// Sentence says to people what went wrong with something at a path.
func Sentence(err error, p, here string) string {
	dev := deviceOf(p)
	if dev == "" {
		dev = "the other device"
	}
	switch Code(err) {
	case "offline":
		return fmt.Sprintf("“%s” can’t be reached. It may be off or without a connection.", dev)
	case "missing":
		return "This isn’t on its device any more."
	case "noparent":
		return "The folder this belongs in is gone."
	case "denied":
		return fmt.Sprintf("“%s” doesn’t let this folder be opened.", dev)
	case "changed":
		return fmt.Sprintf("This was changed on “%s” in the meantime.", dev)
	case "readonly":
		if errors.Is(err, drive.ErrFixed) {
			return "Devices and shared folders are added and removed in the app. Put this in a shared folder."
		}
		return fmt.Sprintf("This folder on “%s” can’t be changed.", dev)
	case "space":
		return fmt.Sprintf("The disk of “%s” is full.", dev)
	case "refused":
		if errors.Is(err, drive.ErrName) {
			return fmt.Sprintf("“%s” can’t store something with this name.", dev)
		}
	}
	e := err.Error()
	return strings.ToUpper(e[:1]) + e[1:] + "."
}

func (s *Store) fail(w http.ResponseWriter, err error, p string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(s.fault(err, p))
}

func num(r *http.Request, k string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
	return n
}

func (s *Store) apiItem(w http.ResponseWriter, r *http.Request) {
	i, err := s.Item(r.URL.Query().Get("id"))
	if err != nil {
		s.fail(w, err, "")
		return
	}
	say(w, i)
}

func (s *Store) where(id string) string { p, _ := s.Path(id); return p }

type page struct {
	Items []Item `json:"items"`
	Next  string `json:"next,omitempty"`
}

func (s *Store) apiChildren(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	is, next, err := s.Children(r.Context(), q.Get("id"), q.Get("after"), int(num(r, "limit")))
	if err != nil {
		s.fail(w, err, s.where(q.Get("id")))
		return
	}
	say(w, page{is, next})
}

func (s *Store) apiAll(w http.ResponseWriter, r *http.Request) {
	is, next, err := s.All(r.URL.Query().Get("after"), int(num(r, "limit")))
	if err != nil {
		s.fail(w, err, "")
		return
	}
	say(w, page{is, next})
}

func (s *Store) apiChanges(w http.ResponseWriter, r *http.Request) {
	is, gone, anchor, more, err := s.Changes(r.URL.Query().Get("anchor"), int(num(r, "limit")))
	if err != nil {
		s.fail(w, err, "")
		return
	}
	say(w, struct {
		Items  []Item   `json:"items"`
		Gone   []string `json:"gone"`
		Anchor string   `json:"anchor"`
		More   bool     `json:"more"`
	}{is, gone, anchor, more})
}

// apiContent sends a file, or with from and size a part of it. The item it is of is in a
// header, in base64: its version is that of the bytes.
func (s *Store) apiContent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("id")
	i, err := s.Open(r.Context(), id)
	if err == nil && q.Get("version") != "" && q.Get("version") != i.Version {
		err = drive.ErrChanged
	}
	if err != nil {
		s.fail(w, err, s.where(id))
		return
	}
	from, n := num(r, "from"), i.Size
	if q.Get("size") != "" {
		n = num(r, "size")
	}
	if from < 0 || from > i.Size {
		from = i.Size
	}
	n = max(0, min(n, i.Size-from))
	b, _ := json.Marshal(i)
	h := &late{w: w, begin: func() {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
		w.Header().Set("X-Item", base64.StdEncoding.EncodeToString(b))
	}}
	if n > 0 {
		err = s.Read(r.Context(), id, i.Version, from, n, h)
	}
	switch {
	case err == nil:
		h.start()
	case !h.on:
		s.fail(w, err, s.where(id))
	default:
		panic(http.ErrAbortHandler) // the length that was promised doesn't arrive, which says it
	}
}

// late sends the headers with the first bytes: until then it can still be an error.
type late struct {
	w     http.ResponseWriter
	begin func()
	on    bool
}

func (l *late) start() {
	if !l.on {
		l.on = true
		l.begin()
		l.w.WriteHeader(http.StatusOK)
	}
}
func (l *late) Write(b []byte) (int, error) { l.start(); return l.w.Write(b) }

// Thumber is an FS whose devices make small pictures of what they have.
type Thumber interface {
	Thumbnail(ctx context.Context, path string, size int) ([]byte, error)
}

func (s *Store) apiThumbnail(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	p, err := s.Path(id)
	t, ok := s.fs.(Thumber)
	if err == nil && !ok {
		err = drive.ErrNotExist
	}
	var b []byte
	if err == nil {
		b, err = limited(s, r.Context(), p, opLimit, opLimit, func(ctx context.Context) ([]byte, error) { return t.Thumbnail(ctx, p, int(num(r, "size"))) })
	}
	if err != nil {
		s.fail(w, err, p)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(b)
}

func (s *Store) apiTake(w http.ResponseWriter, r *http.Request) {
	u, err := s.Take(r.Body, r.ContentLength)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		f := fault{Error: "There isn’t enough free space on this Mac to send this.", Code: "herefull"}
		if !drive.IsNoSpace(err) {
			f = s.fault(err, "")
		}
		_ = json.NewEncoder(w).Encode(f)
		return
	}
	say(w, map[string]int64{"content": u.ID})
}

func (s *Store) apiDrop(w http.ResponseWriter, r *http.Request) {
	if u, ok := s.Taken(num(r, "content")); ok {
		s.Drop(u)
	}
	say(w, struct{}{})
}

// lines writes what happens while something is on its way.
type lines struct {
	mu   sync.Mutex
	w    http.ResponseWriter
	last time.Time
}

func (l *lines) write(v any) {
	b, _ := json.Marshal(v)
	_, _ = l.w.Write(append(b, '\n'))
	_ = http.NewResponseController(l.w).Flush()
}

func (l *lines) show(sent, size int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.last) > 200*time.Millisecond {
		l.last = time.Now()
		l.write(map[string]int64{"sent": sent, "size": size})
	}
}

// with keeps extra with what a change made of an item.
func (s *Store) with(i Item, err error, extra *string) (Item, error) {
	if err != nil || extra == nil || *extra == i.Extra {
		return i, err
	}
	return s.SetExtra(i.ID, *extra)
}

func (s *Store) apiExtra(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	i, err := s.Item(in.ID)
	if i, err = s.with(i, err, in.Extra); err != nil {
		s.fail(w, err, s.where(in.ID))
		return
	}
	say(w, i)
}

// apiPackage looks at a package, begins to write one with the version base, or ends that.
func (s *Store) apiPackage(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	var i Item
	var other bool
	var err error
	switch {
	case in.Begin && in.ID == "":
		p := join(s.where(in.Parent), in.Name)
		s.making(p, 0, time.Now().UnixMilli())
		i, err = s.Make(r.Context(), in.Parent, in.Name)
		s.made(p, err)
	case in.Begin:
		i, other, err = s.Fill(r.Context(), in.ID, in.Base)
	case in.End:
		i, err = s.Filled(r.Context(), in.ID)
	default:
		i, err = s.Seal(r.Context(), in.ID)
	}
	if err != nil {
		s.fail(w, err, s.where(in.ID))
		return
	}
	say(w, outcome{&i, other})
}

// apiLook looks at a folder that is on the screen, unless that was done just now. A big one is
// looked at less often.
func (s *Store) apiLook(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	defer say(w, struct{}{})
	id, ok := parseID(in.ID)
	if !ok {
		return
	}
	s.mu.Lock()
	f, err := s.get(id)
	n := 0
	_ = s.db.QueryRow(`SELECT count(*) FROM items WHERE parent=? AND gone=0`, id).Scan(&n)
	s.mu.Unlock()
	if err != nil || !f.dir || f.listed == 0 || stamp()-f.listed < 4+int64(n/100) {
		return
	}
	_ = s.look(r.Context(), id)
}

func (s *Store) apiFind(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	i, err := s.Find(r.Context(), q.Get("parent"), q.Get("name"))
	if err != nil {
		s.fail(w, err, s.where(q.Get("parent")))
		return
	}
	say(w, i)
}

type outcome struct {
	Item  *Item `json:"item,omitempty"`
	Other bool  `json:"other,omitempty"` // it is someone else's version, and ours is next to it
}

// work runs a change and tells how it goes.
func (s *Store) work(w http.ResponseWriter, p string, f func(show func(sent, size int64)) (Item, bool, error)) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	l := &lines{w: w}
	i, other, err := f(func(sent, size int64) { s.sending(p, sent, size); l.show(sent, size) })
	s.settled(p, err)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.write(s.fault(err, p))
		return
	}
	l.write(outcome{&i, other})
}

type changeIn struct {
	ID, Parent, Name, Base string
	Begin, End             bool
	Dir, All, Strict       bool // strict: if someone else changed it, nothing is stored
	Extra                  *string
	Content, Mtime         int64
}

func (s *Store) read(w http.ResponseWriter, r *http.Request) (in changeIn, ok bool) {
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return in, false
	}
	return in, true
}

var errNoContent = errors.New("the content has to be handed over again")

func (s *Store) apiCreate(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	p := join(s.where(in.Parent), in.Name)
	size := int64(0)
	if u, ok := s.Taken(in.Content); ok {
		size = u.size
	}
	s.making(p, size, in.Mtime)
	s.work(w, p, func(show func(sent, size int64)) (_ Item, _ bool, err error) {
		defer func() { s.made(p, err) }()
		if in.Dir {
			i, err := s.Create(r.Context(), in.Parent, in.Name, nil, 0, nil)
			i, err = s.with(i, err, in.Extra)
			return i, false, err
		}
		u, ok := s.Taken(in.Content)
		if !ok {
			return Item{}, false, errNoContent
		}
		defer s.Drop(u)
		i, err := s.Create(r.Context(), in.Parent, in.Name, u, in.Mtime, show)
		i, err = s.with(i, err, in.Extra)
		return i, false, err
	})
}

func (s *Store) apiReplace(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	s.work(w, s.where(in.ID), func(show func(sent, size int64)) (Item, bool, error) {
		u, ok := s.Taken(in.Content)
		if !ok {
			return Item{}, false, errNoContent
		}
		defer s.Drop(u)
		if in.Strict {
			if i, err := s.Open(r.Context(), in.ID); err != nil || i.Version != in.Base {
				return Item{}, false, errOr(err, drive.ErrChanged)
			}
		}
		i, other, err := s.Replace(r.Context(), in.ID, in.Base, u, in.Mtime, show)
		i, err = s.with(i, err, in.Extra)
		return i, other, err
	})
}

func (s *Store) apiMove(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	s.work(w, s.where(in.ID), func(show func(sent, size int64)) (Item, bool, error) {
		i, err := s.Move(r.Context(), in.ID, in.Parent, in.Name, show)
		return i, false, err
	})
}

func (s *Store) apiRemove(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	if err := s.Remove(r.Context(), in.ID, in.Base, in.All); err != nil {
		s.fail(w, err, s.where(in.ID))
		return
	}
	say(w, struct{}{})
}

// ---------- what waits ----------

// Waiting is a change the system made and hasn't handed over, or couldn't.
type Waiting struct {
	ID     string `json:"id"`
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Error  string `json:"error"`
}

type progress struct{ sent, size int64 }

type waits struct {
	mu   sync.Mutex
	all  []Waiting
	made map[string]Waiting // by path: what was made here and isn't stored yet. The system lists only what we know already
	next int
	now  map[string]progress // by path
	errs map[string]string
}

func (s *Store) sending(p string, sent, size int64) {
	s.wait.mu.Lock()
	defer s.wait.mu.Unlock()
	s.wait.now[p] = progress{sent, size}
}

func (s *Store) settled(p string, err error) {
	s.wait.mu.Lock()
	defer s.wait.mu.Unlock()
	delete(s.wait.now, p)
	delete(s.wait.errs, p)
	switch Code(err) {
	case "readonly", "space", "refused", "noparent":
		if err != nil {
			s.wait.errs[p] = Sentence(err, p, s.opt.DeviceName)
		}
	}
}

// making notes something new that is handed over, or what came of that.
func (s *Store) making(p string, size, mtime int64) {
	s.wait.mu.Lock()
	x, had := s.wait.made[p]
	if !had {
		s.wait.next++
		x.ID, x.Name = "new-"+strconv.Itoa(s.wait.next), p
	}
	x.Size, x.Mtime = size, mtime
	s.wait.made[p] = x
	s.wait.mu.Unlock()
	if !had {
		time.AfterFunc(2*time.Second, func() { // most is stored by then
			s.wait.mu.Lock()
			_, still := s.wait.made[p]
			s.wait.mu.Unlock()
			if still {
				s.opt.Waits()
			}
		})
	}
}

func (s *Store) made(p string, err error) {
	if err != nil && Code(err) != "junk" {
		if !errors.Is(err, context.Canceled) {
			s.opt.Waits()
		}
		return // the system hands it over again
	}
	s.wait.mu.Lock()
	delete(s.wait.made, p)
	delete(s.wait.errs, p)
	s.wait.mu.Unlock()
}

// StillMade forgets new things that couldn't be stored and aren't on this computer any more:
// nobody says so when one is deleted or gets another name.
func (s *Store) StillMade(there func(path string) bool) {
	s.wait.mu.Lock()
	var ps []string
	for p := range s.wait.made {
		if _, now := s.wait.now[p]; !now {
			ps = append(ps, p)
		}
	}
	s.wait.mu.Unlock()
	for _, p := range ps {
		if !there(p) {
			s.made(p, nil)
			s.opt.Waits()
		}
	}
}

// SetWaiting takes what the system says about that, as JSON.
func (s *Store) SetWaiting(b []byte) {
	var in []Waiting
	if json.Unmarshal(b, &in) != nil {
		return
	}
	s.wait.mu.Lock()
	s.wait.all = in
	s.wait.mu.Unlock()
}

// Outgoing lists the changes that their devices don't have yet.
func (s *Store) Outgoing() []drive.Outgoing {
	s.wait.mu.Lock()
	defer s.wait.mu.Unlock()
	out := []drive.Outgoing{}
	all, have := slices.Clone(s.wait.all), map[string]bool{}
	for i, x := range all {
		if dir, err := s.Path(x.Parent); err == nil {
			all[i].Name = join(dir, x.Name)
		}
		have[all[i].Name] = true
	}
	for _, p := range slices.Sorted(maps.Keys(s.wait.made)) {
		if !have[p] {
			all = append(all, s.wait.made[p])
		}
	}
	for _, x := range all {
		p := x.Name
		o := drive.Outgoing{ID: x.ID, Path: p, Size: x.Size, Mtime: x.Mtime, Since: x.Mtime, State: "waiting"}
		if e := s.wait.errs[p]; e != "" {
			o.State, o.Error = "failed", e
		}
		if g, ok := s.wait.now[p]; ok {
			o.State, o.Sent, o.Size = "sending", g.sent, g.size
		}
		out = append(out, o)
	}
	return out
}
