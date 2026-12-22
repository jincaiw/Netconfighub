package hook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
)

func TestPushOnlyConfigRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git CLI unavailable")
	}
	t.Setenv("NCH_GIT_REPO_DIR", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	source, remote := t.TempDir(), t.TempDir()
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = path
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, output)
		}
		return strings.TrimSpace(string(output))
	}
	run(remote, "init", "--bare")
	run(source, "init", "-b", "master")
	if err := os.WriteFile(filepath.Join(source, "config.txt"), []byte("hostname example"), 0600); err != nil {
		t.Fatal(err)
	}
	run(source, "add", "config.txt")
	run(source, "-c", "user.name=fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "fixture")
	run(source, "remote", "add", "origin", remote)
	hook := model.Hook{Config: `{"remote":"origin"}`}
	if err := ExecuteGitPushHook(hook, source); err != nil {
		t.Fatal(err)
	}
	if got, want := run(remote, "rev-parse", "refs/heads/main"), run(source, "rev-parse", "HEAD"); got != want {
		t.Fatal(got, want)
	}
	if ExecuteGitPushHook(hook, t.TempDir()) == nil {
		t.Fatal("accepted non-repository")
	}
}

func TestSignedWebhookDelivery(t *testing.T) {
	t.Setenv("NCH_WEBHOOK_ALLOW_PRIVATE", "127.0.0.1")
	result := make(chan bool, 1)
	now := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var event map[string]string
		mac := hmac.New(sha256.New, []byte("fixture"))
		mac.Write(body)
		result <- r.Method == "POST" && json.Unmarshal(body, &event) == nil && event["timestamp"] == now.Format(time.RFC3339) && event["event"] == "backup_success" && r.Header.Get("X-NCH-Signature") == "sha256="+hex.EncodeToString(mac.Sum(nil))
		w.WriteHeader(204)
	}))
	defer server.Close()
	config, _ := json.Marshal(HookConfig{URL: server.URL, Secret: "fixture"})
	ExecuteWebhookHook(model.Hook{Config: string(config)}, map[string]any{"event": "backup_success", "timestamp": now.Format(time.RFC3339)})
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("invalid payload or signature")
		}
	default:
		t.Fatal("no delivery")
	}
}
