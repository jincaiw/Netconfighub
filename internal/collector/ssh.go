package collector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/model"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type SSHCollector struct {
	connectTimeout time.Duration
	commandTimeout time.Duration
}

func NewSSHCollector(timeout time.Duration) *SSHCollector {
	return &SSHCollector{
		connectTimeout: timeout,
		commandTimeout: 30 * time.Second,
	}
}

// buildHostKeyCallback returns a strict known_hosts based verifier by default.
// Skipping verification requires an explicit development-only opt-in.
func buildHostKeyCallback() (ssh.HostKeyCallback, error) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("NCH_SSH_ALLOW_INSECURE")), "true") {
		log.Printf("警告: NCH_SSH_ALLOW_INSECURE=true，SSH 主机密钥校验已关闭（仅限开发环境）")
		return func(hostname string, remote net.Addr, key ssh.PublicKey) error { return nil }, nil
	}
	knownHostsPath := strings.TrimSpace(os.Getenv("NCH_SSH_KNOWN_HOSTS"))
	if knownHostsPath == "" {
		return nil, fmt.Errorf("请将 NCH_SSH_KNOWN_HOSTS 指向已核验的 known_hosts 文件")
	}
	return knownhosts.New(knownHostsPath)
}

func (c *SSHCollector) Collect(device model.Device) (string, error) {
	return c.CollectContext(context.Background(), device)
}

func (c *SSHCollector) CollectContext(ctx context.Context, device model.Device) (string, error) {
	adapter, err := GetAdapter(device.Vendor)
	if err != nil {
		return "", fmt.Errorf("获取厂商适配器失败: %w", err)
	}

	hostKeyCallback, err := buildHostKeyCallback()
	if err != nil {
		return "", apperr.WrapCause(apperr.ErrSSHHostKey, err, "SSH 主机密钥策略不可用: %v", err)
	}

	sshConfig := &ssh.ClientConfig{
		Timeout:         c.connectTimeout,
		User:            device.Username,
		HostKeyCallback: hostKeyCallback,
	}

	if device.SSHKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(device.SSHKey))
		if err != nil {
			return "", fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		sshConfig.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	} else {
		sshConfig.Auth = []ssh.AuthMethod{ssh.Password(device.Password)}
	}

	addr := net.JoinHostPort(device.IP, strconv.Itoa(device.Port))
	dialer := net.Dialer{Timeout: c.connectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", apperr.WrapCause(connectionErrorKind(err), err, "SSH 连接失败 [%s]: %v", addr, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// ssh.Dial's Timeout only bounds TCP establishment. Bound the key
	// exchange and authentication, then the session separately.
	if err := conn.SetDeadline(time.Now().Add(c.connectTimeout)); err != nil {
		return "", err
	}
	transport, chans, reqs, err := ssh.NewClientConn(conn, addr, sshConfig)
	if err != nil {
		kind := connectionErrorKind(err)
		var keyErr *knownhosts.KeyError
		var revoked *knownhosts.RevokedError
		if errors.As(err, &keyErr) || errors.As(err, &revoked) {
			return "", apperr.WrapCause(apperr.ErrSSHHostKey, err, "SSH 主机密钥校验失败 [%s]，请核对设备指纹与 known_hosts", addr)
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			kind = apperr.ErrAuthFailed
		}
		return "", apperr.WrapCause(kind, err, "SSH 连接失败 [%s]: %v", addr, err)
	}
	client := ssh.NewClient(transport, chans, reqs)
	defer client.Close()
	commandCtx, cancel := context.WithTimeout(ctx, c.commandTimeout)
	defer cancel()
	stopCommand := context.AfterFunc(commandCtx, func() { _ = conn.Close() })
	defer stopCommand()
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return "", err
	}
	session, err := client.NewSession()
	if err != nil {
		if commandCtx.Err() == context.DeadlineExceeded {
			return "", apperr.Wrap(apperr.ErrCommandTimeout, "建立 SSH 会话超时")
		}
		return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()
	var output []byte
	if device.EnablePassword != "" && adapter.EnableCommand() != "" {
		output, err = collectShell(session, adapter, device)
	} else {
		// Some switches accept an interactive shell but reject SSH exec.
		// Retry only a rejected start, never a command that has already run.
		var buf bytes.Buffer
		session.Stdout = &buf
		if err = session.Start(adapter.ShowRunningConfig()); err != nil && commandCtx.Err() == nil {
			_ = session.Close()
			var shell *ssh.Session
			if shell, err = client.NewSession(); err == nil {
				defer shell.Close()
				output, err = collectShell(shell, adapter, device)
			}
		} else if err == nil {
			err = session.Wait()
			output = buf.Bytes()
		}
	}
	if commandCtx.Err() == context.DeadlineExceeded {
		return "", apperr.Wrap(apperr.ErrCommandTimeout, "命令执行超时")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("执行命令失败 [%s]: %w", adapter.ShowRunningConfig(), err)
	}
	return adapter.ParseOutput(string(output))
}

// Wait for each prompt. Fixed sleeps lose output on slower devices and may
// accidentally archive the echoed privilege password with the configuration.
func collectShell(session *ssh.Session, adapter VendorAdapter, device model.Device) ([]byte, error) {
	stdin, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// PTY is optional on devices that implement only the shell request.
	_ = session.RequestPty("vt100", 24, 160, ssh.TerminalModes{ssh.ECHO: 0})
	if err = session.Shell(); err != nil {
		return nil, err
	}
	prompt := regexp.MustCompile(adapter.PromptPattern())
	read := func(pattern *regexp.Regexp) ([]byte, error) {
		var data []byte
		buf := make([]byte, 4096)
		for {
			n, err := stdout.Read(buf)
			data = append(data, buf[:n]...)
			if pattern.Match(data) {
				return data, nil
			}
			if err != nil {
				return nil, fmt.Errorf("等待设备提示符失败: %w", err)
			}
		}
	}
	send := func(cmd string, pattern *regexp.Regexp) ([]byte, error) {
		if _, err := io.WriteString(stdin, cmd+"\n"); err != nil {
			return nil, err
		}
		return read(pattern)
	}
	greeting, err := read(prompt)
	if err != nil {
		return nil, err
	}
	if needsEnable(device, adapter, string(greeting)) {
		if _, err := send(adapter.EnableCommand(), regexp.MustCompile(`(?i)password:\s*$`)); err != nil {
			return nil, err
		}
		greeting, err = send(device.EnablePassword, prompt)
		if err != nil {
			return nil, err
		}
		if err := checkCLIOutput(string(greeting)); err != nil {
			return nil, err
		}
		if adapter.EnableCommand() == "enable" && !strings.HasSuffix(strings.TrimSpace(string(greeting)), "#") {
			return nil, apperr.Wrap(apperr.ErrAuthFailed, "进入特权模式失败")
		}
	}
	prompt = learnedPrompt(string(greeting), prompt)
	for _, cmd := range getDisablePagingCommands(device.Vendor) {
		result, err := send(cmd, prompt)
		if err != nil {
			return nil, err
		}
		if err := checkCLIOutput(string(result)); err != nil {
			return nil, err
		}
	}
	output, err := send(adapter.ShowRunningConfig(), prompt)
	if err != nil {
		return nil, err
	}
	_ = stdin.Close()
	return output, nil
}
