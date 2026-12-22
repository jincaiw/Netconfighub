package collector

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type cliCase struct {
	vendor                                    model.Vendor
	prompt, privileged, enable, command, exit string
	paging                                    []string
}

var switches = []cliCase{
	{model.VendorCisco, "R1>", "R1#", "enable", "show running-config", "exit", []string{"terminal length 0", "terminal width 0"}},
	{model.VendorHuawei, "<R1>", "<R1>", "", "display current-configuration", "quit", []string{"screen-length 0 temporary"}},
	{model.VendorH3C, "<R1>", "<R1>", "super 0", "display current-configuration", "quit", []string{"screen-length disable"}},
	{model.VendorRuijie, "R1>", "R1#", "enable", "show running-config", "exit", []string{"terminal length 0"}},
}

const configText = "hostname router\n description uplink <edge>\n interface GigabitEthernet0/1\n description rack #\nend"

// This fixture deliberately splits configuration lines at text resembling a
// prompt. A generic search for '>' or '#' silently truncates the backup.
func (c cliCase) dialog(rw io.ReadWriter, telnet bool) error {
	r := bufio.NewReader(rw)
	exchange := func(prompt, want string) error {
		if _, err := io.WriteString(rw, prompt); err != nil {
			return err
		}
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.TrimRight(line, "\r\n") != want {
			return errors.New("unexpected command or credential")
		}
		return nil
	}
	if telnet {
		if err := exchange("Username: ", "operator"); err != nil {
			return err
		}
		if err := exchange("Password: ", "login-fixture"); err != nil {
			return err
		}
	}
	if c.enable != "" {
		if err := exchange("\r\n"+c.prompt, c.enable); err != nil {
			return err
		}
		if err := exchange("\r\nPassword: ", "enable-fixture"); err != nil {
			return err
		}
	}
	out := "\r\n" + c.privileged
	for _, command := range c.paging {
		if err := exchange(out, command); err != nil {
			return err
		}
		out = command + "\r\n" + c.privileged
	}
	if err := exchange(out, c.command); err != nil {
		return err
	}
	if _, err := io.WriteString(rw, c.command+"\r\n"); err != nil {
		return err
	}
	for _, line := range strings.Split(configText, "\n") {
		if _, err := io.WriteString(rw, line); err != nil {
			return err
		}
		if strings.HasSuffix(line, ">") || strings.HasSuffix(line, "#") {
			time.Sleep(12 * time.Millisecond)
		}
		if _, err := io.WriteString(rw, "\r\n"); err != nil {
			return err
		}
	}
	if telnet {
		return exchange(c.privileged, c.exit)
	}
	_, err := io.WriteString(rw, c.privileged)
	return err
}

func localDevice(t *testing.T, c cliCase, protocol model.ConnProtocol, serve func(net.Conn) error) (model.Device, <-chan error) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	done := make(chan error, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		done <- serve(conn)
	}()
	d := model.Device{Vendor: c.vendor, IP: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Username: "operator", Password: "login-fixture", Protocol: protocol}
	if c.enable != "" {
		d.EnablePassword = "enable-fixture"
	}
	return d, done
}

func checkWire(t *testing.T, d model.Device, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	got, err := NewCollector().CollectContext(ctx, &d)
	if err != nil {
		t.Fatal(err)
	}
	if got != configText {
		t.Errorf("unexpected configuration: %q", got)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("server did not finish")
	}
}
func TestTelnetLoopback(t *testing.T) {
	for _, c := range switches {
		t.Run(string(c.vendor), func(t *testing.T) {
			d, done := localDevice(t, c, "telnet", func(conn net.Conn) error { return c.dialog(conn, true) })
			checkWire(t, d, done)
		})
	}
}

func generateKey(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(block))
}

func TestSSHLoopback(t *testing.T) {
	for _, c := range switches {
		for _, mode := range []string{"exec", "shell", "shell-only"} {
			if mode == "shell" && c.enable == "" {
				continue
			}
			t.Run(string(c.vendor)+"/"+mode, func(t *testing.T) {
				host, _ := generateKey(t)
				client, private := generateKey(t)
				cfg := &ssh.ServerConfig{
					PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
						if conn.User() == "operator" && string(password) == "login-fixture" {
							return nil, nil
						}
						return nil, errors.New("unexpected auth")
					},
					PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
						if bytes.Equal(key.Marshal(), client.PublicKey().Marshal()) {
							return nil, nil
						}
						return nil, errors.New("unexpected key")
					},
				}
				cfg.AddHostKey(host)
				dialog := c
				if mode == "shell-only" {
					dialog.enable = ""
				}
				d, done := localDevice(t, c, "ssh", func(conn net.Conn) error {
					server, channels, reqs, err := ssh.NewServerConn(conn, cfg)
					if err != nil {
						return err
					}
					defer server.Close()
					go ssh.DiscardRequests(reqs)
					for req := range channels {
						channel, requests, err := req.Accept()
						if err != nil {
							return err
						}
						for request := range requests {
							switch request.Type {
							case "exec":
								if mode == "shell-only" {
									_ = request.Reply(false, nil)
									continue
								}
								var cmd struct{ Command string }
								if ssh.Unmarshal(request.Payload, &cmd) != nil || cmd.Command != c.command || mode != "exec" {
									return fmt.Errorf("incorrect exec %q", cmd.Command)
								}
								_ = request.Reply(true, nil)
								_, err = io.WriteString(channel, configText+"\r\n")
								if err == nil {
									_, err = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								}
								_ = channel.Close()
								return err
							case "pty-req":
								_ = request.Reply(true, nil)
							case "shell":
								_ = request.Reply(true, nil)
								err = dialog.dialog(channel, false)
								_ = channel.Close()
								return err
							default:
								_ = request.Reply(false, nil)
							}
						}
					}
					return errors.New("no configuration command")
				})
				known := filepath.Join(t.TempDir(), "known_hosts")
				line := knownhosts.Line([]string{net.JoinHostPort(d.IP, fmt.Sprint(d.Port))}, host.PublicKey())
				if err := os.WriteFile(known, []byte(line+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("NCH_SSH_ALLOW_INSECURE", "")
				t.Setenv("NCH_SSH_KNOWN_HOSTS", known)
				if mode == "exec" {
					d.EnablePassword = ""
					d.Password = ""
					d.SSHKey = private
				}
				if mode == "shell-only" {
					d.EnablePassword = ""
				}
				checkWire(t, d, done)
			})
		}
	}
}

func TestRejectFailedOrIncompleteOutput(t *testing.T) {
	for _, c := range switches {
		adapter, _ := GetAdapter(c.vendor)
		for _, failure := range []string{"", "% Invalid input detected at '^' marker.", "% Authorization failed.", "Error: Unrecognized command found at '^' position.", "Incomplete command.", "hostname router\r\n---- More ----"} {
			if _, err := adapter.ParseOutput(c.command + "\r\n" + failure + "\r\n" + c.privileged + "\r\n"); err == nil {
				t.Errorf("%s accepted invalid output %q", c.vendor, failure)
			}
		}
		got, err := adapter.ParseOutput(c.command + "\r\nhostname test\r\n" + c.privileged + "\r\n")
		if err != nil || got != "hostname test" {
			t.Errorf("failed to strip trailing prompt %q %v", got, err)
		}
	}
}

func TestTelnetNegotiationSplitAcrossPackets(t *testing.T) {
	var dec telnetDecoder
	var out, resp []byte
	for _, b := range []byte{0xff, 0xfb, 1, 'o', 0xff, 0xfd, 3, 0xff, 0xfa, 3, 'x', 0xff, 0xf0, 'k', 0xff, 0xff} {
		clean, replies := dec.consume([]byte{b})
		out = append(out, clean...)
		resp = append(resp, replies...)
	}
	if !bytes.Equal(out, []byte{'o', 'k', 0xff}) || !bytes.Equal(resp, []byte{0xff, 0xfe, 1, 0xff, 0xfc, 3}) {
		t.Fatalf("invalid option handling %x %x", out, resp)
	}
}
