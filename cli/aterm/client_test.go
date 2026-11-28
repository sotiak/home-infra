package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	testCookie = "abc123"
	testStok   = "deadbeef"
)

func testClient(t *testing.T, handler http.Handler) (*client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return newClient(strings.TrimPrefix(srv.URL, "http://"), "admin", "secret"), srv
}

func closedHost(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	host := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()
	return host
}

func loginHandler(t *testing.T, cookie, stok string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("login method = %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("login form: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.FormValue("luci_username") != "admin" || r.FormValue("luci_password") != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sysauth", Value: cookie})
		w.Header().Set("Location", "../cgi-bin/gui/;stok="+stok)
		w.WriteHeader(http.StatusFound)
	}
}

func requireLuci(t *testing.T, r *http.Request) {
	t.Helper()
	if got := r.Header.Get("Cookie"); got != "sysauth="+testCookie {
		t.Errorf("cookie = %q", got)
	}
	if !strings.Contains(r.URL.Path, ";stok="+testStok) {
		t.Errorf("path = %q", r.URL.Path)
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content-type = %q", got)
	}
}

func decodeRPC(t *testing.T, r *http.Request) rpcRequest {
	t.Helper()
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		t.Errorf("decode rpc: %v", err)
	}
	return req
}

func TestWebLogin(t *testing.T) {
	c, _ := testClient(t, loginHandler(t, testCookie, testStok))
	cookie, stok, err := c.webLogin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "sysauth="+testCookie || stok != testStok {
		t.Fatalf("cookie = %q, stok = %q", cookie, stok)
	}
}

func TestWebLoginFailure(t *testing.T) {
	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	_, _, err := c.webLogin(context.Background())
	if err == nil || err.Error() != "login failed (HTTP 401)" {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestMissingPasswordFileError(t *testing.T) {
	c := newClient("127.0.0.1:1", "admin", "")
	c.passwordErr = errors.New("read ATERM_PASSWORD_FILE: open /run/secrets/aterm-password: no such file or directory")
	_, err := c.post(context.Background(), "getparamcmd", "PRODUCT_NAME_GET", true)
	if err == nil || !strings.Contains(err.Error(), "/run/secrets/aterm-password") {
		t.Fatalf("err = %v", err)
	}
}

func TestWebLoginMissingPassword(t *testing.T) {
	c := newClient("127.0.0.1:1", "admin", "")
	_, _, err := c.webLogin(context.Background())
	if err == nil || err.Error() != "ATERM_PASSWORD is not set" {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestPost(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aterm_httpif.cgi/getparamcmd" {
			t.Errorf("path = %q", r.URL.Path)
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "admin" || password != "secret" {
			t.Errorf("basic auth = %q/%q/%v", user, password, ok)
		}
		if got := r.Header.Get("Accept-Language"); got != "ja" {
			t.Errorf("accept-language = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("content-type = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
		}
		if got := r.FormValue("REQ_ID"); got != "PRODUCT_NAME_GET" {
			t.Errorf("REQ_ID = %q", got)
		}
		fmt.Fprint(w, "PRODUCT_NAME=WX11000T12\r\n")
	})
	c, _ := testClient(t, handler)
	out, err := c.post(context.Background(), "getparamcmd", "PRODUCT_NAME_GET", true)
	if err != nil {
		t.Fatal(err)
	}
	if out != "PRODUCT_NAME=WX11000T12\r\n" {
		t.Fatalf("out = %q", out)
	}
}

func TestPostNoAuth(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("authorization = %q", got)
		}
		fmt.Fprint(w, "SYSTEM_MODE=5\r\n")
	})
	c, _ := testClient(t, handler)
	out, err := c.post(context.Background(), "getparamcmd_no_auth", "SYS_MODE_GET", false)
	if err != nil {
		t.Fatal(err)
	}
	if out != "SYSTEM_MODE=5\r\n" {
		t.Fatalf("out = %q", out)
	}
}

func TestPostHTTPError(t *testing.T) {
	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	_, err := c.post(context.Background(), "getparamcmd", "PRODUCT_NAME_GET", true)
	var he httpError
	if !errors.As(err, &he) || he.status != 500 || !strings.Contains(he.body, "boom") {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 1 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestPostConnectionError(t *testing.T) {
	c := newClient(closedHost(t), "admin", "secret")
	_, err := c.post(context.Background(), "getparamcmd_no_auth", "SYS_MODE_GET", false)
	var ce connectionError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 1 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestPostTimeout(t *testing.T) {
	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := c.post(ctx, "getparamcmd_no_auth", "SYS_MODE_GET", false)
	if err == nil {
		t.Fatal("expected timeout")
	}
	if exitCode(err) != 1 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestCrossHostRedirectRejected(t *testing.T) {
	var followed bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed = true
	}))
	defer other.Close()

	c, _ := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/target", http.StatusFound)
	}))
	_, err := c.post(context.Background(), "getparamcmd_no_auth", "SYS_MODE_GET", false)
	if err == nil || !strings.Contains(err.Error(), "refusing cross-host redirect") {
		t.Fatalf("err = %v", err)
	}
	if followed {
		t.Fatal("cross-host redirect was followed")
	}
	if exitCode(err) != 2 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestErrorRedaction(t *testing.T) {
	ce := connectionError{errors.New("GET http://x/cgi-bin/gui/;stok=deadbeef/adm")}
	if strings.Contains(ce.Error(), "deadbeef") {
		t.Fatalf("connection error leaked the token: %v", ce)
	}
	if !strings.Contains(ce.Error(), ";stok=<stok>") {
		t.Fatalf("connection error = %v", ce)
	}
	he := httpError{status: 500, body: "http://x/cgi-bin/gui/;stok=deadbeef/adm Cookie: sysauth=abc123"}
	if strings.Contains(he.Error(), "deadbeef") || strings.Contains(he.Error(), "abc123") {
		t.Fatalf("http error leaked a token: %v", he)
	}
}

func TestLuciPost(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		requireLuci(t, r)
		req := decodeRPC(t, r)
		if req.Method != "get_s" || req.Config != "vext_wdhcps" || req.Section != "host" || string(req.Params) != "{}" {
			t.Errorf("rpc = %+v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{".name":"cfg03fe63",".type":"host",".index":2,"mac":"AA:BB:CC:DD:EE:FF",".anonymous":true,"ip":"192.168.10.15"}]`)
	})
	c, _ := testClient(t, handler)
	entries, err := luciPost[[]dhcpEntry](context.Background(), c, "/adm/network/dhcp_assign/control", rpcRequest{
		Method:  "get_s",
		Config:  "vext_wdhcps",
		Section: "host",
		Params:  rawJSON(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "cfg03fe63" || entries[0].IP != "192.168.10.15" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestLuciPostInvalidJSON(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		fmt.Fprint(w, "not json")
	})
	c, _ := testClient(t, handler)
	_, err := luciPost[string](context.Background(), c, "/adm/network/dhcp_assign/control", rpcRequest{
		Method: "get_s",
		Config: "vext_wdhcps",
		Params: rawJSON(`{}`),
	})
	if err == nil || err.Error() != "unexpected response from router" {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestParseKV(t *testing.T) {
	got := parseKV("A=1\r\nB=\r\nC\r\nD=2=3\r\n")
	want := map[string]string{"A": "1", "B": "", "D": "2=3"}
	if len(got) != len(want) {
		t.Fatalf("got = %#v", got)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
}

const deviceSample = `ENTRY002_MAC=BB:BB:BB:BB:BB:BB
ENTRY002_CONNECTED_BSSID=CC:CC:CC:CC:CC:CC
ENTRY002_RSSI=-40
ENTRY002_DEVICE_NAME=
ENTRY002_IP_ADDR=192.168.10.2
ENTRY002_CONNECTED_TIME=123
ENTRY002_PHYMODE=11AXA_HE80
ENTRY001_MAC=AA:AA:AA:AA:AA:AA
ENTRY001_CONNECTED_BSSID=DD:DD:DD:DD:DD:DD
ENTRY001_RSSI=-50
ENTRY001_DEVICE_NAME=phone
ENTRY001_IP_ADDR=192.168.10.1
ENTRY001_CONNECTED_TIME=456
ENTRY001_PHYMODE=11NG_HT20
D_NUM=2
`

func TestParseDevices(t *testing.T) {
	devices, err := parseDevices(deviceSample)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 {
		t.Fatalf("len = %d", len(devices))
	}
	if devices[0].Mac != "AA:AA:AA:AA:AA:AA" || devices[0].DeviceName != "phone" {
		t.Fatalf("first = %+v", devices[0])
	}
	if devices[0].RSSI == nil || *devices[0].RSSI != -50 {
		t.Fatalf("rssi = %v", devices[0].RSSI)
	}
	if devices[0].ConnectedTime == nil || *devices[0].ConnectedTime != 456 {
		t.Fatalf("connected time = %v", devices[0].ConnectedTime)
	}
	if devices[1].Mac != "BB:BB:BB:BB:BB:BB" || devices[1].DeviceName != "" {
		t.Fatalf("second = %+v", devices[1])
	}
}

func TestParseDevicesInvalidRSSI(t *testing.T) {
	_, err := parseDevices("ENTRY001_RSSI=bad\n")
	if err == nil || err.Error() != "invalid RSSI: bad" {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("exit code = %d", exitCode(err))
	}
}

func TestSysModeName(t *testing.T) {
	if got := sysModeName(5); got == nil || *got != "MAP-E" {
		t.Fatalf("MAP-E = %v", got)
	}
	if got := sysModeName(99); got != nil {
		t.Fatalf("unknown = %v", got)
	}
}

func TestStatusAndDevices(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("status must not use basic auth")
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
			return
		}
		switch r.FormValue("REQ_ID") {
		case "PRODUCT_NAME_GET":
			fmt.Fprint(w, "PRODUCT_NAME=WX11000T12\r\n")
		case "SYS_MODE_GET":
			fmt.Fprint(w, "SYSTEM_MODE=5\r\n")
		case "DEV_INFO_GET":
			fmt.Fprint(w, deviceSample)
		case "ACCESS_TIMER_URL_GET":
			fmt.Fprint(w, "ACCESS_TIMER_URL=/cgi-bin/gui/adm/safety\r\n")
		case "AIM_KEY_GET":
			fmt.Fprint(w, "AIM_KEY=NG\r\n")
		default:
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})
	c, _ := testClient(t, handler)

	result, err := status(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if result.Product == nil || *result.Product != "WX11000T12" {
		t.Fatalf("product = %v", result.Product)
	}
	if result.SysMode != 5 || result.SysModeName == nil || *result.SysModeName != "MAP-E" {
		t.Fatalf("mode = %+v", result)
	}
	if result.AccessTimerURL == nil || *result.AccessTimerURL != "/cgi-bin/gui/adm/safety" {
		t.Fatalf("access = %v", result.AccessTimerURL)
	}
	if result.AimKey == nil || *result.AimKey != "NG" {
		t.Fatalf("aim = %v", result.AimKey)
	}
	if result.DeviceCount != 2 || result.Host != c.host {
		t.Fatalf("result = %+v", result)
	}

	devices, err := listDevices(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if devices.Count != 2 || len(devices.Devices) != 2 {
		t.Fatalf("devices = %+v", devices)
	}
}

func TestSupport(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aterm_httpif.cgi/negotiate" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
		}
		if got := r.FormValue("REQ_ID"); got != "SUPPORT_IF_GET" {
			t.Errorf("REQ_ID = %q", got)
		}
		fmt.Fprint(w, "GET_INTERFACE_NO_AUTH=http://aterm.me/aterm_httpif.cgi/getparamcmd_no_auth\r\nSUPPORT_REQ=A,B\r\n")
	})
	c, _ := testClient(t, handler)
	got, err := support(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if got["SUPPORT_REQ"] != "A,B" || !strings.HasPrefix(got["GET_INTERFACE_NO_AUTH"], "http://aterm.me/") {
		t.Fatalf("got = %#v", got)
	}
}

func TestGetAndExecParam(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "admin" || password != "secret" {
			t.Errorf("basic auth = %q/%q/%v", user, password, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
		}
		switch r.URL.Path {
		case "/aterm_httpif.cgi/getparamcmd":
			fmt.Fprint(w, "ERR_CODE=BODY_ERR\r\n")
		case "/aterm_httpif.cgi/execparamcmd":
			fmt.Fprint(w, "OK\r\n")
		default:
			http.NotFound(w, r)
		}
	})
	c, _ := testClient(t, handler)
	out, err := getParam(context.Background(), c, "PRODUCT_NAME_GET")
	if err != nil || out != "ERR_CODE=BODY_ERR\r\n" {
		t.Fatalf("get: %q, %v", out, err)
	}
	out, err = execParam(context.Background(), c, "REBOOT_EXE")
	if err != nil || out != "OK\r\n" {
		t.Fatalf("exec: %q, %v", out, err)
	}
}
