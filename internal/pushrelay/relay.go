package pushrelay

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

// New constructs a relay for one authorized laptop, one Apple environment and
// the Flux app topic. Neither credentials nor the endpoint come from requests.
func New(environment, teamID, keyID string, p8, bearer []byte) (http.Handler, error) {
	bearer = bytes.TrimSuffix(bytes.TrimSuffix(bearer, []byte("\n")), []byte("\r"))
	if len(bearer) < 32 || len(bearer) > 128 || bytes.IndexFunc(bearer, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return nil, errors.New("bearer file requires 32 to 128 visible ASCII characters")
	}
	p, err := newProvider(environment, teamID, keyID, p8)
	if err != nil {
		return nil, err
	}
	return &relay{provider: p, credential: sha256.Sum256(bearer), slots: make(chan struct{}, 4)}, nil
}

type relay struct {
	provider   *provider
	credential [sha256.Size]byte
	slots      chan struct{}

	mu     sync.Mutex
	recent [12]time.Time // global sliding minute for the single authorized sender
	oldest int
}

func (h *relay) allow(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.Sub(h.recent[h.oldest]) < time.Minute {
		return false
	}
	h.recent[h.oldest] = now
	h.oldest = (h.oldest + 1) % len(h.recent)
	return true
}

// decodeToken accepts exactly one case-sensitive field (including no duplicate
// token), then EOF. APNs does not promise a stable device token length.
func decodeToken(r io.Reader) string {
	d := json.NewDecoder(r)
	if v, err := d.Token(); err != nil || v != json.Delim('{') {
		return ""
	}
	if v, err := d.Token(); err != nil || v != "token" {
		return ""
	}
	var token string
	if err := d.Decode(&token); err != nil || len(token) == 0 || len(token) > 512 || len(token)%2 != 0 {
		return ""
	}
	for _, c := range token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return ""
		}
	}
	if v, err := d.Token(); err != nil || v != json.Delim('}') {
		return ""
	}
	if _, err := d.Token(); err != io.EOF {
		return ""
	}
	return token
}

func (h *relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RequestURI() != "/v1/wake" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	scheme, bearer, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	digest := sha256.Sum256([]byte(bearer))
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare(digest[:], h.credential[:]) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); contentType != "application/json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	token := decodeToken(http.MaxBytesReader(w, r.Body, 1024))
	if token == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !h.allow(time.Now()) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	status := h.provider.send(r.Context(), token)
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(status)
}
