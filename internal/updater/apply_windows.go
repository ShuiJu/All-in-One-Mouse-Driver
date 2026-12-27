package updater

import (
	"context"
	"crypto/sha256"
	"debug/pe"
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

const createNoWindow = 0x08000000

// DownloadAndStage downloads info.DownloadURL to a temporary file next to
// currentExe, verifies size/PE header/SHA-256, and runs a version preflight.
func DownloadAndStage(ctx context.Context, c *Client, info ReleaseInfo, currentExe string, onProgress func(done, total int64)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if info.AssetName != assetName(info.Tag) {
		return "", fmt.Errorf("更新文件名不匹配")
	}
	if !sha256HexRe.MatchString(info.SHA256) {
		return "", fmt.Errorf("更新文件缺少有效的 SHA-256 摘要")
	}
	if err := c.validateURL(info.DownloadURL, true); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(currentExe), "MouseHub.update.*.exe")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("当前目录无写入权限，请移至可写目录后重试")
		}
		return "", fmt.Errorf("无法创建临时更新文件：%w", err)
	}
	stagedPath := f.Name()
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
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > MaxDownloadBytes {
				return "", fmt.Errorf("更新文件超过大小限制（100 MiB）")
			}
			headerLen += copy(header[headerLen:], buf[:n])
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
	if headerLen < 2 || header[0] != 'M' || header[1] != 'Z' {
		return "", fmt.Errorf("下载文件不是有效的 Windows 可执行文件")
	}
	if info.Size > 0 && written != info.Size {
		return "", fmt.Errorf("下载文件大小不匹配（得到 %d，预期 %d）", written, info.Size)
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); !strings.EqualFold(got, info.SHA256) {
		return "", fmt.Errorf("SHA-256 校验失败，已放弃安装")
	}
	if err := validateExecutable(f, written); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("保存更新文件失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c != nil && c.VerifyBinary != nil {
		err = c.VerifyBinary(stagedPath, info.Tag)
	} else {
		err = verifyBinaryVersion(ctx, stagedPath, info.Tag)
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	keep = true
	return stagedPath, nil
}

func validateExecutable(r io.ReaderAt, size int64) error {
	image, err := pe.NewFile(r)
	if err != nil {
		return fmt.Errorf("无效的 PE 文件：%w", err)
	}
	h, ok := image.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
		image.Characteristics&(pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_DLL) != pe.IMAGE_FILE_EXECUTABLE_IMAGE {
		return fmt.Errorf("更新文件不是 AMD64 Windows 可执行程序")
	}
	// debug/pe parses section headers without reading the section contents.
	var entry bool
	for _, s := range image.Sections {
		if s.Size > 0 && int64(s.Offset)+int64(s.Size) > size {
			return fmt.Errorf("PE 节数据不完整")
		}
		if s.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE != 0 && s.Offset != 0 &&
			h.AddressOfEntryPoint >= s.VirtualAddress && h.AddressOfEntryPoint-s.VirtualAddress < s.Size {
			entry = true
		}
	}
	if !entry {
		return fmt.Errorf("PE 文件缺少有效的程序入口")
	}
	return nil
}

func verifyBinaryVersion(parent context.Context, path, wantTag string) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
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

// MoveFile (unlike os.Rename on Windows) never overwrites a recovery copy.
func swapExecutable(currentExe, stagedPath, backupPath string) error {
	if err := syscall.Rename(currentExe, backupPath); err != nil {
		return fmt.Errorf("无法备份当前程序至 %s：%w", backupPath, err)
	}
	if err := syscall.Rename(stagedPath, currentExe); err != nil {
		return restoreBackup(currentExe, backupPath, fmt.Errorf("无法替换当前程序：%w", err))
	}
	return nil
}

func restoreBackup(currentExe, backupPath string, cause error) error {
	if err := syscall.Rename(backupPath, currentExe); err != nil {
		return fmt.Errorf("%w；回滚失败，请检查备份 %s：%w", cause, backupPath, err)
	}
	return fmt.Errorf("%w；已回滚", cause)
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
		cause := fmt.Errorf("新版本启动失败：%w", err)
		if moveErr := syscall.Rename(currentExe, stagedPath); moveErr != nil {
			return fmt.Errorf("%w；回滚失败，无法移走新版本，备份位于 %s：%w", cause, backupPath, moveErr)
		}
		return restoreBackup(currentExe, backupPath, cause)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

// WaitForProcessExit succeeds only when the previous process is gone.
func WaitForProcessExit(pid int, timeout time.Duration) error {
	if pid <= 0 || pid > 1<<32-1 {
		return fmt.Errorf("无效的旧版本进程 ID：%d", pid)
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	const invalidParameter = syscall.Errno(87) // PID already gone before OpenProcess.
	if errors.Is(err, invalidParameter) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法打开旧版本进程 %d：%w", pid, err)
	}
	defer syscall.CloseHandle(h)
	ms := min(max(timeout.Milliseconds(), 0), 1<<32-2) // Never pass INFINITE.
	result, err := syscall.WaitForSingleObject(h, uint32(ms))
	if err != nil {
		return fmt.Errorf("等待旧版本进程 %d 失败：%w", pid, err)
	}
	switch result {
	case syscall.WAIT_OBJECT_0:
		return nil
	case syscall.WAIT_TIMEOUT:
		return fmt.Errorf("等待旧版本进程 %d 退出超时：%w", pid, context.DeadlineExceeded)
	default:
		return fmt.Errorf("等待旧版本进程 %d 返回异常状态：%#x", pid, result)
	}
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
