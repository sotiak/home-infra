package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestDHCPList(t *testing.T) {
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
		fmt.Fprint(w, `[{".name":"cfg03fe63",".type":"host",".index":2,"mac":"AA:BB:CC:DD:EE:FF",".anonymous":true,"ip":"192.168.10.15"}]`)
	})
	c, _ := testClient(t, handler)
	entries, err := dhcpList(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "cfg03fe63" || entries[0].Mac != "AA:BB:CC:DD:EE:FF" || !entries[0].Anonymous {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestDHCPAdd(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		requireLuci(t, r)
		req := decodeRPC(t, r)
		switch {
		case strings.HasSuffix(r.URL.Path, "/adm/network/dhcp_assign_add/control"):
			if req.Method != "add" || req.Config != "vext_wdhcps" || req.Section != "host" {
				t.Errorf("rpc = %+v", req)
			}
			var params struct {
				Mac string `json:"mac"`
				IP  string `json:"ip"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				t.Errorf("params: %v", err)
			}
			if params.Mac != "AA:BB:CC:DD:EE:FF" || params.IP != "192.168.10.50" {
				t.Errorf("params = %+v", params)
			}
			fmt.Fprint(w, `"vext_wdhcps"`)
		case strings.HasSuffix(r.URL.Path, "/adm/network/dhcp_assign/control"):
			fmt.Fprint(w, `[{".name":"cfg06fe63",".type":"host",".index":5,"mac":"AA:BB:CC:DD:EE:FF",".anonymous":true,"ip":"192.168.10.50"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	c, _ := testClient(t, handler)
	result, err := dhcpAdd(context.Background(), c, "aa:bb:cc:dd:ee:ff", "192.168.10.50")
	if err != nil {
		t.Fatal(err)
	}
	if result.Response != "vext_wdhcps" || result.Entry == nil || result.Entry.IP != "192.168.10.50" {
		t.Fatalf("result = %+v", result)
	}
}

func TestDHCPAddValidation(t *testing.T) {
	c := newClient("127.0.0.1:1", "admin", "secret")
	_, err := dhcpAdd(context.Background(), c, "zz:bb:cc:dd:ee:ff", "192.168.10.50")
	if err == nil || err.Error() != "invalid MAC address: ZZ:BB:CC:DD:EE:FF" {
		t.Fatalf("mac err = %v", err)
	}
	if exitCode(err) != 2 {
		t.Fatalf("mac exit code = %d", exitCode(err))
	}
	_, err = dhcpAdd(context.Background(), c, "AA:BB:CC:DD:EE:FF", "999.1.1.1")
	if err == nil || err.Error() != "invalid IPv4 address: 999.1.1.1" {
		t.Fatalf("ip err = %v", err)
	}
}

func TestDHCPDel(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		requireLuci(t, r)
		req := decodeRPC(t, r)
		if req.Method == "del" {
			if req.Config != "vext_wdhcps" || req.Section != "cfg03fe63" || req.Apply != 1 || req.Option != "" || string(req.Params) != `""` {
				t.Errorf("del rpc = %+v params=%s", req, req.Params)
			}
			fmt.Fprint(w, `"vext_wdhcps"`)
			return
		}
		fmt.Fprint(w, `[{".name":"cfg03fe63",".type":"host",".index":2,"mac":"AA:BB:CC:DD:EE:FF",".anonymous":true,"ip":"192.168.10.15"}]`)
	})
	c, _ := testClient(t, handler)
	result, err := dhcpDel(context.Background(), c, "aa:bb:cc:dd:ee:ff")
	if err != nil {
		t.Fatal(err)
	}
	if result.Response != "vext_wdhcps" || result.Deleted.Name != "cfg03fe63" {
		t.Fatalf("result = %+v", result)
	}
}

func TestDHCPDelNotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/gui" {
			loginHandler(t, testCookie, testStok).ServeHTTP(w, r)
			return
		}
		req := decodeRPC(t, r)
		if req.Method == "del" {
			t.Error("del must not be called")
		}
		fmt.Fprint(w, `[]`)
	})
	c, _ := testClient(t, handler)
	_, err := dhcpDel(context.Background(), c, "aa:bb:cc:dd:ee:ff")
	if err == nil || err.Error() != "DHCP reservation not found: AA:BB:CC:DD:EE:FF" {
		t.Fatalf("err = %v", err)
	}
}
