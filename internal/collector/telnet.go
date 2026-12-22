package collector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/devicemodel"
	"github.com/netconfighub/netconfighub/internal/model"
)

type TelnetCollector struct {
	connectTimeout time.Duration
	readTimeout    time.Duration
}

func NewTelnetCollector(timeout time.Duration) *TelnetCollector {
	return &TelnetCollector{
		connectTimeout: timeout,
		readTimeout:    30 * time.Second,
	}
}

func (c *TelnetCollector) Collect(device model.Device) (string, error) {
	return c.CollectContext(context.Background(), device)
}

func (c *TelnetCollector) CollectContext(ctx context.Context, device model.Device) (string, error) {
	adapter, err := GetAdapter(device.Vendor)
	if err != nil {
		return "", fmt.Errorf("获取厂商适配器失败: %w", err)
	}

	addr := net.JoinHostPort(device.IP, fmt.Sprintf("%d", device.Port))
	dialer := net.Dialer{Timeout: c.connectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", apperr.WrapCause(connectionErrorKind(err), err, "Telnet 连接失败 [%s]: %v", addr, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	promptRe := regexp.MustCompile(adapter.PromptPattern())
	usernameRe := regexp.MustCompile(`(?i)(username|login|user)[:]\s*`)
	passwordRe := regexp.MustCompile(`(?i)password[:]\s*`)

	if _, err := c.readUntil(conn, usernameRe, 10*time.Second); err != nil {
		return "", fmt.Errorf("等待登录提示失败: %w", err)
	}
	if err := c.sendLine(conn, device.Username); err != nil {
		return "", err
	}

	if _, err := c.readUntil(conn, passwordRe, 10*time.Second); err != nil {
		return "", fmt.Errorf("等待密码提示失败: %w", err)
	}
	if err := c.sendLine(conn, device.Password); err != nil {
		return "", err
	}

	greeting, err := c.readUntil(conn, promptRe, 10*time.Second)
	if err != nil {
		if errors.Is(err, apperr.ErrCommandTimeout) {
			return "", apperr.WrapCause(apperr.ErrPromptTimeout, err, "等待命令提示符超时: %v", err)
		}
		return "", apperr.WrapCause(apperr.ErrConnectFailed, err, "等待命令提示符失败: %v", err)
	}

	if needsEnable(device, adapter, greeting) {
		enableCmd := adapter.EnableCommand()
		if enableCmd != "" {
			if err := c.sendLine(conn, enableCmd); err != nil {
				return "", err
			}
			passwordRe := regexp.MustCompile(`(?i)password[:]\s*`)
			if _, err := c.readUntil(conn, passwordRe, 5*time.Second); err != nil {
				return "", fmt.Errorf("等待特权密码提示失败: %w", err)
			}
			if err := c.sendLine(conn, device.EnablePassword); err != nil {
				return "", err
			}
			greeting, err = c.readUntil(conn, promptRe, 10*time.Second)
			if err != nil {
				return "", fmt.Errorf("切换特权模式失败: %w", err)
			}
			if err = checkCLIOutput(greeting); err != nil {
				return "", err
			}
			if enableCmd == "enable" && !strings.HasSuffix(strings.TrimSpace(greeting), "#") {
				return "", apperr.Wrap(apperr.ErrAuthFailed, "进入特权模式失败")
			}
		}
	}

	promptRe = learnedPrompt(greeting, promptRe)
	pagingCmds := getDisablePagingCommands(device.Vendor)
	for _, cmd := range pagingCmds {
		if err := c.sendLine(conn, cmd); err != nil {
			return "", err
		}
		reply, err := c.readUntil(conn, promptRe, 10*time.Second)
		if err != nil {
			return "", fmt.Errorf("关闭分页失败: %w", err)
		}
		if err = checkCLIOutput(reply); err != nil {
			return "", err
		}
	}

	command := adapter.ShowRunningConfig()
	if err := c.sendLine(conn, command); err != nil {
		return "", err
	}

	output, err := c.readUntil(conn, promptRe, c.readTimeout)
	if err != nil {
		return "", fmt.Errorf("读取配置输出失败: %w", err)
	}

	exit := "exit"
	if cfg, err := devicemodel.GetByVendor(string(device.Vendor)); err == nil && len(cfg.Exit) > 0 {
		exit = cfg.Exit[0]
	}
	_ = c.sendLine(conn, exit)

	config, err := adapter.ParseOutput(output)
	if err != nil {
		return "", fmt.Errorf("解析输出失败: %w", err)
	}

	return config, nil
}

func (c *TelnetCollector) sendLine(conn net.Conn, line string) error {
	if err := conn.SetWriteDeadline(time.Now().Add(c.readTimeout)); err != nil {
		return err
	}
	_, err := fmt.Fprintf(conn, "%s\r\n", line)
	return err
}

func (c *TelnetCollector) readUntil(conn net.Conn, pattern *regexp.Regexp, timeout time.Duration) (string, error) {
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "", err
	}
	var decoder telnetDecoder
	var output bytes.Buffer
	buf := make([]byte, 4096)

	for {
		n, err := conn.Read(buf)
		if n > 0 {
			data := buf[:n]
			clean, responses := decoder.consume(data)
			if len(responses) > 0 {
				if _, err := conn.Write(responses); err != nil {
					return "", err
				}
			}
			output.Write(clean)
			if pattern.Match(output.Bytes()) {
				return output.String(), nil
			}
		}
		if err != nil {
			if err == io.EOF {
				return output.String(), fmt.Errorf("连接关闭")
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				return output.String(), apperr.Wrap(apperr.ErrCommandTimeout, "读取超时")
			}
			return output.String(), err
		}
	}
}

// Telnet IAC negotiation can cross packet boundaries. Decline optional
// capabilities and discard subnegotiation bytes instead of saving them.
type telnetDecoder struct {
	state  byte
	option byte
}

func (d *telnetDecoder) consume(data []byte) (clean, responses []byte) {
	const (
		normal byte = iota
		command
		option
		sub
		subCommand
	)
	for _, b := range data {
		switch d.state {
		case normal:
			if b == 0xff {
				d.state = command
			} else {
				clean = append(clean, b)
			}
		case command:
			d.state = normal
			switch b {
			case 0xff:
				clean = append(clean, b)
			case 0xfb, 0xfc, 0xfd, 0xfe:
				d.option = b
				d.state = option
			case 0xfa:
				d.state = sub
			}
		case option:
			if d.option == 0xfd {
				responses = append(responses, 0xff, 0xfc, b)
			}
			if d.option == 0xfb {
				responses = append(responses, 0xff, 0xfe, b)
			}
			d.state = normal
		case sub:
			if b == 0xff {
				d.state = subCommand
			}
		case subCommand:
			if b == 0xf0 {
				d.state = normal
			} else {
				d.state = sub
			}
		}
	}
	return
}
