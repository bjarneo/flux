package pushrelay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fixture struct {
	h      *relay
	key    *ecdsa.PrivateKey
	bearer string
	token  string
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func signingKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestProviderDeployment(t *testing.T) {
	_, p8 := signingKey(t)
	for environment, want := range map[string]string{
		"sandbox":    "https://api.sandbox.push.apple.com",
		"production": "https://api.push.apple.com",
	} {
		p, err := newProvider(environment, "AAAAAAAAAA", "BBBBBBBBBB", p8)
		if err != nil || p.origin != want {
			t.Fatal("incorrect APNs environment")
		}
	}
	for _, invalid := range []string{"", "auto", "https://other.invalid"} {
		if _, err := newProvider(invalid, "AAAAAAAAAA", "BBBBBBBBBB", p8); err == nil {
			t.Fatal("accepted missing, ambiguous or caller-defined Apple endpoint")
		}
	}
	if _, err := New("sandbox", "AAAAAAAAAA", "BBBBBBBBBB", p8, nil); err == nil {
		t.Fatal("allowed startup without a laptop credential")
	}
}

func localRelay(t *testing.T, upstream http.HandlerFunc) fixture {
	t.Helper()
	key, p8 := signingKey(t)
	bearer := randomHex(t, 32)
	h, err := New("sandbox", "AAAAAAAAAA", "BBBBBBBBBB", p8, []byte(bearer+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(upstream)
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	r := h.(*relay)
	r.provider.origin = s.URL
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	r.provider.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	t.Cleanup(r.provider.client.CloseIdleConnections)
	return fixture{r, key, bearer, randomHex(t, 32)}
}

func (f fixture) request(method, path, bearer, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+bearer)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f fixture) wake() *httptest.ResponseRecorder {
	return f.request("POST", "/v1/wake", f.bearer, `{"token":"`+f.token+`"}`)
}

func checkJWT(t *testing.T, auth string, key *ecdsa.PublicKey) {
	t.Helper()
	jwt, ok := strings.CutPrefix(auth, "bearer ")
	parts := strings.Split(jwt, ".")
	if !ok || len(parts) != 3 {
		t.Fatal("expected bearer JWT")
	}
	header, _ := base64.RawURLEncoding.DecodeString(parts[0])
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if string(header) != `{"alg":"ES256","kid":"BBBBBBBBBB"}` || len(sig) != 64 {
		t.Fatal("incorrect ES256 header/signature format")
	}
	var c struct {
		Iss string
		Iat int64
	}
	if err := json.Unmarshal(claims, &c); err != nil || c.Iss != "AAAAAAAAAA" || c.Iat < time.Now().Add(-time.Minute).Unix() || c.Iat > time.Now().Unix() {
		t.Fatal("invalid provider claims")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(key, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("invalid provider signature")
	}
}

func TestGenericAlertOverHTTP2(t *testing.T) {
	type observed struct {
		method, path, body string
		h                  http.Header
		h2                 bool
	}
	received := make(chan observed, 1)
	f := localRelay(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- observed{r.Method, r.URL.RequestURI(), string(body), r.Header.Clone(), r.ProtoMajor == 2 && r.TLS.NegotiatedProtocol == "h2"}
		w.WriteHeader(http.StatusOK)
	})
	var auth string
	for range 2 {
		if w := f.wake(); w.Code != 204 || w.Body.Len() != 0 {
			t.Fatalf("acceptance returned %d", w.Code)
		}
		x := <-received
		if !x.h2 || x.method != "POST" || x.path != "/3/device/"+f.token || x.h.Get("apns-topic") != "org.omarchy.flux.ios" || x.h.Get("apns-push-type") != "alert" || x.h.Get("apns-priority") != "10" || x.h.Get("apns-collapse-id") != "flux-pending" {
			t.Fatal("incorrect APNs request")
		}
		if x.body != `{"aps":{"alert":{"title":"Flux","body":"Open Flux to reconnect."}}}` {
			t.Fatal("APNs payload must contain only the generic alert")
		}
		expires, err := strconv.ParseInt(x.h.Get("apns-expiration"), 10, 64)
		if ttl := expires - time.Now().Unix(); err != nil || ttl < 115 || ttl > 120 {
			t.Fatal("expected short provider expiration")
		}
		current := x.h.Get("Authorization")
		checkJWT(t, current, &f.key.PublicKey)
		if auth != "" && auth != current {
			t.Fatal("provider JWT not reused")
		}
		auth = current
	}
	fresh, err := f.h.provider.authorization(time.Now().Add(55 * time.Minute))
	if err != nil || fresh == auth {
		t.Fatal("provider JWT not refreshed before expiry")
	}
}

func TestRejectsUnauthorizedAndOutOfContractRequests(t *testing.T) {
	var sent atomic.Int32
	f := localRelay(t, func(w http.ResponseWriter, r *http.Request) { sent.Add(1) })
	body := `{"token":"` + f.token + `"}`
	for _, tc := range []struct {
		name, method, path, auth, body string
		want                           int
	}{
		{"wrong credential", "POST", "/v1/wake", randomHex(t, 32), body, 401},
		{"missing credential", "POST", "/v1/wake", "", body, 401},
		{"method", "GET", "/v1/wake", f.bearer, body, 405},
		{"query", "POST", "/v1/wake?topic=other", f.bearer, body, 404},
		{"extra field", "POST", "/v1/wake", f.bearer, strings.TrimSuffix(body, "}") + `,"topic":"other"}`, 400},
		{"duplicate field", "POST", "/v1/wake", f.bearer, strings.TrimSuffix(body, "}") + `,"token":"ff"}`, 400},
		{"case", "POST", "/v1/wake", f.bearer, strings.Replace(body, "token", "Token", 1), 400},
		{"empty", "POST", "/v1/wake", f.bearer, `{"token":""}`, 400},
		{"nonhex", "POST", "/v1/wake", f.bearer, `{"token":"../a"}`, 400},
		{"trailing", "POST", "/v1/wake", f.bearer, body + "{}", 400},
		{"oversize", "POST", "/v1/wake", f.bearer, body + strings.Repeat(" ", 1024), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if w := f.request(tc.method, tc.path, tc.auth, tc.body); w.Code != tc.want || w.Body.Len() != 0 {
				t.Errorf("got %d, want %d and empty body", w.Code, tc.want)
			}
		})
	}
	if sent.Load() != 0 {
		t.Fatal("forwarded rejected request")
	}
}

func TestProviderRejectionSemantics(t *testing.T) {
	for _, tc := range []struct {
		status int
		reason string
		want   int
	}{
		{410, "Unregistered", 410}, {400, "BadDeviceToken", 410}, {400, "DeviceTokenNotForTopic", 410},
		{410, "", 503}, {400, "BadTopic", 503}, {403, "ExpiredProviderToken", 503},
		{429, "TooManyRequests", 429}, {503, "Shutdown", 503}, {307, "", 503},
	} {
		t.Run(strconv.Itoa(tc.status)+tc.reason, func(t *testing.T) {
			var requests atomic.Int32
			f := localRelay(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"reason":"`+tc.reason+`"}`)
			})
			if w := f.wake(); w.Code != tc.want || w.Body.Len() != 0 || requests.Load() != 1 {
				t.Fatalf("returned %d, want %d without echoing or following redirect", w.Code, tc.want)
			}
		})
	}
}

func TestRateAndConcurrencyLimits(t *testing.T) {
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var calls atomic.Int32
	f := localRelay(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 4 {
			entered <- struct{}{}
			<-release
		}
	})
	result := make(chan int, 4)
	for range 4 {
		go func() { result <- f.wake().Code }()
	}
	for range 4 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			close(release)
			t.Fatal("requests did not reach fixture")
		}
	}
	busy := f.wake()
	close(release)
	if busy.Code != 429 || busy.Header().Get("Retry-After") == "" {
		t.Fatal("concurrent send limit ineffective")
	}
	for range 4 {
		if <-result != 204 {
			t.Fatal("in-flight request failed")
		}
	}
	for range 8 {
		if w := f.wake(); w.Code != 204 {
			t.Fatal("unexpected rate limit before minute quota")
		}
	}
	if w := f.wake(); w.Code != 429 || calls.Load() != 12 || w.Header().Get("Retry-After") == "" {
		t.Fatal("minute quota ineffective")
	}
}
