package core

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

const (
	// CallbackPath is the fixed authd callback route.
	CallbackPath = "/auth"
	// MinCallbackSecretLength is the minimum per-instance callback secret length.
	MinCallbackSecretLength = 32
	// MaxCallbackSecretLength is the maximum per-instance callback secret length.
	MaxCallbackSecretLength = 256
)

// CallbackEndpoint is a parsed/validated loopback HTTPS Core auth callback URL.
type CallbackEndpoint struct {
	URL      string
	Username string
	Password string
	Host     string
	Port     int
	Path     string
}

// BuildCallbackURL constructs the approved URL userinfo callback URL:
// https://<instance-id>:<secret>@127.0.0.1:<port>/auth
func BuildCallbackURL(instanceID, secret string, port int) (string, error) {
	if strings.TrimSpace(instanceID) == "" || len(instanceID) > 64 || strings.ContainsAny(instanceID, ":@/?#\x00\r\n ") {
		return "", errors.New("core: invalid callback instance id")
	}
	if len(secret) < MinCallbackSecretLength || len(secret) > MaxCallbackSecretLength || !safeSecretString(secret) || strings.ContainsAny(secret, ":@/?# \t") {
		return "", errors.New("core: invalid callback secret")
	}
	if port < 1 || port > 65535 {
		return "", errors.New("core: invalid callback port")
	}
	u := &url.URL{
		Scheme: "https",
		User:   url.UserPassword(instanceID, secret),
		Host:   net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		Path:   CallbackPath,
	}
	raw := u.String()
	if err := validateCallbackURL(raw, true); err != nil {
		return "", err
	}
	return raw, nil
}

func validateCallbackURL(raw string, requireCredentials bool) error {
	if raw == "" || len(raw) > 512 || strings.ContainsAny(raw, "\x00\r\n") {
		return errors.New("core: auth.http.url must be a loopback https URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("core: auth.http.url must be a loopback https URL")
	}
	if u.Path != CallbackPath {
		return errors.New("core: auth.http.url must use the fixed /auth route")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("core: auth.http.url must use a loopback IP address")
	}
	port := u.Port()
	if port == "" {
		return errors.New("core: auth.http.url must include a loopback port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("core: invalid auth.http.url port")
	}
	if u.User != nil {
		username := u.User.Username()
		password, hasPassword := u.User.Password()
		if username == "" || len(username) > 64 || strings.ContainsAny(username, ":/?#@\x00\r\n ") {
			return errors.New("core: invalid auth.http.url userinfo")
		}
		if !hasPassword || len(password) < MinCallbackSecretLength || len(password) > MaxCallbackSecretLength || !safeSecretString(password) || strings.ContainsAny(password, ":@/?# \t") {
			return errors.New("core: invalid auth.http.url userinfo secret")
		}
	} else if requireCredentials {
		return errors.New("core: auth.http.url requires instance userinfo credentials")
	}
	return nil
}

// ParseCallbackEndpoint parses and validates a callback URL. requireCredentials
// enforces the M6 URL userinfo form.
func ParseCallbackEndpoint(raw string, requireCredentials bool) (CallbackEndpoint, error) {
	var out CallbackEndpoint
	if err := validateCallbackURL(raw, requireCredentials); err != nil {
		return out, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return out, errors.New("core: invalid callback URL")
	}
	port, _ := strconv.Atoi(u.Port())
	out = CallbackEndpoint{URL: raw, Host: u.Hostname(), Port: port, Path: u.Path}
	if u.User != nil {
		out.Username = u.User.Username()
		out.Password, _ = u.User.Password()
	}
	return out, nil
}

// CallbackURLHasCredentials reports whether the URL includes userinfo.
func CallbackURLHasCredentials(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User != nil
}

// RedactCallbackURL removes userinfo (and query/fragment) so the callback
// secret is never exposed in API metadata/logs/errors.
func RedactCallbackURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[REDACTED]"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}
