package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func reboot(ctx context.Context, c *client) (string, error) {
	return c.post(ctx, "execparamcmd", "REBOOT_EXE", true)
}

func webReboot(ctx context.Context, c *client, dryRun bool) (string, error) {
	cookie, stok, err := c.webLogin(ctx)
	if err != nil {
		return "", err
	}
	target := c.baseURL + "/cgi-bin/gui/;stok=" + stok + "/adm/system/reboot/control?reboot"
	if dryRun {
		return c.baseURL + "/cgi-bin/gui/;stok=<stok>/adm/system/reboot/control?reboot", nil
	}

	resp, data, err := c.request(ctx, c.noRedirect, http.MethodGet, target, nil, requestTimeout, func(req *http.Request) {
		req.Header.Set("Cookie", cookie)
	})
	if err != nil {
		var ce connectionError
		if errors.As(err, &ce) {
			return "", connectionError{fmt.Errorf("%w (the reboot request may have been sent; verify with `aterm status`)", ce.err)}
		}
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", httpError{resp.StatusCode, strings.ToValidUTF8(string(data), "\uFFFD")}
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("unexpected HTTP %d; the reboot request may have been sent; verify with `aterm status`", resp.StatusCode)
	}
	return fmt.Sprintf("HTTP %d", resp.StatusCode), nil
}
