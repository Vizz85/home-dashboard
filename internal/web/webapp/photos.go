package webapp

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Vizz85/home-dashboard/internal/domain/photos"
	"github.com/Vizz85/home-dashboard/internal/i18n"
	"github.com/Vizz85/home-dashboard/internal/web/auth"
)

// Upload limits: phones send 3–10 MB photos; a few panoramas are larger.
const (
	maxPhotoBytes   = 30 << 20
	maxRequestBytes = 300 << 20 // a form with several photos, without JavaScript
)

// PhotoManager is what the app needs from the photos service.
type PhotoManager interface {
	All() []photos.Photo
	Count() int
	Add(data []byte, user string) (photos.Photo, error)
	SetHidden(id string, hidden bool) error
	Delete(id string) error
	Path(id string, kind photos.Kind) (string, error)
}

type photosData struct {
	Version string
	User    auth.User
	Photos  []photoView
	Count   int
	Visible int
	Message string
	Error   string
}

type photoView struct {
	ID     string
	Hidden bool
	Info   string // "14 luglio 2026 · Mamma"
}

func (h *Handler) registerPhotos(mux *http.ServeMux, private func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /app/photos", private(h.photosPage))
	mux.Handle("POST /app/photos", private(h.uploadPhotos))
	mux.Handle("POST /app/photos/{id}/{action}", private(h.photoAction))
	mux.Handle("GET /app/photos/{id}/thumb.jpg", private(h.photoThumb))
}

func (h *Handler) photosPage(w http.ResponseWriter, r *http.Request) {
	h.renderPhotos(w, r, http.StatusOK, r.URL.Query().Get("ok"), "")
}

func (h *Handler) renderPhotos(w http.ResponseWriter, r *http.Request, status int, msg, errMsg string) {
	u, _ := auth.UserFrom(r.Context())
	names := h.userNames()
	d := photosData{Version: h.Version, User: u, Error: errMsg, Visible: h.Photos.Count()}
	if msg != "" {
		d.Message = h.Translator.T("photos_uploaded", msg)
	}
	for _, p := range h.Photos.All() {
		when := p.Taken
		if when.IsZero() {
			when = p.Uploaded
		}
		when = when.In(h.Location)
		info := i18n.Capitalize(h.Translator.LongDate(when)) + " " + when.Format("2006")
		if n := names[p.By]; n != "" {
			info += " · " + n
		}
		d.Photos = append(d.Photos, photoView{ID: p.ID, Hidden: p.Hidden, Info: info})
	}
	d.Count = len(d.Photos)
	h.render(w, status, "photos", d)
}

// uploadPhotos accepts one or more files in the "photos" field. The page's
// script sends them one at a time to show progress; a plain form sends all.
func (h *Handler) uploadPhotos(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil { //nolint:gosec // G120: the body is capped by MaxBytesReader above
		h.photoError(w, r, http.StatusRequestEntityTooLarge, h.Translator.T("photos_too_large"))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File["photos"]
	if len(files) == 0 {
		h.photoError(w, r, http.StatusBadRequest, h.Translator.T("photos_none"))
		return
	}
	added := 0
	var failed []string
	for _, fh := range files {
		if fh.Size > maxPhotoBytes {
			failed = append(failed, fh.Filename)
			continue
		}
		f, err := fh.Open()
		if err != nil {
			failed = append(failed, fh.Filename)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxPhotoBytes+1))
		_ = f.Close()
		if err != nil {
			failed = append(failed, fh.Filename)
			continue
		}
		p, err := h.Photos.Add(data, u.ID)
		if err != nil {
			if errors.Is(err, photos.ErrFull) {
				h.photoError(w, r, http.StatusInsufficientStorage, h.Translator.T("photos_full"))
				return
			}
			slog.Warn("photo not added", "file", fh.Filename, "user", u.ID, "err", err)
			failed = append(failed, fh.Filename)
			continue
		}
		slog.Info("photo added", "id", p.ID, "user", u.ID, "bytes", len(data))
		added++
	}
	if len(failed) > 0 {
		h.photoError(w, r, http.StatusUnprocessableEntity, h.Translator.T("photos_failed", strings.Join(failed, ", ")))
		return
	}
	if r.Header.Get("X-Fragment") != "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/app/photos?ok="+strconv.Itoa(added), http.StatusSeeOther)
}

func (h *Handler) photoError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.Header.Get("X-Fragment") != "" {
		http.Error(w, msg, status)
		return
	}
	h.renderPhotos(w, r, status, "", msg)
}

func (h *Handler) photoAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var err error
	switch r.PathValue("action") {
	case "hide":
		err = h.Photos.SetHidden(id, true)
	case "show":
		err = h.Photos.SetHidden(id, false)
	case "delete":
		err = h.Photos.Delete(id)
		if err == nil {
			u, _ := auth.UserFrom(r.Context())
			slog.Info("photo deleted", "id", id, "user", u.ID)
		}
	default:
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, photos.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("photo action", "action", r.PathValue("action"), "err", err)
		http.Error(w, h.Translator.T("error_generic"), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app/photos#p-"+id, http.StatusSeeOther) //nolint:gosec // G710: a fragment on our own path; id matched an existing photo
}

func (h *Handler) photoThumb(w http.ResponseWriter, r *http.Request) {
	path, err := h.Photos.Path(r.PathValue("id"), photos.Thumb)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, path) //nolint:gosec // G703: Path only accepts ids of existing photos (16 hex digits)
}
