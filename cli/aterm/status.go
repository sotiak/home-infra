package main

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type statusResult struct {
	Host           string  `json:"host"`
	Product        *string `json:"product"`
	SysMode        int     `json:"sys_mode"`
	SysModeName    *string `json:"sys_mode_name"`
	AccessTimerURL *string `json:"access_timer_url"`
	AimKey         *string `json:"aim_key"`
	DeviceCount    int     `json:"device_count"`
}

type device struct {
	Mac            string `json:"mac"`
	ConnectedBSSID string `json:"connected_bssid"`
	RSSI           *int   `json:"rssi,omitempty"`
	DeviceName     string `json:"device_name"`
	IPAddr         string `json:"ip_addr"`
	ConnectedTime  *int   `json:"connected_time,omitempty"`
	PhyMode        string `json:"phymode"`
}

type devicesResult struct {
	Count   int      `json:"count"`
	Devices []device `json:"devices"`
}

func parseKV(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		key, value, ok := strings.Cut(line, "=")
		if ok {
			out[key] = value
		}
	}
	return out
}

func stringPtr(values map[string]string, key string) *string {
	value, ok := values[key]
	if !ok {
		return nil
	}
	return &value
}

func sysModeName(number int) *string {
	var name string
	switch number {
	case 0:
		name = "ブリッジ"
	case 1:
		name = "PPPoEルータ"
	case 2:
		name = "ローカルルータ"
	case 3:
		name = "無線LAN子機"
	case 4:
		name = "無線LAN中継機"
	case 5:
		name = "MAP-E"
	case 6:
		name = "464XLAT"
	case 7:
		name = "DS-Lite"
	case 8:
		name = "固定IP1"
	case 9:
		name = "複数固定IP"
	case 10:
		name = "メッシュ中継機"
	default:
		return nil
	}
	return &name
}

var deviceEntryPattern = regexp.MustCompile(`^ENTRY(\d+)_(.+)$`)

func parseDevices(text string) ([]device, error) {
	entries := map[int]*device{}
	for key, value := range parseKV(text) {
		match := deviceEntryPattern.FindStringSubmatch(key)
		if match == nil {
			continue
		}
		number, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		entry := entries[number]
		if entry == nil {
			entry = &device{}
			entries[number] = entry
		}
		switch strings.ToLower(match[2]) {
		case "mac":
			entry.Mac = value
		case "connected_bssid":
			entry.ConnectedBSSID = value
		case "rssi":
			rssi, err := strconv.Atoi(value)
			if err != nil {
				return nil, runtimeError{fmt.Sprintf("invalid RSSI: %s", value)}
			}
			entry.RSSI = &rssi
		case "device_name":
			entry.DeviceName = value
		case "ip_addr":
			entry.IPAddr = value
		case "connected_time":
			connectedTime, err := strconv.Atoi(value)
			if err != nil {
				return nil, runtimeError{fmt.Sprintf("invalid connected_time: %s", value)}
			}
			entry.ConnectedTime = &connectedTime
		case "phymode":
			entry.PhyMode = value
		}
	}

	numbers := make([]int, 0, len(entries))
	for number := range entries {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)

	devices := make([]device, 0, len(numbers))
	for _, number := range numbers {
		devices = append(devices, *entries[number])
	}
	return devices, nil
}

func status(ctx context.Context, c *client) (statusResult, error) {
	productText, err := c.post(ctx, "getparamcmd_no_auth", "PRODUCT_NAME_GET", false)
	if err != nil {
		return statusResult{}, err
	}
	modeText, err := c.post(ctx, "getparamcmd_no_auth", "SYS_MODE_GET", false)
	if err != nil {
		return statusResult{}, err
	}
	deviceText, err := c.post(ctx, "getparamcmd_no_auth", "DEV_INFO_GET", false)
	if err != nil {
		return statusResult{}, err
	}
	devices, err := parseDevices(deviceText)
	if err != nil {
		return statusResult{}, err
	}
	accessText, err := c.post(ctx, "getparamcmd_no_auth", "ACCESS_TIMER_URL_GET", false)
	if err != nil {
		return statusResult{}, err
	}
	aimText, err := c.post(ctx, "getparamcmd_no_auth", "AIM_KEY_GET", false)
	if err != nil {
		return statusResult{}, err
	}

	product := parseKV(productText)
	mode := parseKV(modeText)
	access := parseKV(accessText)
	aim := parseKV(aimText)

	modeNumber := -1
	if value, ok := mode["SYSTEM_MODE"]; ok {
		modeNumber, err = strconv.Atoi(value)
		if err != nil {
			return statusResult{}, runtimeError{fmt.Sprintf("invalid SYSTEM_MODE: %s", value)}
		}
	}

	return statusResult{
		Host:           c.host,
		Product:        stringPtr(product, "PRODUCT_NAME"),
		SysMode:        modeNumber,
		SysModeName:    sysModeName(modeNumber),
		AccessTimerURL: stringPtr(access, "ACCESS_TIMER_URL"),
		AimKey:         stringPtr(aim, "AIM_KEY"),
		DeviceCount:    len(devices),
	}, nil
}

func listDevices(ctx context.Context, c *client) (devicesResult, error) {
	text, err := c.post(ctx, "getparamcmd_no_auth", "DEV_INFO_GET", false)
	if err != nil {
		return devicesResult{}, err
	}
	devices, err := parseDevices(text)
	if err != nil {
		return devicesResult{}, err
	}
	return devicesResult{Count: len(devices), Devices: devices}, nil
}

func support(ctx context.Context, c *client) (map[string]string, error) {
	text, err := c.post(ctx, "negotiate", "SUPPORT_IF_GET", false)
	if err != nil {
		return nil, err
	}
	return parseKV(text), nil
}

func getParam(ctx context.Context, c *client, reqID string) (string, error) {
	return c.post(ctx, "getparamcmd", reqID, true)
}

func execParam(ctx context.Context, c *client, reqID string) (string, error) {
	return c.post(ctx, "execparamcmd", reqID, true)
}
