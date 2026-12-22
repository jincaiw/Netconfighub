package gitstore

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/go-git/go-git/v5/plumbing"
)

func TestCommitSignature(t *testing.T) {
	entity, err := openpgp.NewEntity("qa", "", "qa@example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	var pub bytes.Buffer
	key, err := armor.Encode(&pub, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = entity.Serialize(key); err != nil {
		t.Fatal(err)
	}
	if err = key.Close(); err != nil {
		t.Fatal(err)
	}
	var priv bytes.Buffer
	if err = entity.SerializePrivate(&priv, nil); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "signing-key")
	if err = os.WriteFile(file, priv.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(t.TempDir(), "QA", "qa@example.invalid", file, false, "")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := store.WriteSnapshot("cisco", "test", "hostname signed")
	if err != nil {
		t.Fatal(err)
	}
	commit, err := store.repo.CommitObject(plumbing.NewHash(snap.Revision))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = commit.Verify(pub.String()); err != nil {
		t.Fatal(err)
	}
}

func TestGitCryptSnapshot(t *testing.T) {
	if _, err := exec.LookPath("git-crypt"); err != nil {
		t.Skip("requires git-crypt")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	cwd := t.TempDir()
	key := filepath.Join(t.TempDir(), "fixture.key")
	if err := exec.Command("git-crypt", "keygen", key).Run(); err != nil {
		t.Fatal(err)
	}
	open := func(enabled bool, file string) *Store {
		t.Helper()
		s, err := NewStore(cwd, "QA", "qa@example.invalid", "", enabled, file)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const payload = "hostname encrypted-fixture\nline second"
	legacy, err := open(false, "").WriteSnapshot("cisco", "router", payload)
	if err != nil {
		t.Fatal(err)
	}
	s := open(true, key)
	if content, err := s.ReadConfigAtRevision("cisco", "router", legacy.Revision); err != nil || content != payload {
		t.Fatal("legacy read", err)
	}
	first, err := s.WriteSnapshot("cisco", "router", payload)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Changed || first.Revision == "" {
		t.Fatal("missing snapshot")
	}
	path := "cisco/router/running-config.txt"
	worktree, err := os.ReadFile(filepath.Join(cwd, path))
	if err != nil {
		t.Fatal(err)
	}
	commit, err := s.repo.CommitObject(plumbing.NewHash(first.Revision))
	if err != nil {
		t.Fatal(err)
	}
	file, err := commit.File(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := file.Contents()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "encrypted-fixture") || bytes.Contains(worktree, []byte("encrypted-fixture")) {
		t.Fatal("plaintext stored when encryption enabled")
	}
	decode := exec.Command("git-crypt", "smudge", "--key-file", key)
	decode.Stdin = strings.NewReader(raw)
	if decoded, err := decode.Output(); err != nil || string(decoded) != payload {
		t.Fatal("incompatible with git-crypt", err)
	}
	if duplicate, err := s.WriteSnapshot("cisco", "router", payload); err != nil || duplicate.Changed || duplicate.Revision != first.Revision {
		t.Fatal("duplicate", err)
	}
	if _, err := s.WriteSnapshot("cisco", "router", "hostname second"); err != nil {
		t.Fatal(err)
	}
	if got, err := open(true, key).ReadConfigAtRevision("cisco", "router", first.Revision); err != nil || got != payload {
		t.Fatal("revision read", err)
	}
	if _, err := open(false, "").ReadLatestConfig("cisco", "router"); err == nil {
		t.Fatal("encrypted content returned as plain configuration")
	}
	other := filepath.Join(t.TempDir(), "other.key")
	if err := exec.Command("git-crypt", "keygen", other).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := open(true, other).WriteSnapshot("cisco", "router", "must not replace"); err == nil {
		t.Fatal("write accepted with incorrect key")
	}
	if latest, err := s.ReadLatestConfig("cisco", "router"); err != nil || latest != "hostname second" {
		t.Fatal("failed write replaced latest")
	}
}

func TestGitCryptRequiresKey(t *testing.T) {
	if _, err := NewStore(t.TempDir(), "QA", "qa@example.invalid", "", true, ""); err == nil {
		t.Fatal("git-crypt enabled without key")
	}
}
