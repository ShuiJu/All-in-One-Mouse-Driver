package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	createNoWindow     = 0x08000000
	processSynchronize = 0x00100000
)

var (
	kernel32DLL           = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess       = kernel32DLL.NewProc("OpenProcess")
	procWaitForSingleObj  = kernel32DLL.NewProc("WaitForSingleObject")
	procCloseHandle       = kernel32DLL.NewProc("CloseHandle")
)

// DownloadAndStage downloads info.DownloadURL to a temporary file next to
// currentExe, verifies size/PE header/SHA-256, and runs a version preflight.
func DownloadAndStage(ctx context.Context, c *Client, info ReleaseInfo, currentExe string, onProgress func(done, total int64)) (string, error) {
	if err := c.validateURL(info.DownloadURL, true); err != nil {
		return "", err
	}
	dir := filepath.Dir(currentExe)
	stagedPath := filepath.Join(dir, fmt.Sprintf("MouseHub.update.%d.exe", os.Getpid()))
	f, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0700)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("当前目录无写入权限，请移至可写目录后重试")
		}
		return "", fmt.Errorf("无法创建临时更新文件：%w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
			_ = os.Remove(stagedPath)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "MouseHub-Updater")

	hc := c.httpClient(5*time.Minute, true)
	defer hc.CloseIdleConnections()
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新失败（HTTP %d）", resp.StatusCode)
	}

	total := info.Size
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var written, lastReport int64
	lastPct := int64(-1)
	var header [2]byte
	headerLen := 0
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > MaxDownloadBytes {
				return "", fmt.Errorf("更新文件超过大小限制（100 MiB）")
			}
			for headerLen < 2 && headerLen < n {
				header[headerLen] = buf[headerLen]
				headerLen++
			}
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return "", fmt.Errorf("写入更新文件失败：%w", wErr)
			}
			_, _ = hasher.Write(buf[:n])
			if onProgress != nil {
				pct := int64(-1)
				if total > 0 {
					pct = written * 100 / total
				}
				if pct != lastPct || written-lastReport >= 64*1024 {
					lastPct = pct
					lastReport = written
					onProgress(written, total)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("读取更新数据失败：%w", readErr)
		}
	}
	if onProgress != nil {
		onProgress(written, total)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("保存更新文件失败：%w", err)
	}
	if headerLen < 2 || header[0] != 'M' || header[1] != 'Z' {
		return "", fmt.Errorf("下载文件不是有效的 Windows 可执行文件")
	}
	if info.Size > 0 && written != info.Size {
		return "", fmt.Errorf("下载文件大小不匹配（得到 %d，预期 %d）", written, info.Size)
	}
	if info.SHA256 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, info.SHA256) {
			return "", fmt.Errorf("SHA-256 校验失败，已放弃安装")
		}
	}
	verify := verifyBinaryVersion
	if c != nil && c.VerifyBinary != nil {
		verify = c.VerifyBinary
	}
	if err := verify(stagedPath, info.Tag); err != nil {
		return "", err
	}
	keep = true
	return stagedPath, nil
}

func verifyBinaryVersion(path, wantTag string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("新版本预检失败：%w", err)
	}
	got := strings.TrimSpace(string(out))
	if got != wantTag {
		return fmt.Errorf("新版本预检版本不符（得到 %q，预期 %q）", got, wantTag)
	}
	return nil
}

// swapExecutable atomically moves currentExe to backupPath and stagedPath to currentExe,
// rolling back if the second rename fails.
func swapExecutable(currentExe, stagedPath, backupPath string) error {
	if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("无法清理旧版本备份：%w", err)
	}
	if err := os.Rename(currentExe, backupPath); err != nil {
		return fmt.Errorf("无法备份当前程序：%w", err)
	}
	if err := os.Rename(stagedPath, currentExe); err != nil {
		_ = os.Rename(backupPath, currentExe)
		return fmt.Errorf("无法替换当前程序：%w", err)
	}
	return nil
}

// ReplaceAndLaunch replaces currentExe with stagedPath and launches the new
// executable with handoff flags so it waits for this PID and cleans up .old.
func ReplaceAndLaunch(currentExe, stagedPath string, extraArgs []string) error {
	backupPath := currentExe + ".old"
	if err := swapExecutable(currentExe, stagedPath, backupPath); err != nil {
		return err
	}
	args := make([]string, 0, len(extraArgs)+4)
	args = append(args, extraArgs...)
	args = append(args, "--update-wait-pid", strconv.Itoa(os.Getpid()), "--update-cleanup", backupPath)
	cmd := exec.Command(currentExe, args...)
	cmd.Dir = filepath.Dir(currentExe)
	if err := cmd.Start(); err != nil {
		_ = os.Rename(currentExe, stagedPath)
		_ = os.Rename(backupPath, currentExe)
		return fmt.Errorf("新版本启动失败，已回滚：%w", err)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

// WaitForProcessExit blocks until pid exits or timeout expires.
func WaitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	h, _, _ := procOpenProcess.Call(processSynchronize, 0, uintptr(uint32(pid)))
	if h == 0 {
		return
	}
	defer procCloseHandle.Call(h)
	ms := uint32(0)
	if timeout > 0 {
		ms = uint32(timeout / time.Millisecond)
	}
	procWaitForSingleObj.Call(h, uintptr(ms))
}

// CleanupOldBinary deletes a backup executable only if its path ends with .old.
func CleanupOldBinary(path string) {
	clean := filepath.Clean(path)
	if !strings.HasSuffix(strings.ToLower(clean), ".old") {
		return
	}
	for range 20 {
		err := os.Remove(clean)
		if err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
