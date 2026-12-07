// Package pushrelay sends fixed, generic Flux notifications to APNs.
package pushrelay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	topic   = "org.omarchy.flux.ios"
	payload = `{"aps":{"alert":{"title":"Flux","body":"Open Flux to reconnect."}}}`
)

type provider struct {
	origin string
	client *http.Client
	key    *ecdsa.PrivateKey
	header string
	issuer string

	mu     sync.Mutex
	issued time.Time
	jwt    string
}

func appleID(s string) bool {
	if len(s) != 10 {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func newProvider(environment, teamID, keyID string, p8 []byte) (*provider, error) {
	var origin string
	switch environment {
	case "sandbox":
		origin = "https://api.sandbox.push.apple.com"
	case "production":
		origin = "https://api.push.apple.com"
	default:
		return nil, errors.New("explicit sandbox or production environment required")
	}
	if !appleID(teamID) || !appleID(keyID) {
		return nil, errors.New("valid Apple team ID and key ID required")
	}
	block, _ := pem.Decode(p8)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("APNs key must be an Apple PKCS#8 PEM key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("APNs key must be a P-256 private key")
	}
	var protocols http.Protocols
	protocols.SetHTTP2(true)
	return &provider{
		origin: origin,
		client: &http.Client{
			Transport: &http.Transport{
				Protocols:          &protocols,
				TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS12},
				IdleConnTimeout:    90 * time.Second,
				MaxConnsPerHost:    2,
				DisableCompression: true,
			},
			Timeout:       8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		key:    key,
		header: base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ES256","kid":"` + keyID + `"}`)),
		issuer: teamID,
	}, nil
}

func (p *provider) authorization(now time.Time) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Apple rejects tokens older than one hour and discourages frequent refreshes.
	if p.jwt != "" && !now.Before(p.issued) && now.Sub(p.issued) < 50*time.Minute {
		return p.jwt, nil
	}
	claims := `{"iss":"` + p.issuer + `","iat":` + strconv.FormatInt(now.Unix(), 10) + `}`
	unsigned := p.header + "." + base64.RawURLEncoding.EncodeToString([]byte(claims))
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, p.key, digest[:])
	if err != nil {
		return "", err
	}
	var signature [64]byte // JWS ES256 uses raw, fixed-width R || S, not DER.
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	p.jwt = "bearer " + unsigned + "." + base64.RawURLEncoding.EncodeToString(signature[:])
	p.issued = now
	return p.jwt, nil
}

func (p *provider) send(ctx context.Context, token string) int {
	now := time.Now()
	auth, err := p.authorization(now)
	if err != nil {
		return http.StatusServiceUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.origin+"/3/device/"+token, strings.NewReader(payload))
	if err != nil {
		return http.StatusServiceUnavailable
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-expiration", strconv.FormatInt(now.Add(2*time.Minute).Unix(), 10))
	req.Header.Set("apns-collapse-id", "flux-pending")
	res, err := p.client.Do(req)
	if err != nil {
		// URL errors include the device token. Never return or log them.
		return http.StatusServiceUnavailable
	}
	defer res.Body.Close()
	if res.ProtoMajor != 2 {
		return http.StatusServiceUnavailable
	}
	switch res.StatusCode {
	case http.StatusOK:
		return http.StatusNoContent
	case http.StatusTooManyRequests:
		return http.StatusTooManyRequests
	case http.StatusBadRequest, http.StatusGone:
		var rejection struct{ Reason string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&rejection) == nil {
			if res.StatusCode == http.StatusGone && rejection.Reason == "Unregistered" ||
				res.StatusCode == http.StatusBadRequest && (rejection.Reason == "BadDeviceToken" || rejection.Reason == "DeviceTokenNotForTopic") {
				return http.StatusGone
			}
		}
	}
	return http.StatusServiceUnavailable
}
