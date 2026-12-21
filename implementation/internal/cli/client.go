package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type cliError struct {
	message string
	code    string
	status  int
	exit    int
}

func (e *cliError) Error() string { return e.message }

func usageErr(format string, args ...any) *cliError {
	return &cliError{message: fmt.Sprintf(format, args...), exit: 2}
}

func configErr(format string, args ...any) *cliError {
	return &cliError{message: fmt.Sprintf(format, args...), exit: 2}
}

func exitCodeForStatus(status int, code string) int {
	switch code {
	case "unauthenticated", "forbidden":
		return 3
	case "not_found":
		return 4
	case "conflict", "precondition_failed", "idempotency_conflict", "idempotency_in_progress":
		return 5
	case "rate_limited", "too_many_requests":
		return 6
	case "validation_failed", "invalid_query", "invalid_cursor", "unsupported_media_type":
		return 2
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return 3
	case http.StatusNotFound:
		return 4
	case http.StatusConflict, http.StatusPreconditionFailed:
		return 5
	case http.StatusTooManyRequests:
		return 6
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusMethodNotAllowed, http.StatusNotAcceptable:
		return 2
	}
	return 1
}

type apiClient struct {
	base        *url.URL
	httpClient  *http.Client
	token       string
	session     *sessionFile
	sessionPath string
	tenantSlug  string
}

type resolvedContext struct {
	configFile  string
	name        string
	entry       contextEntry
	session     *sessionFile
	sessionPath string
}

func resolveContext(globals *globalOptions) (resolvedContext, error) {
	var rc resolvedContext
	configFile, err := configPath(globals.configPath)
	if err != nil {
		return rc, configErr("%v", err)
	}
	rc.configFile = configFile
	cf, err := loadContextFile(configFile)
	if err != nil {
		return rc, configErr("%v", err)
	}
	name := strings.TrimSpace(globals.contextName)
	if name == "" {
		name = strings.TrimSpace(os.Getenv("H2MP_CONTEXT"))
	}
	if name == "" {
		name = cf.CurrentContext
	}
	if name == "" {
		name = "default"
	}
	if !validContextName(name) {
		return rc, usageErr("invalid context name %q", name)
	}
	rc.name = name
	entry, ok := cf.Contexts[name]
	if !ok {
		return rc, configErr("context %q is not configured; run 'h2mp auth login --url <url> --context %s'", name, name)
	}
	if strings.TrimSpace(entry.URL) == "" {
		return rc, configErr("context %q has no URL", name)
	}
	rc.entry = entry
	sessionPath := entry.SessionFile
	if sessionPath == "" {
		sessionPath = defaultSessionPath(configFile, name)
	}
	rc.sessionPath = sessionPath
	if sf, loadErr := loadSession(sessionPath); loadErr == nil && sf.SessionToken != "" {
		rc.session = &sf
	}
	return rc, nil
}

func newAPIClient(rc resolvedContext, noAuth bool) (*apiClient, error) {
	base, err := validateBaseURL(rc.entry.URL)
	if err != nil {
		return nil, configErr("%v", err)
	}
	tlsCfg, err := httpTLSConfig(rc.entry.CAFile)
	if err != nil {
		return nil, configErr("%v", err)
	}
	transport := &http.Transport{
		TLSClientConfig:       tlsCfg,
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	client := &apiClient{
		base:        base,
		httpClient:  &http.Client{Transport: transport, Timeout: 60 * time.Second},
		tenantSlug:  rc.entry.TenantSlug,
		sessionPath: rc.sessionPath,
	}
	if noAuth {
		return client, nil
	}
	// Bearer API key resolution order: context token_env, context token_file,
	// H2MP_TOKEN / H2MP_API_KEY, session file.
	envName := rc.entry.TokenEnv
	if envName == "" {
		envName = "H2MP_TOKEN"
	}
	token := strings.TrimSpace(os.Getenv(envName))
	if token == "" && strings.TrimSpace(os.Getenv("H2MP_API_KEY")) != "" {
		token = strings.TrimSpace(os.Getenv("H2MP_API_KEY"))
	}
	if token == "" && strings.TrimSpace(rc.entry.TokenFile) != "" {
		path := rc.entry.TokenFile
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 && os.PathSeparator != '\\' {
			return nil, configErr("token file %s must have mode 0600", path)
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, configErr("read token file: %v", readErr)
		}
		token = strings.TrimSpace(string(raw))
	}
	if token != "" {
		client.token = token
		return client, nil
	}
	if rc.session != nil {
		sf := *rc.session
		client.session = &sf
		return client, nil
	}
	return nil, &cliError{message: "not authenticated: run 'h2mp auth login' or set H2MP_TOKEN/H2MP_API_KEY", code: "unauthenticated", status: 401, exit: 3}
}

func (c *apiClient) endpoint(path string, query url.Values) string {
	u := *c.base
	basePath := strings.TrimRight(u.Path, "/")
	u.Path = basePath + path
	u.RawQuery = query.Encode()
	u.RawPath = ""
	return u.String()
}

type apiResponse struct {
	status  int
	headers http.Header
	body    []byte
	cookies []*http.Cookie
}

func (c *apiClient) doRaw(method, path string, query url.Values, body any, headers map[string]string, useAuth bool) (*apiResponse, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, &cliError{message: fmt.Sprintf("encode request: %v", err), exit: 1}
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.endpoint(path, query), reader)
	if err != nil {
		return nil, &cliError{message: fmt.Sprintf("build request: %v", err), exit: 1}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "h2mp-cli")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if useAuth {
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		} else if c.session != nil {
			req.Header.Set("Cookie", "h2mp_session="+c.session.SessionToken+"; h2mp_csrf="+c.session.CSRFToken)
			if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
				req.Header.Set("X-CSRF-Token", c.session.CSRFToken)
				req.Header.Set("Origin", c.base.Scheme+"://"+c.base.Host)
			}
		}
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &cliError{message: fmt.Sprintf("request failed: %v", err), exit: 1}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, &cliError{message: fmt.Sprintf("read response: %v", err), exit: 1}
	}
	out := &apiResponse{status: resp.StatusCode, headers: resp.Header, body: raw, cookies: resp.Cookies()}
	if resp.StatusCode >= 400 {
		return out, parseAPIError(resp.StatusCode, raw)
	}
	return out, nil
}

func parseAPIError(status int, raw []byte) error {
	var problem struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Code   string `json:"code"`
		Errors []struct {
			Path    string `json:"path"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &problem)
	code := problem.Code
	if code == "" {
		code = "api_error"
	}
	msg := problem.Detail
	if msg == "" {
		msg = problem.Title
	}
	if msg == "" {
		msg = fmt.Sprintf("API returned HTTP %d", status)
	}
	if len(problem.Errors) > 0 {
		parts := make([]string, 0, len(problem.Errors))
		for _, e := range problem.Errors {
			if e.Path != "" {
				parts = append(parts, e.Path+": "+e.Message)
			} else {
				parts = append(parts, e.Message)
			}
		}
		msg += " (" + strings.Join(parts, "; ") + ")"
	}
	return &cliError{message: msg, code: code, status: status, exit: exitCodeForStatus(status, code)}
}

func (c *apiClient) request(method, path string, query url.Values, body any, headers map[string]string) (*apiResponse, error) {
	return c.doRaw(method, path, query, body, headers, true)
}

func versionHeader(version uint64) map[string]string {
	return map[string]string{"If-Match": fmt.Sprintf(`"%d"`, version)}
}

func cookieValue(cookies []*http.Cookie, name string) string {
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func isProblemCode(err error, code string) bool {
	var ce *cliError
	return errors.As(err, &ce) && ce.code == code
}
