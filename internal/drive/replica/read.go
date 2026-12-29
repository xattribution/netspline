package replica

import (
	"context"
	"errors"
	"io"
	"time"

	"netspline/internal/drive"
)

const (
	piece      = 4 << 20
	piecesOnce = 4
	readTries  = 6 // of a piece, when the line breaks
)

// Open says what the content of a file is right now: the version a read of it gets.
func (s *Store) Open(ctx context.Context, id string) (Item, error) {
	n, ok := parseID(id)
	if !ok {
		return Item{}, drive.ErrNotExist
	}
	s.mu.Lock()
	r, err := s.get(n)
	p := ""
	if err == nil {
		p, err = s.path(n)
	}
	s.mu.Unlock()
	if err != nil {
		return Item{}, err
	}
	if r.dir {
		return Item{}, drive.ErrIsDir
	}
	i, err := s.stat(ctx, p)
	if errors.Is(err, drive.ErrNotExist) || err == nil && (i.Dir || i.Version() != (drive.Version{Size: r.size, Mtime: r.mtime})) {
		if lerr := s.look(ctx, r.parent); lerr != nil {
			return Item{}, lerr
		}
		return s.Item(id)
	}
	if err != nil {
		return Item{}, err
	}
	return s.Item(id)
}

// Read writes n bytes of a file from off on to w. If the file isn't the version v any more
// it is ErrChanged, and what was written so far is of no use.
func (s *Store) Read(ctx context.Context, id, v string, off, n int64, w io.Writer) error {
	ver, ok := parseVersion(v)
	if !ok {
		return drive.ErrChanged
	}
	num, ok := parseID(id)
	if !ok {
		return drive.ErrNotExist
	}
	s.mu.Lock()
	r, err := s.get(num)
	p := ""
	if err == nil {
		p, err = s.path(num)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	err = s.copyOut(ctx, p, ver, off, n, w)
	if errors.Is(err, drive.ErrChanged) || errors.Is(err, drive.ErrNotExist) {
		go func() { _ = s.look(s.ctx, r.parent) }()
	}
	return err
}

// copyOut fetches a few pieces at once and writes them in order.
func (s *Store) copyOut(ctx context.Context, p string, v drive.Version, off, n int64, w io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type got struct {
		b   []byte
		err error
	}
	line := make(chan chan got, piecesOnce-1)
	go func() {
		defer close(line)
		for end := off + n; off < end; {
			size, at, ch := min(piece, end-off), off, make(chan got, 1)
			select {
			case line <- ch:
			case <-ctx.Done():
				return
			}
			go func() {
				b, err := s.piece(ctx, p, v, at, size)
				ch <- got{b, err}
			}()
			off += size
		}
	}()
	for ch := range line {
		g := <-ch
		if g.err != nil {
			return g.err
		}
		if _, err := w.Write(g.b); err != nil {
			return err
		}
		drive.Progress(ctx)
	}
	return ctx.Err()
}

func (s *Store) piece(ctx context.Context, p string, v drive.Version, off, n int64) ([]byte, error) {
	b := make([]byte, n)
	have := int64(0)
	for try := 0; ; try++ {
		part, err := limited(s, ctx, p, 15*time.Second, 25*time.Second, func(ctx context.Context) ([]byte, error) {
			own := make([]byte, n-have) // not b: a call that was given up may still write
			m, err := s.fs.ReadAt(ctx, p, v, own, off+have)
			return own[:m], err
		})
		m := copy(b[have:], part)
		if have += int64(m); have == n {
			return b, nil
		}
		if err == nil || errors.Is(err, io.EOF) {
			if m == 0 {
				return nil, drive.ErrChanged // shorter than it said
			}
			continue
		}
		if ctx.Err() != nil || try >= readTries || errors.Is(err, drive.ErrChanged) || errors.Is(err, drive.ErrNotExist) || errors.Is(err, drive.ErrReadOnly) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond << min(try, 4)):
		}
	}
}
