package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type HookCredentials struct {
	URL string
	Key []byte
}

var ErrHookKey = errors.New("event hook encryption key unavailable")

func hookCipher() (cipher.AEAD, error) {
	secret := os.Getenv("CRYPTO_SECRET")
	if secret == "" {
		secret = os.Getenv("SESSION_SECRET")
	}
	if len(secret) < 32 {
		return nil, ErrHookKey
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("new-api/event-hooks/v1"))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func OpenHookCredentials(ep model.HookEndpoint) (HookCredentials, error) {
	var credentials HookCredentials
	aead, err := hookCipher()
	if err != nil {
		return credentials, err
	}
	enc, err := base64.StdEncoding.DecodeString(ep.Credentials)
	if err != nil {
		return credentials, err
	}
	raw, err := aead.Open(nil, nil, enc, []byte(ep.ID))
	if err != nil {
		return credentials, ErrHookKey
	}
	err = common.Unmarshal(raw, &credentials)
	return credentials, err
}

func SealHookCredentials(ep *model.HookEndpoint, credentials HookCredentials, rotate bool) (string, error) {
	aead, err := hookCipher()
	if err != nil {
		return "", err
	}
	var revealed string
	if rotate {
		credentials.Key = make([]byte, 32)
		if _, err = rand.Read(credentials.Key); err != nil {
			return "", err
		}
		revealed = "whsec_" + base64.StdEncoding.EncodeToString(credentials.Key)
	}
	raw, err := common.Marshal(credentials)
	if err != nil {
		return "", err
	}
	ep.Credentials = base64.StdEncoding.EncodeToString(aead.Seal(nil, nil, raw, []byte(ep.ID)))
	return revealed, nil
}

// Restrict IPv6 to global unicast space. Exclude transition and documentation ranges.
var (
	hookGlobalV6        = netip.MustParsePrefix("2000::/3")
	hook6to4            = netip.MustParsePrefix("2002::/16")
	hookDocumentationV6 = netip.MustParsePrefix("3fff::/20")
)

// Resolve once per attempt. Connect only to a checked IP, retaining the original
// host for certificate verification. Never inherit proxy or global fetch overrides.
func ResolveHookURL(ctx context.Context, raw string) (string, string, error) {
	invalid := errors.New("invalid webhook destination")
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Hostname() == "" || len(u.Host) > 255 || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "%") {
		return "", "", invalid
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", "", invalid
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil || len(ips) == 0 {
		return "", "", invalid
	}
	policy := common.SSRFProtection{}
	for _, addr := range ips {
		addr = addr.Unmap()
		if !addr.IsGlobalUnicast() || !policy.IsIPAccessAllowed(net.IP(addr.AsSlice())) || (addr.Is6() && (!hookGlobalV6.Contains(addr) || hook6to4.Contains(addr) || hookDocumentationV6.Contains(addr))) {
			return "", "", invalid
		}
	}
	return u.Host, net.JoinHostPort(ips[0].Unmap().String(), port), nil
}

func signedHookRequest(ctx context.Context, credentials HookCredentials, event model.HookEvent, now int64) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credentials.URL, strings.NewReader(event.Payload))
	if err != nil {
		return nil, err
	}
	ts := strconv.FormatInt(now, 10)
	mac := hmac.New(sha256.New, credentials.Key)
	mac.Write([]byte(event.ID + "." + ts + "." + event.Payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", event.ID)
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

// Return only bounded categories, never an error containing the URL or response.
func SendHook(ctx context.Context, ep model.HookEndpoint, event model.HookEvent) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	credentials, err := OpenHookCredentials(ep)
	if err != nil {
		return 0, "key"
	}
	_, address, err := ResolveHookURL(ctx, credentials.URL)
	if err != nil {
		return 0, "destination"
	}
	req, err := signedHookRequest(ctx, credentials, event, time.Now().Unix())
	if err != nil {
		return 0, "destination"
	}
	transport := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32768,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return 0, "network"
	}
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, "http"
}
