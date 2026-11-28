package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/alecthomas/kong"
)

type CLI struct {
	Status    StatusCmd    `cmd:"" help:"Show router status"`
	Devices   DevicesCmd   `cmd:"" help:"List connected devices"`
	Support   SupportCmd   `cmd:"" help:"Show supported API interfaces"`
	Get       GetCmd       `cmd:"" help:"Send a getparamcmd request"`
	Exec      ExecCmd      `cmd:"" help:"Send an execparamcmd request"`
	Reboot    RebootCmd    `cmd:"" help:"Reboot via execparamcmd"`
	WebReboot WebRebootCmd `cmd:"" name:"web-reboot" help:"Reboot via the web UI"`
	DHCP      DHCPCmd      `cmd:"" name:"dhcp" help:"DHCP reservations"`
	DNS       DNSCmd       `cmd:"" name:"dns" help:"DNS settings"`
}

type StatusCmd struct{}

func (StatusCmd) Run(ctx context.Context, c *client) error {
	result, err := status(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DevicesCmd struct{}

func (DevicesCmd) Run(ctx context.Context, c *client) error {
	result, err := listDevices(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type SupportCmd struct{}

func (SupportCmd) Run(ctx context.Context, c *client) error {
	result, err := support(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type GetCmd struct {
	ReqID string `arg:"" name:"req-id" help:"REQ_ID to send"`
}

func (cmd GetCmd) Run(ctx context.Context, c *client) error {
	out, err := getParam(ctx, c, cmd.ReqID)
	if err != nil {
		return err
	}
	fmt.Print(out)
	return nil
}

type ExecCmd struct {
	ReqID string `arg:"" name:"req-id" help:"REQ_ID to send"`
	Yes   bool   `name:"yes" help:"Execute the command"`
}

func (cmd ExecCmd) Run(ctx context.Context, c *client) error {
	if !cmd.Yes {
		return runtimeError{"exec needs --yes"}
	}
	out, err := execParam(ctx, c, cmd.ReqID)
	if err != nil {
		return err
	}
	fmt.Print(out)
	return nil
}

type RebootCmd struct {
	Yes bool `name:"yes" help:"Actually reboot the router"`
}

func (cmd RebootCmd) Run(ctx context.Context, c *client) error {
	if !cmd.Yes {
		return runtimeError{"reboot needs --yes"}
	}
	out, err := reboot(ctx, c)
	if err != nil {
		return err
	}
	fmt.Print(out)
	return nil
}

type WebRebootCmd struct {
	Yes    bool `name:"yes" help:"Actually reboot the router"`
	DryRun bool `name:"dry-run" help:"Print the reboot URL without sending it"`
}

func (cmd WebRebootCmd) Run(ctx context.Context, c *client) error {
	if !cmd.Yes && !cmd.DryRun {
		return runtimeError{"web-reboot needs --yes or --dry-run"}
	}
	out, err := webReboot(ctx, c, cmd.DryRun)
	if err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}

type DHCPCmd struct {
	List DHCPListCmd `cmd:"" help:"List reservations"`
	Add  DHCPAddCmd  `cmd:"" help:"Add a reservation"`
	Del  DHCPDelCmd  `cmd:"" help:"Delete a reservation"`
}

type DHCPListCmd struct{}

func (DHCPListCmd) Run(ctx context.Context, c *client) error {
	result, err := dhcpList(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DHCPAddCmd struct {
	MAC string `arg:"" name:"mac" help:"MAC address"`
	IP  string `arg:"" name:"ip" help:"IPv4 address"`
}

func (cmd DHCPAddCmd) Run(ctx context.Context, c *client) error {
	result, err := dhcpAdd(ctx, c, cmd.MAC, cmd.IP)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DHCPDelCmd struct {
	MAC string `arg:"" name:"mac" help:"MAC address"`
}

func (cmd DHCPDelCmd) Run(ctx context.Context, c *client) error {
	result, err := dhcpDel(ctx, c, cmd.MAC)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DNSCmd struct {
	Show    DNSShowCmd  `cmd:"" help:"Show DNS settings"`
	Set     DNSSetCmd   `cmd:"" help:"Set upstream DNS servers"`
	NextDNS NextDNSCmd  `cmd:"" name:"nextdns" help:"Set NextDNS by profile ID"`
	Unset   DNSUnsetCmd `cmd:"" help:"Restore ISP DNS"`
}

type DNSShowCmd struct{}

func (DNSShowCmd) Run(ctx context.Context, c *client) error {
	result, err := dnsShowValues(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DNSSetCmd struct {
	Servers []string `arg:"" name:"server" required:"" help:"Upstream DNS servers"`
}

func (cmd DNSSetCmd) Run(ctx context.Context, c *client) error {
	result, err := dnsSet(ctx, c, cmd.Servers)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type NextDNSCmd struct {
	ProfileID string `arg:"" name:"profile-id" help:"NextDNS profile ID"`
}

func (cmd NextDNSCmd) Run(ctx context.Context, c *client) error {
	result, err := nextdnsSet(ctx, c, cmd.ProfileID)
	if err != nil {
		return err
	}
	return printJSON(result)
}

type DNSUnsetCmd struct{}

func (DNSUnsetCmd) Run(ctx context.Context, c *client) error {
	result, err := dnsUnset(ctx, c)
	if err != nil {
		return err
	}
	return printJSON(result)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	password, passwordErr := loadPassword()
	c := newClient(getenv("ATERM_HOST", "192.168.10.1"), getenv("ATERM_USER", "admin"), password)
	c.passwordErr = passwordErr
	var cli CLI
	parser, err := kong.New(&cli, kong.BindTo(ctx, (*context.Context)(nil)), kong.Bind(c))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	kctx, err := parser.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := kctx.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitCode(err))
	}
}

func loadPassword() (string, error) {
	if path := os.Getenv("ATERM_PASSWORD_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read ATERM_PASSWORD_FILE: %w", err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}
	return os.Getenv("ATERM_PASSWORD"), nil
}

func getenv(key, fallback string) string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	return value
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func printJSON(value any) error {
	return writeJSON(os.Stdout, value)
}
