package main

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"strings"
)

var macPattern = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

type dhcpEntry struct {
	Name      string `json:".name"`
	Type      string `json:".type"`
	Index     int    `json:".index"`
	Mac       string `json:"mac"`
	Anonymous bool   `json:".anonymous"`
	IP        string `json:"ip"`
}

type dhcpAddResult struct {
	Response string     `json:"response"`
	Entry    *dhcpEntry `json:"entry"`
}

type dhcpDelResult struct {
	Response string    `json:"response"`
	Deleted  dhcpEntry `json:"deleted"`
}

func dhcpList(ctx context.Context, c *client) ([]dhcpEntry, error) {
	return luciPost[[]dhcpEntry](ctx, c, "/adm/network/dhcp_assign/control", rpcRequest{
		Method:  "get_s",
		Config:  "vext_wdhcps",
		Section: "host",
		Params:  rawJSON(`{}`),
	})
}

func dhcpAdd(ctx context.Context, c *client, mac, ip string) (dhcpAddResult, error) {
	mac = strings.ToUpper(mac)
	if !macPattern.MatchString(mac) {
		return dhcpAddResult{}, runtimeError{"invalid MAC address: " + mac}
	}
	if net.ParseIP(ip).To4() == nil {
		return dhcpAddResult{}, runtimeError{"invalid IPv4 address: " + ip}
	}

	params, err := json.Marshal(struct {
		Mac string `json:"mac"`
		IP  string `json:"ip"`
	}{Mac: mac, IP: ip})
	if err != nil {
		return dhcpAddResult{}, err
	}

	response, err := luciPost[string](ctx, c, "/adm/network/dhcp_assign_add/control", rpcRequest{
		Method:  "add",
		Config:  "vext_wdhcps",
		Section: "host",
		Params:  params,
	})
	if err != nil {
		return dhcpAddResult{}, err
	}

	entries, err := dhcpList(ctx, c)
	if err != nil {
		return dhcpAddResult{}, err
	}
	var entry *dhcpEntry
	for i := range entries {
		if strings.EqualFold(entries[i].Mac, mac) {
			entry = &entries[i]
			break
		}
	}
	return dhcpAddResult{Response: response, Entry: entry}, nil
}

func dhcpDel(ctx context.Context, c *client, mac string) (dhcpDelResult, error) {
	mac = strings.ToUpper(mac)
	entries, err := dhcpList(ctx, c)
	if err != nil {
		return dhcpDelResult{}, err
	}
	var entry *dhcpEntry
	for i := range entries {
		if strings.EqualFold(entries[i].Mac, mac) {
			entry = &entries[i]
			break
		}
	}
	if entry == nil {
		return dhcpDelResult{}, runtimeError{"DHCP reservation not found: " + mac}
	}

	response, err := luciPost[string](ctx, c, "/adm/network/dhcp_assign/control", rpcRequest{
		Method:  "del",
		Config:  "vext_wdhcps",
		Section: entry.Name,
		Apply:   1,
		Params:  rawJSON(`""`),
	})
	if err != nil {
		return dhcpDelResult{}, err
	}
	return dhcpDelResult{Response: response, Deleted: *entry}, nil
}
