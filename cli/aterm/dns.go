package main

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"strings"
)

var nextdnsIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

type dnsmasqEntry struct {
	Name       string          `json:".name"`
	Type       string          `json:".type"`
	Server     json.RawMessage `json:"server"`
	NoResolv   json.RawMessage `json:"noresolv"`
	Resolvfile json.RawMessage `json:"resolvfile"`
}

type dnsShow struct {
	Server     json.RawMessage `json:"server"`
	NoResolv   json.RawMessage `json:"noresolv"`
	Resolvfile json.RawMessage `json:"resolvfile"`
}

type dnsSetResult struct {
	Response string  `json:"response"`
	DNS      dnsShow `json:"dns"`
}

type dnsUnsetResult struct {
	Deleted  string  `json:"deleted"`
	Response string  `json:"response"`
	DNS      dnsShow `json:"dns"`
}

func findDnsmasqEntry(ctx context.Context, c *client) (dnsmasqEntry, error) {
	entries, err := luciPost[[]dnsmasqEntry](ctx, c, dnsControlPath, rpcRequest{
		Method:  "get_s",
		Config:  "dhcp",
		Section: "dnsmasq",
		Params:  rawJSON(`{}`),
	})
	if err != nil {
		return dnsmasqEntry{}, err
	}
	for _, entry := range entries {
		if entry.Type == "dnsmasq" {
			return entry, nil
		}
	}
	return dnsmasqEntry{}, runtimeError{"dnsmasq section not found"}
}

func dnsShowValues(ctx context.Context, c *client) (dnsShow, error) {
	entry, err := findDnsmasqEntry(ctx, c)
	if err != nil {
		return dnsShow{}, err
	}
	return dnsShow{
		Server:     entry.Server,
		NoResolv:   entry.NoResolv,
		Resolvfile: entry.Resolvfile,
	}, nil
}

func dnsSet(ctx context.Context, c *client, servers []string) (dnsSetResult, error) {
	addresses := make([]string, 0, len(servers))
	for _, server := range servers {
		ip := net.ParseIP(server)
		if ip == nil {
			return dnsSetResult{}, runtimeError{"invalid IP address: " + server}
		}
		addresses = append(addresses, ip.String())
	}

	entry, err := findDnsmasqEntry(ctx, c)
	if err != nil {
		return dnsSetResult{}, err
	}
	params, err := json.Marshal(struct {
		Server   []string `json:"server"`
		NoResolv string   `json:"noresolv"`
	}{Server: addresses, NoResolv: "1"})
	if err != nil {
		return dnsSetResult{}, err
	}
	response, err := luciPost[string](ctx, c, dnsControlPath, rpcRequest{
		Method:  "set",
		Config:  "dhcp",
		Section: entry.Name,
		Params:  params,
	})
	if err != nil {
		return dnsSetResult{}, err
	}
	show, err := dnsShowValues(ctx, c)
	if err != nil {
		return dnsSetResult{}, err
	}
	return dnsSetResult{Response: response, DNS: show}, nil
}

func nextdnsSet(ctx context.Context, c *client, profileID string) (dnsSetResult, error) {
	if !nextdnsIDPattern.MatchString(profileID) {
		return dnsSetResult{}, runtimeError{"invalid NextDNS profile ID: " + profileID}
	}
	suffix := strings.ToLower(profileID[:2] + ":" + profileID[2:])
	return dnsSet(ctx, c, []string{
		"2a07:a8c0::" + suffix,
		"2a07:a8c1::" + suffix,
	})
}

func dnsUnset(ctx context.Context, c *client) (dnsUnsetResult, error) {
	entry, err := findDnsmasqEntry(ctx, c)
	if err != nil {
		return dnsUnsetResult{}, err
	}
	deleted, err := luciPost[string](ctx, c, dnsControlPath, rpcRequest{
		Method:  "del",
		Config:  "dhcp",
		Section: entry.Name,
		Option:  "server",
		Apply:   1,
		Params:  rawJSON(`""`),
	})
	if err != nil {
		return dnsUnsetResult{}, err
	}
	response, err := luciPost[string](ctx, c, dnsControlPath, rpcRequest{
		Method:  "set",
		Config:  "dhcp",
		Section: entry.Name,
		Params:  rawJSON(`{"noresolv":"0"}`),
	})
	if err != nil {
		return dnsUnsetResult{}, err
	}
	show, err := dnsShowValues(ctx, c)
	if err != nil {
		return dnsUnsetResult{}, err
	}
	return dnsUnsetResult{Deleted: deleted, Response: response, DNS: show}, nil
}
