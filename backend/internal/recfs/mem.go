package recfs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"testing/fstest"
	"time"
)

// Mem is an in-memory FS for mock mode and tests (PRINCIPLES.md,
// "Mock-first development"). Paths are absolute ("/media/hdd/movie/x.ts");
// folders exist implicitly through the files inside them. Safe for
// concurrent use.
type Mem struct {
	mu sync.RWMutex
	m  fstest.MapFS
	// mounts: folder → mount key, for tests of moves across file systems
	// (SetMount); everything else is on one mount.
	mounts map[string]string
}

// NewMem returns a Mem holding files (path → content).
func NewMem(files map[string]string) *Mem {
	m := fstest.MapFS{}
	for p, content := range files {
		m[key(p)] = &fstest.MapFile{Data: []byte(content), Mode: 0o644, ModTime: time.Date(2026, 9, 1, 20, 15, 0, 0, time.UTC)}
	}
	return &Mem{m: m}
}

func key(p string) string {
	k := strings.Trim(p, "/")
	if k == "" {
		return "."
	}
	return k
}

func (s *Mem) ReadDir(name string) ([]fs.DirEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fs.ReadDir(s.m, key(name))
}

func (s *Mem) Lstat(name string) (fs.FileInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fs.Stat(s.m, key(name))
}

func (s *Mem) ReadFile(name string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fs.ReadFile(s.m, key(name))
}

// Open reads a copy of the file, so a later write doesn't change it.
func (s *Mem) Open(name string) (io.ReadSeekCloser, error) {
	b, err := s.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return nopSeekCloser{bytes.NewReader(b)}, nil
}

type nopSeekCloser struct{ *bytes.Reader }

func (nopSeekCloser) Close() error { return nil }

func (s *Mem) Rename(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Like the real file system's rename here: nothing is replaced.
	if _, there := s.m[key(to)]; there {
		return ErrTargetExists
	}
	for k := range s.m { // a folder exists through the files inside it
		if strings.HasPrefix(k, key(to)+"/") {
			return ErrTargetExists
		}
	}
	f, ok := s.m[key(from)]
	// A folder moves with everything below it (it may exist only through
	// the files inside).
	moved := false
	for k, v := range s.m {
		if strings.HasPrefix(k, key(from)+"/") {
			delete(s.m, k)
			s.m[key(to)+k[len(key(from)):]] = v
			moved = true
		}
	}
	if !ok && !moved {
		return &fs.PathError{Op: "rename", Path: from, Err: fs.ErrNotExist}
	}
	if ok {
		delete(s.m, key(from))
		s.m[key(to)] = f
	}
	return nil
}

func (s *Mem) WriteFile(name string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.m[key(name)]
	if !ok {
		return &fs.PathError{Op: "write", Path: name, Err: fs.ErrNotExist}
	}
	s.m[key(name)] = &fstest.MapFile{Data: append([]byte(nil), data...), Mode: f.Mode, ModTime: time.Now()}
	return nil
}

func (s *Mem) Create(name string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[key(name)]; ok {
		return &fs.PathError{Op: "create", Path: name, Err: fs.ErrExist}
	}
	s.m[key(name)] = &fstest.MapFile{Data: append([]byte(nil), data...), Mode: 0o644, ModTime: time.Now()}
	return nil
}

// Mkdir makes an explicit (possibly empty) folder; folders also exist
// implicitly through the files in them.
func (s *Mem) Mkdir(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := fs.Stat(s.m, key(name)); err == nil {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrExist}
	}
	s.m[key(name)] = &fstest.MapFile{Mode: fs.ModeDir | 0o755, ModTime: time.Now()}
	return nil
}

func (s *Mem) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.m[key(name)]
	if !ok {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
	}
	if f.Mode.IsDir() { // like the OS: only an empty folder
		for k := range s.m {
			if strings.HasPrefix(k, key(name)+"/") {
				return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrExist}
			}
		}
	}
	delete(s.m, key(name))
	return nil
}

// Put adds or overwrites one file — for tests that need a fixture beyond
// what NewMem's initial set covers.
func (s *Mem) Put(path, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key(path)] = &fstest.MapFile{Data: []byte(content), Mode: 0o644, ModTime: time.Date(2026, 9, 1, 20, 15, 0, 0, time.UTC)}
}

// Paths lists every file, sorted — for tests and the mock's movie listing.
func (s *Mem) Paths() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.m))
	for k, f := range s.m {
		if !f.Mode.IsDir() {
			out = append(out, "/"+k)
		}
	}
	sort.Strings(out)
	return out
}

// Size of a file's content.
func (s *Mem) Size(name string) int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if f, ok := s.m[key(name)]; ok {
		return int64(len(f.Data))
	}
	return 0
}

// SetMount puts dir and everything below it on its own mount named key; a key
// of "" makes reading the mount fail (a share that went away).
func (s *Mem) SetMount(dir, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mounts == nil {
		s.mounts = map[string]string{}
	}
	s.mounts[path.Clean("/"+strings.Trim(dir, "/"))] = key
}

// MountKey implements Devicer: the key of the longest SetMount folder that
// holds name, else "mem".
func (s *Mem) MountKey(name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := path.Clean("/" + strings.Trim(name, "/"))
	best, key := "", "mem"
	for d, k := range s.mounts {
		if (p == d || d == "/" || strings.HasPrefix(p, d+"/")) && len(d) > len(best) {
			best, key = d, k
		}
	}
	if key == "" {
		return "", errors.New("mount not readable")
	}
	return key, nil
}
