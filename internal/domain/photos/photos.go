// Package photos keeps the family photos for the slideshow: uploaded from
// the web app, shrunk for the screen, shown in a different order every day.
//
// Files live in the data directory:
//
//	photos/original/<id>.<jpg|png>   as uploaded, for the backup
//	photos/display/<id>.jpg          fits the screen
//	photos/thumb/<id>.jpg            for the web app grid
//
// and the index in photos.json.
package photos

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// TopicPhotos is published when the set of photos changes.
const TopicPhotos bus.Topic = "photos"

// MaxPhotos keeps the data directory within what a microSD card and the
// nightly backup handle comfortably.
const MaxPhotos = 3000

// Photo is one entry of the index.
type Photo struct {
	ID       string    `json:"id"`
	Taken    time.Time `json:"taken,omitzero"` // from EXIF, zero if unknown
	Uploaded time.Time `json:"uploaded"`
	By       string    `json:"by"`
	Width    int       `json:"width"` // display version
	Height   int       `json:"height"`
	Format   string    `json:"format"` // of the original: jpeg | png
	Hidden   bool      `json:"hidden,omitempty"`
}

// Processed is what the image processor returns.
type Processed struct {
	Display, Thumb []byte
	Width, Height  int
	Taken          time.Time
	Format         string
}

// Processor converts an upload. Implementations: adapter/imaging.
type Processor interface {
	Process(data []byte) (Processed, error)
}

// Store persists the index. Implementations: adapter/filestore.
type Store interface {
	Load(v any) error
	Save(v any) error
}

// Errors returned to the web app.
var (
	ErrNotFound = errors.New("photo not found")
	ErrFull     = errors.New("too many photos")
)

// Kind selects a version of a photo.
type Kind string

// Versions of a photo.
const (
	Display Kind = "display"
	Thumb   Kind = "thumb"
)

var idRE = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Service manages the photos.
type Service struct {
	dir     string
	proc    Processor
	store   Store
	clock   clock.Clock
	loc     *time.Location
	publish func(bus.Topic)

	work sync.Mutex // one photo at a time: decoding needs a lot of memory
	mu   sync.RWMutex
	idx  []Photo
}

// NewService loads the index. dir is the photos directory.
func NewService(dir string, proc Processor, store Store, c clock.Clock, loc *time.Location, publish func(bus.Topic)) (*Service, error) {
	if publish == nil {
		publish = func(bus.Topic) {}
	}
	s := &Service{dir: dir, proc: proc, store: store, clock: c, loc: loc, publish: publish}
	if err := store.Load(&s.idx); err != nil {
		return nil, err
	}
	for _, sub := range []string{"original", "display", "thumb"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Add processes and stores one upload.
func (s *Service) Add(data []byte, user string) (Photo, error) {
	s.mu.RLock()
	n := len(s.idx)
	s.mu.RUnlock()
	if n >= MaxPhotos {
		return Photo{}, ErrFull
	}

	s.work.Lock()
	res, err := s.proc.Process(data)
	s.work.Unlock()
	if err != nil {
		return Photo{}, err
	}

	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return Photo{}, err
	}
	p := Photo{
		ID: hex.EncodeToString(b), Taken: res.Taken, Uploaded: s.clock.Now().UTC(), By: user,
		Width: res.Width, Height: res.Height, Format: res.Format,
	}
	ext := ".jpg"
	if p.Format == "png" {
		ext = ".png"
	}
	files := map[string][]byte{
		filepath.Join(s.dir, "original", p.ID+ext):   data,
		filepath.Join(s.dir, "display", p.ID+".jpg"): res.Display,
		filepath.Join(s.dir, "thumb", p.ID+".jpg"):   res.Thumb,
	}
	for path, content := range files {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			s.removeFiles(p)
			return Photo{}, err
		}
	}

	s.mu.Lock()
	s.idx = append(s.idx, p)
	err = s.store.Save(s.idx)
	if err != nil {
		s.idx = s.idx[:len(s.idx)-1]
	}
	s.mu.Unlock()
	if err != nil {
		s.removeFiles(p)
		return Photo{}, err
	}
	s.publish(TopicPhotos)
	return p, nil
}

// All returns every photo, newest upload first.
func (s *Service) All() []Photo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]Photo(nil), s.idx...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Uploaded.After(out[j].Uploaded) })
	return out
}

// Count returns how many photos are shown in the slideshow.
func (s *Service) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, p := range s.idx {
		if !p.Hidden {
			n++
		}
	}
	return n
}

// Slideshow returns the visible photos in today's order. The order changes
// every day but stays the same through the day, so a display that reloads
// does not start showing the same photos again.
func (s *Service) Slideshow() []Photo {
	day := s.clock.Now().In(s.loc).Format("2006-01-02")
	s.mu.RLock()
	var out []Photo
	for _, p := range s.idx {
		if !p.Hidden {
			out = append(out, p)
		}
	}
	s.mu.RUnlock()
	key := func(p Photo) uint64 {
		h := fnv.New64a()
		_, _ = h.Write([]byte(day + p.ID))
		return h.Sum64()
	}
	sort.Slice(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
	return out
}

// SetHidden hides a photo from the slideshow or shows it again.
func (s *Service) SetHidden(id string, hidden bool) error {
	s.mu.Lock()
	i := s.find(id)
	if i < 0 {
		s.mu.Unlock()
		return ErrNotFound
	}
	old := s.idx[i].Hidden
	s.idx[i].Hidden = hidden
	err := s.store.Save(s.idx)
	if err != nil {
		s.idx[i].Hidden = old
	}
	s.mu.Unlock()
	if err == nil {
		s.publish(TopicPhotos)
	}
	return err
}

// Delete removes a photo and its files. Backups made before keep it.
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	i := s.find(id)
	if i < 0 {
		s.mu.Unlock()
		return ErrNotFound
	}
	p := s.idx[i]
	before := s.idx
	s.idx = append(append([]Photo(nil), s.idx[:i]...), s.idx[i+1:]...)
	err := s.store.Save(s.idx)
	if err != nil {
		s.idx = before
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.removeFiles(p)
	s.publish(TopicPhotos)
	return nil
}

// Path returns the file of one version of a photo, for serving.
func (s *Service) Path(id string, kind Kind) (string, error) {
	if !idRE.MatchString(id) || (kind != Display && kind != Thumb) {
		return "", ErrNotFound
	}
	s.mu.RLock()
	found := s.find(id) >= 0
	s.mu.RUnlock()
	if !found {
		return "", ErrNotFound
	}
	return filepath.Join(s.dir, string(kind), id+".jpg"), nil
}

func (s *Service) find(id string) int {
	for i, p := range s.idx {
		if p.ID == id {
			return i
		}
	}
	return -1
}

func (s *Service) removeFiles(p Photo) {
	for _, path := range []string{
		filepath.Join(s.dir, "original", p.ID+".jpg"),
		filepath.Join(s.dir, "original", p.ID+".png"),
		filepath.Join(s.dir, "display", p.ID+".jpg"),
		filepath.Join(s.dir, "thumb", p.ID+".jpg"),
	} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("photo file not removed", "path", path, "err", err) // the index is what matters
		}
	}
}
