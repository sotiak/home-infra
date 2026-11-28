package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
)

func TestWebRebootDryRun(t *testing.T) {
	var rebootHit bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		rebootHit = true
	})
	c, _ := testClient(t, handler)
	url, err := webReboot(context.Background(), c, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(url, ";stok=<stok>/adm/system/reboot/control?reboot") {
		t.Fatalf("url = %q", url)
	}
	if strings.Contains(url, testStok) {
		t.Fatalf("dry-run exposed the session token: %q", url)
	}
	if rebootHit {
		t.Fatal("dry-run sent the reboot request")
	}
}

func TestWebRebootYes(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/adm/system/reboot/control") {
			t.Errorf("path = %q", r.URL.Path)
		}
		if _, ok := r.URL.Query()["reboot"]; !ok {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("Cookie"); got != "sysauth="+testCookie {
			t.Errorf("cookie = %q", got)
		}
		fmt.Fprint(w, "rebooting")
	})
	c, _ := testClient(t, handler)
	out, err := webReboot(context.Background(), c, false)
	if err != nil {
		t.Fatal(err)
	}
	if out != "HTTP 200" {
		t.Fatalf("out = %q", out)
	}
}

func TestWebRebootRedirectNotFollowed(t *testing.T) {
	var followed bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/somewhere" {
			followed = true
			return
		}
		http.Redirect(w, r, "/somewhere", http.StatusFound)
	})
	c, _ := testClient(t, handler)
	_, err := webReboot(context.Background(), c, false)
	if err == nil || !strings.Contains(err.Error(), "may have been sent") {
		t.Fatalf("err = %v", err)
	}
	if followed {
		t.Fatal("redirect was followed")
	}
	if exitCode(err) != 1 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestWebRebootDisconnect(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("hijacking is not supported")
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		conn.Close()
	})
	c, _ := testClient(t, handler)
	_, err := webReboot(context.Background(), c, false)
	var ce connectionError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "may have been sent") {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 1 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestCommandGuards(t *testing.T) {
	c := newClient("127.0.0.1:1", "admin", "secret")
	tests := []struct {
		name string
		run  func(context.Context, *client) error
		want string
	}{
		{
			name: "exec",
			run:  ExecCmd{ReqID: "REBOOT_EXE"}.Run,
			want: "exec needs --yes",
		},
		{
			name: "reboot",
			run:  RebootCmd{}.Run,
			want: "reboot needs --yes",
		},
		{
			name: "web-reboot",
			run:  WebRebootCmd{}.Run,
			want: "web-reboot needs --yes or --dry-run",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.run(context.Background(), c)
			if err == nil || err.Error() != test.want {
				t.Fatalf("err = %v", err)
			}
			if exitCode(err) != 2 {
				t.Fatalf("exit code = %d", exitCode(err))
			}
		})
	}
}

func parseCLI(t *testing.T, args ...string) (CLI, error) {
	t.Helper()
	var cli CLI
	parser, err := kong.New(
		&cli,
		kong.BindTo(context.Background(), (*context.Context)(nil)),
		kong.Bind(newClient("127.0.0.1:1", "admin", "secret")),
	)
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	_, err = parser.Parse(args)
	return cli, err
}

func TestCLIParse(t *testing.T) {
	cli, err := parseCLI(t, "dns", "set", "1.1.1.1", "1.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cli.DNS.Set.Servers) != 2 || cli.DNS.Set.Servers[0] != "1.1.1.1" {
		t.Fatalf("servers = %#v", cli.DNS.Set.Servers)
	}

	cli, err = parseCLI(t, "dns", "nextdns", "f7ac4b")
	if err != nil {
		t.Fatal(err)
	}
	if cli.DNS.NextDNS.ProfileID != "f7ac4b" {
		t.Fatalf("profile = %q", cli.DNS.NextDNS.ProfileID)
	}

	cli, err = parseCLI(t, "dhcp", "add", "AA:BB:CC:DD:EE:FF", "192.168.10.50")
	if err != nil {
		t.Fatal(err)
	}
	if cli.DHCP.Add.MAC != "AA:BB:CC:DD:EE:FF" || cli.DHCP.Add.IP != "192.168.10.50" {
		t.Fatalf("add = %+v", cli.DHCP.Add)
	}

	cli, err = parseCLI(t, "web-reboot", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !cli.WebReboot.DryRun {
		t.Fatal("dry-run not set")
	}

	cli, err = parseCLI(t, "exec", "REBOOT_EXE", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if cli.Exec.ReqID != "REBOOT_EXE" || !cli.Exec.Yes {
		t.Fatalf("exec = %+v", cli.Exec)
	}
}

func TestCLIParseErrors(t *testing.T) {
	for _, args := range [][]string{
		{"dns", "set"},
		{"bogus"},
		{"get"},
	} {
		if _, err := parseCLI(t, args...); err == nil {
			t.Fatalf("args %v: expected error", args)
		}
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{runtimeError{"x"}, 2},
		{httpError{status: 500, body: "x"}, 1},
		{connectionError{errors.New("x")}, 1},
		{context.Canceled, 130},
		{fmt.Errorf("wrapped: %w", context.Canceled), 130},
	}
	for _, test := range tests {
		if got := exitCode(test.err); got != test.want {
			t.Errorf("exitCode(%v) = %d, want %d", test.err, got, test.want)
		}
	}
}

func TestWriteJSON(t *testing.T) {
	var buf bytes.Buffer
	value := struct {
		A *string `json:"a"`
		B string  `json:"b"`
	}{B: "<&>"}
	if err := writeJSON(&buf, value); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a\": null,\n  \"b\": \"<&>\"\n}\n"
	if buf.String() != want {
		t.Fatalf("got %q, want %q", buf.String(), want)
	}
}

func TestLoadPassword(t *testing.T) {
	t.Setenv("ATERM_PASSWORD", "env-pass")
	t.Setenv("ATERM_PASSWORD_FILE", "")
	if got, err := loadPassword(); err != nil || got != "env-pass" {
		t.Fatalf("env password = %q, err = %v", got, err)
	}

	path := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(path, []byte("file-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ATERM_PASSWORD_FILE", path)
	if got, err := loadPassword(); err != nil || got != "file-pass" {
		t.Fatalf("file password = %q, err = %v", got, err)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("ATERM_PASSWORD_FILE", missing)
	got, err := loadPassword()
	if got != "" || err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("missing file must not fall back: %q, err = %v", got, err)
	}
}

func TestGetenv(t *testing.T) {
	const key = "ATERM_TEST_ENV"
	t.Setenv(key, "value")
	if got := getenv(key, "fallback"); got != "value" {
		t.Fatalf("got %q", got)
	}
	t.Setenv(key, "")
	if got := getenv(key, "fallback"); got != "" {
		t.Fatalf("got %q", got)
	}
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	if got := getenv(key, "fallback"); got != "fallback" {
		t.Fatalf("got %q", got)
	}
}
