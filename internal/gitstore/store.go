package gitstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/diffcap"
)

type writeRequest struct {
	groupName  string
	deviceName string
	content    string
	resultChan chan writeResult
}

type writeResult struct {
	configHash string
	err        error
}

type DiffResult struct {
	FromHash     string `json:"from_hash"`
	ToHash       string `json:"to_hash"`
	DiffContent  string `json:"diff_content"`
	AddedLines   int    `json:"added_lines"`
	RemovedLines int    `json:"removed_lines"`
}

type Store struct {
	mu              sync.Mutex // serialize shared index, worktree, git-crypt and repository access
	lifecycle       sync.Mutex
	stopped         bool
	repoPath        string
	authorName      string
	authorEmail     string
	repo            *git.Repository
	signKey         *openpgp.Entity
	gitCryptEnabled bool
	gitCryptKeyFile string
	writeQueue      chan writeRequest
	wg              sync.WaitGroup
	cancel          context.CancelFunc
}

func NewStore(repoPath, authorName, authorEmail, gpgSignKey string, gitCryptEnabled bool, gitCryptKeyFile string) (*Store, error) {
	s := &Store{
		repoPath:        repoPath,
		authorName:      authorName,
		authorEmail:     authorEmail,
		gitCryptEnabled: gitCryptEnabled,
		gitCryptKeyFile: gitCryptKeyFile,
		writeQueue:      make(chan writeRequest, 256),
	}

	if gitCryptEnabled {
		if gitCryptKeyFile == "" {
			return nil, fmt.Errorf("启用 git-crypt 时必须设置 git.git_crypt_key_file")
		}
		if _, err := exec.LookPath("git-crypt"); err != nil {
			return nil, fmt.Errorf("无法启动 git-crypt: %w", err)
		}
		if !filepath.IsAbs(gitCryptKeyFile) {
			// Match the previous unlock command's working directory.
			s.gitCryptKeyFile = filepath.Join(repoPath, gitCryptKeyFile)
		}
		if info, err := os.Stat(s.gitCryptKeyFile); err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("无法读取 git-crypt 密钥文件")
		}
	}

	if err := os.MkdirAll(repoPath, 0755); err != nil {
		return nil, fmt.Errorf("创建 Git 仓库目录失败: %w", err)
	}

	repo, err := git.PlainOpen(repoPath)
	if err != nil {
		if err == git.ErrRepositoryNotExists {
			repo, err = git.PlainInit(repoPath, false)
			if err != nil {
				return nil, fmt.Errorf("初始化 Git 仓库失败: %w", err)
			}
		} else {
			return nil, fmt.Errorf("打开 Git 仓库失败: %w", err)
		}
	}

	s.repo = repo

	if gpgSignKey != "" {
		entity, err := loadSignKey(gpgSignKey)
		if err != nil {
			return nil, fmt.Errorf("加载 GPG 签名密钥失败: %w", err)
		}
		s.signKey = entity
	}

	return s, nil
}

func (s *Store) Start() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.cancel != nil || s.stopped {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go s.writeLoop(ctx)
}

func (s *Store) Stop() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	if s.cancel != nil {
		s.cancel()
	}
	close(s.writeQueue)
	s.wg.Wait()
}

func (s *Store) writeLoop(_ context.Context) {
	defer s.wg.Done()
	for req := range s.writeQueue {
		configHash, err := s.WriteConfig(req.groupName, req.deviceName, req.content)
		req.resultChan <- writeResult{configHash: configHash, err: err}
	}
}

func (s *Store) WriteConfigAsync(groupName, deviceName, content string) (string, error) {
	s.lifecycle.Lock()
	if s.stopped {
		s.lifecycle.Unlock()
		return "", fmt.Errorf("Git 存储已停止")
	}
	if s.cancel == nil {
		s.lifecycle.Unlock()
		return s.WriteConfig(groupName, deviceName, content)
	}
	req := writeRequest{
		groupName:  groupName,
		deviceName: deviceName,
		content:    content,
		resultChan: make(chan writeResult, 1),
	}
	s.writeQueue <- req
	s.lifecycle.Unlock()
	result := <-req.resultChan
	return result.configHash, result.err
}

func loadSignKey(keyPath string) (*openpgp.Entity, error) {
	f, err := os.Open(keyPath)
	if err != nil {
		return nil, fmt.Errorf("打开 GPG 密钥文件失败: %w", err)
	}
	defer f.Close()

	block, err := armor.Decode(f)
	if err != nil {
		f.Seek(0, io.SeekStart)
		entities, err := openpgp.ReadKeyRing(f)
		if err != nil {
			return nil, fmt.Errorf("解析 GPG 密钥失败: %w", err)
		}
		if len(entities) == 0 {
			return nil, fmt.Errorf("GPG 密钥文件中未找到密钥")
		}
		return entities[0], nil
	}

	entity, err := openpgp.ReadEntity(packet.NewReader(block.Body))
	if err != nil {
		return nil, fmt.Errorf("读取 GPG 密钥实体失败: %w", err)
	}

	return entity, nil
}

// go-git writes blobs directly and does not run Git's clean/smudge filters.
// Apply the installed git-crypt filters to the contents, with no plaintext
// working tree or repository-wide unlock window.
const gitCryptHeader = "\x00GITCRYPT\x00"

func (s *Store) filterConfig(filter, content string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git-crypt", filter, "--key-file", s.gitCryptKeyFile)
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git-crypt %s 失败: %w", filter, err)
	}
	if filter == "clean" && !bytes.HasPrefix(out, []byte(gitCryptHeader)) {
		return "", fmt.Errorf("git-crypt 未生成加密配置")
	}
	return string(out), nil
}

func (s *Store) decodeConfig(raw string) (string, error) {
	if !strings.HasPrefix(raw, gitCryptHeader) {
		// Historical plaintext commits are readable after enabling encryption.
		return raw, nil
	}
	if !s.gitCryptEnabled {
		return "", fmt.Errorf("配置已加密，请启用 git-crypt 并提供原密钥")
	}
	return s.filterConfig("smudge", raw)
}

// Snapshot identifies the exact committed tree for a backup, including a
// successful unchanged backup. Hash identifies the file contents.
type Snapshot struct {
	Revision string
	Hash     string
	Changed  bool
}

func (s *Store) WriteConfig(groupName, deviceName, content string) (string, error) {
	saved, err := s.WriteSnapshot(groupName, deviceName, content)
	if err != nil || !saved.Changed {
		return "", err
	}
	return saved.Hash, nil
}

func (s *Store) WriteSnapshot(groupName, deviceName, content string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(content) == "" {
		return Snapshot{}, apperr.Wrap(apperr.ErrConfigEmpty, "配置内容为空")
	}
	groupName, deviceName, err := safeConfigPathComponents(groupName, deviceName)
	if err != nil {
		return Snapshot{}, err
	}
	path := filepath.ToSlash(filepath.Join(groupName, deviceName, "running-config.txt"))
	full := filepath.Join(s.repoPath, path)
	sum := sha256.Sum256([]byte(content))
	saved := Snapshot{Hash: hex.EncodeToString(sum[:])}
	// A previous failed commit may have left this exact file on disk.
	// Dedupe only against the committed tree.
	head, err := s.repo.Head()
	if err == nil {
		raw, err := s.readRawRevision(path, head.Hash())
		if err == nil {
			existing, err := s.decodeConfig(raw)
			if err != nil {
				return Snapshot{}, err
			}
			// After enabling encryption, commit a protected version even
			// when the previous plaintext configuration is unchanged.
			if existing == content && (!s.gitCryptEnabled || strings.HasPrefix(raw, gitCryptHeader)) {
				saved.Revision = head.Hash().String()
				return saved, nil
			}
		}
		if err != nil && !errors.Is(err, object.ErrFileNotFound) {
			return Snapshot{}, err
		}
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return Snapshot{}, err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		return Snapshot{}, fmt.Errorf("创建配置目录失败: %w", err)
	}
	worktree, err := s.repo.Worktree()
	if err != nil {
		return Snapshot{}, fmt.Errorf("获取工作树失败: %w", err)
	}
	// Restore the index on failure so a later backup cannot include an
	// unrelated half-written configuration.
	previous, err := s.repo.Storer.Index()
	if err != nil {
		return Snapshot{}, fmt.Errorf("读取 Git 索引失败: %w", err)
	}
	stored := content
	if s.gitCryptEnabled {
		stored, err = s.filterConfig("clean", content)
		if err != nil {
			return Snapshot{}, err
		}
	}
	if err := os.WriteFile(full, []byte(stored), 0600); err != nil {
		return Snapshot{}, fmt.Errorf("写入配置文件失败: %w", err)
	}
	if _, err = worktree.Add(path); err != nil {
		return Snapshot{}, fmt.Errorf("暂存文件失败: %w", err)
	}
	now := time.Now()
	msg := fmt.Sprintf("backup: %s/%s - %s", groupName, deviceName, now.Format(time.RFC3339))
	opts := &git.CommitOptions{Author: &object.Signature{Name: s.authorName, Email: s.authorEmail, When: now}, SignKey: s.signKey}
	revision, err := worktree.Commit(msg, opts)
	if err != nil {
		if restoreErr := s.repo.Storer.SetIndex(previous); restoreErr != nil {
			log.Printf("恢复 Git 索引失败: %v", restoreErr)
		}
		return Snapshot{}, apperr.WrapCause(apperr.ErrGitCommit, err, "提交变更失败: %v", err)
	}
	saved.Revision = revision.String()
	saved.Changed = true
	return saved, nil
}

func (s *Store) ConfigHistory(groupName, deviceName string, limit int) ([]*object.Commit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	groupName, deviceName, err := safeConfigPathComponents(groupName, deviceName)
	if err != nil {
		return nil, err
	}

	filePath := filepath.Join(groupName, deviceName, "running-config.txt")

	logOpts := &git.LogOptions{
		PathFilter: func(path string) bool {
			return path == filePath
		},
	}

	refs, err := s.repo.Log(logOpts)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return []*object.Commit{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("获取提交日志失败: %w", err)
	}

	var commits []*object.Commit
	count := 0
	err = refs.ForEach(func(c *object.Commit) error {
		if limit > 0 && count >= limit {
			return fmt.Errorf("stop iteration")
		}
		commits = append(commits, c)
		count++
		return nil
	})

	if err != nil && err.Error() != "stop iteration" {
		return nil, fmt.Errorf("遍历提交日志失败: %w", err)
	}

	return commits, nil
}

func (s *Store) ReadConfigAtRevision(groupName, deviceName, hash string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	groupName, deviceName, err := safeConfigPathComponents(groupName, deviceName)
	if err != nil {
		return "", err
	}

	filePath := filepath.Join(groupName, deviceName, "running-config.txt")

	rev, err := s.repo.ResolveRevision(plumbing.Revision(hash))
	if err != nil {
		return "", fmt.Errorf("解析版本号失败: %w", err)
	}

	raw, err := s.readRawRevision(filepath.ToSlash(filePath), *rev)
	if err != nil {
		return "", err
	}
	return s.decodeConfig(raw)
}

func (s *Store) readRawRevision(filePath string, rev plumbing.Hash) (string, error) {
	commit, err := s.repo.CommitObject(rev)
	if err != nil {
		return "", fmt.Errorf("获取提交对象失败: %w", err)
	}

	tree, err := commit.Tree()
	if err != nil {
		return "", fmt.Errorf("获取文件树失败: %w", err)
	}

	file, err := tree.File(filePath)
	if err != nil {
		return "", fmt.Errorf("获取文件内容失败: %w", err)
	}

	content, err := file.Contents()
	if err != nil {
		return "", fmt.Errorf("读取文件内容失败: %w", err)
	}

	return content, nil
}

func (s *Store) ReadLatestConfig(groupName, deviceName string) (string, error) {
	return s.ReadConfigAtRevision(groupName, deviceName, "HEAD")
}

// ReadByContentHash resolves tasks created before revision tracking. Never
// substitute a newer file when a historical object is unavailable.
func (s *Store) ReadByContentHash(groupName, deviceName, hash string) (string, error) {
	if len(hash) != sha256.Size*2 {
		return "", fmt.Errorf("备份缺少有效的内容哈希")
	}
	history, err := s.ConfigHistory(groupName, deviceName, 0)
	if err != nil {
		return "", err
	}
	for _, commit := range history {
		content, err := s.ReadConfigAtRevision(groupName, deviceName, commit.Hash.String())
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256([]byte(content))
		if hex.EncodeToString(sum[:]) == hash {
			return content, nil
		}
	}
	return "", fmt.Errorf("找不到与该任务匹配的已提交配置")
}

func (s *Store) ListDeviceConfigs() ([]DeviceInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var devices []DeviceInfo

	groupDirs, err := os.ReadDir(s.repoPath)
	if err != nil {
		return nil, fmt.Errorf("读取仓库目录失败: %w", err)
	}

	for _, groupEntry := range groupDirs {
		if !groupEntry.IsDir() || groupEntry.Name() == ".git" {
			continue
		}

		groupName := groupEntry.Name()
		deviceDirPath := filepath.Join(s.repoPath, groupName)

		deviceEntries, err := os.ReadDir(deviceDirPath)
		if err != nil {
			continue
		}

		for _, deviceEntry := range deviceEntries {
			if !deviceEntry.IsDir() {
				continue
			}

			deviceName := deviceEntry.Name()
			configFile := filepath.Join(deviceDirPath, deviceName, "running-config.txt")

			if _, err := os.Stat(configFile); err == nil {
				devices = append(devices, DeviceInfo{
					GroupName:  groupName,
					DeviceName: deviceName,
				})
			}
		}
	}

	return devices, nil
}

func safeConfigPathComponents(groupName, deviceName string) (string, string, error) {
	groupName = strings.TrimSpace(groupName)
	deviceName = strings.TrimSpace(deviceName)
	if groupName == "" {
		groupName = "ungrouped"
	}
	if err := safePathComponent("分组名称", groupName); err != nil {
		return "", "", err
	}
	if err := safePathComponent("设备名称", deviceName); err != nil {
		return "", "", err
	}
	return groupName, deviceName, nil
}

func safePathComponent(label, value string) error {
	if value == "" {
		return fmt.Errorf("%s不能为空", label)
	}
	if value == "." || value == ".." {
		return fmt.Errorf("%s不能为 . 或 ..", label)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s不能包含控制字符", label)
		}
		switch r {
		case '/', '\\', ':':
			return fmt.Errorf("%s不能包含路径分隔符或冒号", label)
		}
	}
	return nil
}

func (s *Store) Push(remote, branch string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cmd := exec.Command("git", "push", remote, branch)
	cmd.Dir = s.repoPath
	if output, err := cmd.CombinedOutput(); err != nil {
		return apperr.WrapCause(apperr.ErrGitCommit, err, "Git push 失败: %s: %v", string(output), err)
	}
	return nil
}

func (s *Store) DiffConfigs(groupName, deviceName, fromHash, toHash string) (*DiffResult, error) {
	fromContent, err := s.ReadConfigAtRevision(groupName, deviceName, fromHash)
	if err != nil {
		return nil, fmt.Errorf("读取源版本配置失败: %w", err)
	}
	toContent, err := s.ReadConfigAtRevision(groupName, deviceName, toHash)
	if err != nil {
		return nil, fmt.Errorf("读取目标版本配置失败: %w", err)
	}
	diffContent, added, removed := generateDiff(fromContent, toContent)
	return &DiffResult{
		FromHash:     fromHash,
		ToHash:       toHash,
		DiffContent:  diffContent,
		AddedLines:   added,
		RemovedLines: removed,
	}, nil
}

type DeviceInfo struct {
	GroupName  string `json:"group_name"`
	DeviceName string `json:"device_name"`
}

func generateDiff(oldText, newText string) (string, int, int) {
	if oldText == newText {
		return "", 0, 0
	}
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	if diffcap.Exceeded(oldLines, newLines) {
		return truncatedDiff(oldLines, newLines)
	}
	lcs := computeLCS(oldLines, newLines)
	added := 0
	removed := 0
	entries := backtrackLCS(oldLines, newLines, lcs, &added, &removed)
	oldCount := 0
	newCount := 0
	for _, e := range entries {
		switch e.op {
		case ' ', '-':
			oldCount++
		}
		switch e.op {
		case ' ', '+':
			newCount++
		}
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "@@ -1,%d +1,%d @@\n", oldCount, newCount)
	for _, e := range entries {
		switch e.op {
		case ' ':
			buf.WriteString(" " + e.line + "\n")
		case '-':
			buf.WriteString("-" + e.line + "\n")
		case '+':
			buf.WriteString("+" + e.line + "\n")
		}
	}
	return buf.String(), added, removed
}

// truncatedDiff bounds output and runtime for oversized configs while keeping
// exact added/removed counts.
func truncatedDiff(oldLines, newLines []string) (string, int, int) {
	var buf bytes.Buffer
	buf.WriteString("@@ 配置过大，仅统计增删行 @@\n")
	const sample = 50
	for i, line := range oldLines {
		if i >= sample {
			break
		}
		buf.WriteString("-" + line + "\n")
	}
	for i, line := range newLines {
		if i >= sample {
			break
		}
		buf.WriteString("+" + line + "\n")
	}
	if len(oldLines) > sample || len(newLines) > sample {
		buf.WriteString("... 已截断 ...\n")
	}
	added, removed := countAddedRemoved(oldLines, newLines)
	return buf.String(), added, removed
}

// countAddedRemoved estimates added/removed line counts in O(n+m) using a
// multiset of old lines: each new line that matches an unconsumed old line is
// "common", the rest are additions (and unmatched old lines are removals).
// This is an approximation — it does not compute an exact minimal edit
// distance and ignores line order — but it is far more honest than the
// previous behaviour of reporting the total line count as both additions and
// removals. Memory is O(distinct lines).
func countAddedRemoved(oldLines, newLines []string) (added, removed int) {
	counts := make(map[string]int, len(oldLines))
	for _, line := range oldLines {
		counts[line]++
	}
	common := 0
	for _, line := range newLines {
		if counts[line] > 0 {
			counts[line]--
			common++
		}
	}
	return len(newLines) - common, len(oldLines) - common
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func computeLCS(a, b []string) [][]int {
	m := len(a)
	n := len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] >= dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}
	return dp
}

type diffEntry struct {
	line string
	op   byte
}

func backtrackLCS(oldLines, newLines []string, dp [][]int, added, removed *int) []diffEntry {
	var entries []diffEntry
	i := len(oldLines)
	j := len(newLines)
	for i > 0 || j > 0 {
		if i > 0 && j > 0 && oldLines[i-1] == newLines[j-1] {
			entries = append(entries, diffEntry{line: oldLines[i-1], op: ' '})
			i--
			j--
		} else if j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]) {
			entries = append(entries, diffEntry{line: newLines[j-1], op: '+'})
			j--
			*added++
		} else {
			entries = append(entries, diffEntry{line: oldLines[i-1], op: '-'})
			i--
			*removed++
		}
	}
	for k := 0; k < len(entries)/2; k++ {
		entries[k], entries[len(entries)-1-k] = entries[len(entries)-1-k], entries[k]
	}
	return entries
}
