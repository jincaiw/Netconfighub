package notifier

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type Notifier interface {
	Send(ctx context.Context, subject, body string) error
}

type NotifyConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	Type       string `yaml:"type" json:"type"`
	WebhookURL string `yaml:"webhook_url" json:"webhook_url"`
	SMTPHost   string `yaml:"smtp_host" json:"smtp_host"`
	SMTPPort   int    `yaml:"smtp_port" json:"smtp_port"`
	SMTPUser   string `yaml:"smtp_user" json:"smtp_user"`
	SMTPPass   string `yaml:"smtp_pass" json:"smtp_pass"`
	FromAddr   string `yaml:"from_addr" json:"from_addr"`
	ToAddrs    string `yaml:"to_addrs" json:"to_addrs"`
}

type WebhookNotifier struct {
	url string
}

func NewWebhookNotifier(url string) *WebhookNotifier {
	return &WebhookNotifier{url: url}
}

func (n *WebhookNotifier) Send(ctx context.Context, subject, body string) error {
	payload := map[string]string{
		"subject":   subject,
		"body":      body,
		"timestamp": time.Now().Format(time.RFC3339),
		"source":    "NetConfigHub",
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("序列化 webhook 载荷失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("创建 webhook 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("发送 webhook 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook 返回非成功状态码: %d", resp.StatusCode)
	}
	return nil
}

type EmailNotifier struct {
	host     string
	port     int
	user     string
	password string
	fromAddr string
	toAddrs  []string
}

func NewEmailNotifier(config NotifyConfig) *EmailNotifier {
	return &EmailNotifier{
		host:     config.SMTPHost,
		port:     config.SMTPPort,
		user:     config.SMTPUser,
		password: config.SMTPPass,
		fromAddr: config.FromAddr,
		toAddrs:  strings.Split(config.ToAddrs, ","),
	}
}

func (n *EmailNotifier) Send(ctx context.Context, subject, body string) error {
	// A stalled greeting or SMTP response must not hold a backup worker
	// indefinitely. The deadline covers dialing, STARTTLS, AUTH and DATA.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addr := net.JoinHostPort(n.host, strconv.Itoa(n.port))
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("连接 SMTP 失败: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: n.host}
	var transport net.Conn = conn
	if n.port == 465 {
		transport = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(transport, n.host)
	if err != nil {
		return fmt.Errorf("创建 SMTP 客户端失败: %w", err)
	}
	defer c.Close()
	if n.port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("SMTP STARTTLS 失败: %w", err)
			}
		}
	}
	if n.user != "" || n.password != "" {
		if err := c.Auth(smtp.PlainAuth("", n.user, n.password, n.host)); err != nil {
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err := c.Mail(n.fromAddr); err != nil {
		return fmt.Errorf("设置发件人失败: %w", err)
	}
	recipients := make([]string, 0, len(n.toAddrs))
	for _, to := range n.toAddrs {
		to = strings.TrimSpace(to)
		if to == "" {
			continue
		}
		if err := c.Rcpt(to); err != nil {
			return fmt.Errorf("设置收件人失败: %w", err)
		}
		recipients = append(recipients, to)
	}
	if len(recipients) == 0 {
		return fmt.Errorf("SMTP 缺少收件人")
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("获取数据写入器失败: %w", err)
	}
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		n.fromAddr, strings.Join(recipients, ", "), mime.QEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z), body)
	if _, err := w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("写入邮件内容失败: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("关闭写入器失败: %w", err)
	}
	return c.Quit()
}

func NewNotifier(config NotifyConfig) Notifier {
	if !config.Enabled {
		return nil
	}
	switch config.Type {
	case "webhook":
		return NewWebhookNotifier(config.WebhookURL)
	case "email":
		return NewEmailNotifier(config)
	default:
		return nil
	}
}
