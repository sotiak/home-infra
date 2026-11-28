package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	apiPrefix      = "/aterm_httpif.cgi/"
	loginPath      = "/cgi-bin/gui"
	dnsControlPath = "/adm/network/lanv6_main/control"
	requestTimeout = 6 * time.Second
	luciTimeout    = 10 * time.Second
)

var (
	stokPattern    = regexp.MustCompile(`;stok=([0-9a-f]+)`)
	sysauthPattern = regexp.MustCompile(`sysauth=[0-9a-f]+`)
	errCrossHost   = errors.New("refusing cross-host redirect")
)

type runtimeError struct{ msg string }

func (e runtimeError) Error() string { return e.msg }

type httpError struct {
	status int
	body   string
}

func (e httpError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.status, redactToken(e.body))
}

type connectionError struct{ err error }

func (e connectionError) Error() string { return "connection error: " + redactToken(e.err.Error()) }

func redactToken(text string) string {
	text = stokPattern.ReplaceAllString(text, ";stok=<stok>")
	return sysauthPattern.ReplaceAllString(text, "sysauth=<cookie>")
}

func (e connectionError) Unwrap() error { return e.err }

type client struct {
	host        string
	user        string
	password    string
	passwordErr error
	baseURL     string
	http        *http.Client
	noRedirect  *http.Client
}

func (c *client) requirePassword() error {
	if c.password != "" {
		return nil
	}
	if c.passwordErr != nil {
		return runtimeError{c.passwordErr.Error()}
	}
	return runtimeError{"ATERM_PASSWORD is not set"}
}

func newClient(host, user, password string) *client {
	return &client{
		host:     host,
		user:     user,
		password: password,
		baseURL:  "http://" + strings.TrimRight(host, "/"),
		http: &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				return fmt.Errorf("%w: %s", errCrossHost, req.URL.Host)
			}
			return nil
		}},
		noRedirect: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (c *client) request(ctx context.Context, hc *http.Client, method, target string, body io.Reader, timeout time.Duration, setHeaders func(*http.Request)) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, nil, err
	}
	if setHeaders != nil {
		setHeaders(req)
	}
	resp, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, errCrossHost) {
			return nil, nil, runtimeError{err.Error()}
		}
		return nil, nil, connectionError{err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp, nil, connectionError{err}
	}
	return resp, data, nil
}

func (c *client) post(ctx context.Context, path, reqID string, auth bool) (string, error) {
	if auth {
		if err := c.requirePassword(); err != nil {
			return "", err
		}
	}
	body := url.Values{"REQ_ID": {reqID}}.Encode()
	resp, data, err := c.request(ctx, c.http, http.MethodPost, c.baseURL+apiPrefix+path, strings.NewReader(body), requestTimeout, func(req *http.Request) {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept-Language", "ja")
		if auth {
			req.SetBasicAuth(c.user, c.password)
		}
	})
	if err != nil {
		return "", err
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	if resp.StatusCode >= 400 {
		return "", httpError{resp.StatusCode, text}
	}
	return text, nil
}

func (c *client) webLogin(ctx context.Context) (string, string, error) {
	if err := c.requirePassword(); err != nil {
		return "", "", err
	}
	form := url.Values{
		"luci_username": {c.user},
		"luci_password": {c.password},
	}.Encode()
	resp, _, err := c.request(ctx, c.noRedirect, http.MethodPost, c.baseURL+loginPath, strings.NewReader(form), requestTimeout, func(req *http.Request) {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if err != nil {
		return "", "", err
	}
	var cookie string
	for _, ck := range resp.Cookies() {
		if ck.Name == "sysauth" {
			cookie = ck.Name + "=" + ck.Value
			break
		}
	}
	match := stokPattern.FindStringSubmatch(resp.Header.Get("Location"))
	if cookie == "" || match == nil {
		return "", "", runtimeError{fmt.Sprintf("login failed (HTTP %d)", resp.StatusCode)}
	}
	return cookie, match[1], nil
}

type rpcRequest struct {
	Method  string          `json:"method"`
	Config  string          `json:"config"`
	Section string          `json:"section,omitempty"`
	Option  string          `json:"option,omitempty"`
	Apply   int             `json:"apply,omitempty"`
	Params  json.RawMessage `json:"params"`
}

func rawJSON(value string) json.RawMessage { return json.RawMessage(value) }

func luciPost[T any](ctx context.Context, c *client, path string, req rpcRequest) (T, error) {
	var zero T
	cookie, stok, err := c.webLogin(ctx)
	if err != nil {
		return zero, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return zero, err
	}
	resp, data, err := c.request(ctx, c.http, http.MethodPost, c.baseURL+"/cgi-bin/gui/;stok="+stok+path, bytes.NewReader(payload), luciTimeout, func(req *http.Request) {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", cookie)
	})
	if err != nil {
		return zero, err
	}
	if resp.StatusCode >= 400 {
		return zero, httpError{resp.StatusCode, strings.ToValidUTF8(string(data), "\uFFFD")}
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return zero, runtimeError{"unexpected response from router"}
	}
	return out, nil
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	var re runtimeError
	if errors.As(err, &re) {
		return 2
	}
	return 1
}
