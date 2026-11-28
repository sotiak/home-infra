package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type dnsTestState struct {
	server   []string
	noresolv string
}

func dnsTestHandler(t *testing.T, state *dnsTestState) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		requireLuci(t, r)
		req := decodeRPC(t, r)
		if !strings.HasSuffix(r.URL.Path, dnsControlPath) {
			http.NotFound(w, r)
			return
		}
		switch req.Method {
		case "get_s":
			if req.Config != "dhcp" || req.Section != "dnsmasq" || string(req.Params) != "{}" {
				t.Errorf("get_s rpc = %+v", req)
			}
			entry := map[string]any{
				".name":      "cfg01411c",
				".type":      "dnsmasq",
				"resolvfile": "/tmp/resolv.conf.auto",
			}
			if state.server != nil {
				entry["server"] = state.server
			}
			if state.noresolv != "" {
				entry["noresolv"] = state.noresolv
			}
			if err := json.NewEncoder(w).Encode([]map[string]any{entry}); err != nil {
				t.Errorf("encode: %v", err)
			}
		case "set":
			if req.Config != "dhcp" || req.Section != "cfg01411c" {
				t.Errorf("set rpc = %+v", req)
			}
			var params struct {
				Server   []string `json:"server"`
				NoResolv string   `json:"noresolv"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				t.Errorf("params: %v", err)
			}
			if params.Server != nil {
				state.server = params.Server
			}
			if params.NoResolv != "" {
				state.noresolv = params.NoResolv
			}
			fmt.Fprint(w, `"dhcp"`)
		case "del":
			if req.Config != "dhcp" || req.Section != "cfg01411c" || req.Option != "server" || req.Apply != 1 || string(req.Params) != `""` {
				t.Errorf("del rpc = %+v", req)
			}
			state.server = nil
			fmt.Fprint(w, `"dhcp"`)
		default:
			t.Errorf("unexpected method %q", req.Method)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})
}

func TestDNSShow(t *testing.T) {
	state := &dnsTestState{
		server:   []string{"2a07:a8c0::f7:ac4b", "2a07:a8c1::f7:ac4b"},
		noresolv: "1",
	}
	c, _ := testClient(t, dnsTestHandler(t, state))
	show, err := dnsShowValues(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if string(show.Server) != `["2a07:a8c0::f7:ac4b","2a07:a8c1::f7:ac4b"]` {
		t.Fatalf("server = %s", show.Server)
	}
	if string(show.NoResolv) != `"1"` || string(show.Resolvfile) != `"/tmp/resolv.conf.auto"` {
		t.Fatalf("show = %+v", show)
	}
}

func TestDNSSet(t *testing.T) {
	state := &dnsTestState{noresolv: "1"}
	c, _ := testClient(t, dnsTestHandler(t, state))
	result, err := dnsSet(context.Background(), c, []string{"1.1.1.1", "1.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Response != "dhcp" {
		t.Fatalf("response = %q", result.Response)
	}
	if string(result.DNS.Server) != `["1.1.1.1","1.0.0.1"]` {
		t.Fatalf("dns = %s", result.DNS.Server)
	}
	if len(state.server) != 2 || state.server[0] != "1.1.1.1" {
		t.Fatalf("state = %+v", state)
	}
}

func TestNextDNSSet(t *testing.T) {
	state := &dnsTestState{noresolv: "1"}
	c, _ := testClient(t, dnsTestHandler(t, state))
	result, err := nextdnsSet(context.Background(), c, "f7ac4b")
	if err != nil {
		t.Fatal(err)
	}
	want := `["2a07:a8c0::f7:ac4b","2a07:a8c1::f7:ac4b"]`
	if string(result.DNS.Server) != want {
		t.Fatalf("dns = %s", result.DNS.Server)
	}
	if len(state.server) != 2 || state.server[1] != "2a07:a8c1::f7:ac4b" {
		t.Fatalf("state = %+v", state)
	}
}

func TestDNSUnset(t *testing.T) {
	state := &dnsTestState{
		server:   []string{"2a07:a8c0::f7:ac4b", "2a07:a8c1::f7:ac4b"},
		noresolv: "1",
	}
	c, _ := testClient(t, dnsTestHandler(t, state))
	result, err := dnsUnset(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != "dhcp" || result.Response != "dhcp" {
		t.Fatalf("result = %+v", result)
	}
	if state.server != nil || state.noresolv != "0" {
		t.Fatalf("state = %+v", state)
	}
}

func TestDNSValidation(t *testing.T) {
	c := newClient("127.0.0.1:1", "admin", "secret")
	_, err := dnsSet(context.Background(), c, []string{"not-an-ip"})
	if err == nil || err.Error() != "invalid IP address: not-an-ip" {
		t.Fatalf("ip err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("ip exit code = %d", exitCode(err))
	}
	_, err = nextdnsSet(context.Background(), c, "bad")
	if err == nil || err.Error() != "invalid NextDNS profile ID: bad" {
		t.Fatalf("id err = %v", err)
	}
}

func TestDNSMasqNotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		requireLuci(t, r)
		fmt.Fprint(w, `[{".name":"x",".type":"other"}]`)
	})
	c, _ := testClient(t, handler)
	_, err := dnsShowValues(context.Background(), c)
	if err == nil || err.Error() != "dnsmasq section not found" {
		t.Fatalf("err = %v", err)
	}
}
