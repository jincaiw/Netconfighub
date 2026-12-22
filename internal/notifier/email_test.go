package notifier

import (
	"bufio"
	"context"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func smtpFixture(t *testing.T) (*EmailNotifier, net.Listener) {
	t.Helper()
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return NewEmailNotifier(NotifyConfig{SMTPHost: "127.0.0.1", SMTPPort: server.Addr().(*net.TCPAddr).Port, FromAddr: "sender@example.invalid", ToAddrs: "one@example.invalid, two@example.invalid"}), server
}

func TestSMTPDateAndRecipients(t *testing.T) {
	n, server := smtpFixture(t)
	done := make(chan error, 1)
	go func() {
		conn, err := server.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		reader := textproto.NewReader(bufio.NewReader(conn))
		fmt.Fprint(conn, "220 test fixture\r\n")
		for _, command := range []string{"EHLO ", "MAIL FROM:<sender@example.invalid>", "RCPT TO:<one@example.invalid>", "RCPT TO:<two@example.invalid>", "DATA"} {
			if line, err := reader.ReadLine(); err != nil || !strings.HasPrefix(line, command) {
				done <- fmt.Errorf("expected %s, got %q: %v", command, line, err)
				return
			}
			if command != "DATA" {
				fmt.Fprint(conn, "250 OK\r\n")
			}
		}
		fmt.Fprint(conn, "354 send message\r\n")
		body, err := reader.ReadDotBytes()
		if err != nil {
			done <- err
			return
		}
		msg, err := mail.ReadMessage(strings.NewReader(string(body)))
		if err != nil {
			done <- err
			return
		}
		date, err := msg.Header.Date()
		if err != nil || time.Since(date).Abs() > 5*time.Second {
			done <- fmt.Errorf("invalid date %v: %v", date, err)
			return
		}
		subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		if err != nil || subject != "设备配置偏差" || !strings.Contains(string(body), "测试通知") {
			done <- fmt.Errorf("invalid message")
			return
		}
		fmt.Fprint(conn, "250 sent\r\n")
		quit, err := reader.ReadLine()
		if err != nil || quit != "QUIT" {
			done <- fmt.Errorf("expected QUIT, got %q: %v", quit, err)
			return
		}
		fmt.Fprint(conn, "221 bye\r\n")
		done <- nil
	}()
	err := n.Send(context.Background(), "设备配置偏差", "测试通知")
	if fixtureErr := <-done; fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestStalledSMTPRespectsContext(t *testing.T) {
	n, server := smtpFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- n.Send(ctx, "test", "body") }()
	server.(*net.TCPListener).SetDeadline(time.Now().Add(2 * time.Second))
	conn, err := server.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("stalled delivery reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled SMTP remained blocked")
	}
}
