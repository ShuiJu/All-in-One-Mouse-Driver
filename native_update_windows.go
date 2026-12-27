package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"mousehub/internal/updater"
)

const appUpdateNotice = wmApp + 10

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateAvailable
	updateUpToDate
	updateDownloading
	updateInstalling
	updateError
)

type uiUpdateNotice struct {
	phase       updatePhase
	info        *updater.ReleaseInfo
	done        int64
	total       int64
	message     string
	exe, staged string
}

type uiUpdateState struct {
	phase       updatePhase
	latest      *updater.ReleaseInfo
	statusText  string
	checkedOnce bool
	task        *uiUpdateTask
	client      updater.Client
	workers     sync.WaitGroup
	handoff     bool
}

type uiUpdateSceneText struct {
	statusText  string
	buttonText  string
	badgeText   string
	hasUpdate   bool
	buttonStyle uiStyle
	buttonOn    bool
}

func (u *nativeUI) updateAvailable() bool {
	return u.upd.latest != nil && (u.upd.phase == updateAvailable || u.upd.phase == updateDownloading || u.upd.phase == updateInstalling)
}

// Each request owns its mailbox. A delayed window message can only drain
// the current request, and a terminal result supersedes any unread progress.
type uiUpdateTask struct {
	ctx     context.Context
	cancel  context.CancelFunc
	hwnd    uintptr
	mu      sync.Mutex
	pending uiUpdateNotice
}

func (n uiUpdateNotice) discard() {
	if n.staged != "" {
		if err := os.Remove(n.staged); err != nil && !os.IsNotExist(err) {
			log.Printf("Remove staged update: %v", err)
		}
	}
}

func (t *uiUpdateTask) send(n uiUpdateNotice) {
	t.mu.Lock()
	if t.ctx.Err() != nil {
		t.mu.Unlock()
		n.discard()
		return
	}
	post := t.pending.phase == updateIdle
	t.pending = n
	t.mu.Unlock()
	if post && t.hwnd != 0 {
		winPost.Call(t.hwnd, appUpdateNotice, 0, 0)
	}
}

func (t *uiUpdateTask) take() uiUpdateNotice {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.pending
	t.pending = uiUpdateNotice{}
	return n
}

func (u *nativeUI) beginUpdate(phase updatePhase, status string) *uiUpdateTask {
	ctx, cancel := context.WithCancel(context.Background())
	task := &uiUpdateTask{ctx: ctx, cancel: cancel, hwnd: u.hwnd}
	u.upd.task, u.upd.phase, u.upd.statusText = task, phase, status
	u.upd.workers.Add(1)
	u.layout()
	return task
}

func (u *nativeUI) cancelUpdate() {
	t := u.upd.task
	if t == nil {
		return
	}
	u.upd.task = nil
	t.cancel()
	// Either this drains the staged file or the canceled sender removes it.
	t.take().discard()
	u.upd.statusText = ""
	u.upd.phase = updateIdle
	if u.upd.latest != nil {
		u.upd.phase = updateAvailable
	}
}

func (u *nativeUI) stopUpdates() {
	u.foregroundActive = false
	u.cancelUpdate()
}

func (u *nativeUI) maybeAutoCheckUpdate() {
	if qaMode || !u.visible || !u.foregroundActive || u.upd.checkedOnce {
		return
	}
	u.startCheckUpdate()
}

func (u *nativeUI) startCheckUpdate() {
	if qaMode {
		u.upd.phase = updateError
		u.upd.statusText = "测试模式下不检查更新"
		u.layout()
		return
	}
	if !u.visible || !u.foregroundActive || u.upd.task != nil || u.upd.phase == updateInstalling {
		return
	}
	u.upd.checkedOnce = true
	task := u.beginUpdate(updateChecking, "正在检查更新…")
	go func() {
		defer u.upd.workers.Done()
		info, hasUpdate, err := u.upd.client.CheckLatest(task.ctx, appVersion)
		switch {
		case err != nil:
			log.Printf("Check for updates: %v", err)
			task.send(uiUpdateNotice{phase: updateError, message: "无法检查更新，请稍后重试"})
		case hasUpdate && info != nil:
			task.send(uiUpdateNotice{phase: updateAvailable, info: info})
		default:
			task.send(uiUpdateNotice{phase: updateUpToDate})
		}
	}()
}

func (u *nativeUI) onUpdateButton() {
	if u.updateAvailable() {
		u.startInstallUpdate()
		return
	}
	u.startCheckUpdate()
}

func (u *nativeUI) startInstallUpdate() {
	if qaMode {
		u.upd.statusText = "测试模式下不安装更新"
		u.layout()
		return
	}
	if !u.visible || !u.foregroundActive || u.upd.latest == nil || u.upd.phase != updateAvailable || u.busy {
		return
	}
	if u.dirty {
		u.fail(fmt.Errorf("请先保存或重置更改"))
		return
	}
	info := *u.upd.latest
	task := u.beginUpdate(updateDownloading, fmt.Sprintf("正在下载 %s…", info.Tag))
	go func() {
		defer u.upd.workers.Done()
		exe, err := os.Executable()
		if err != nil {
			log.Printf("Locate executable: %v", err)
			task.send(uiUpdateNotice{phase: updateError, message: "找不到当前程序，请重启后再更新"})
			return
		}
		staged, err := updater.DownloadAndStage(task.ctx, &u.upd.client, info, exe, func(done, total int64) {
			task.send(uiUpdateNotice{phase: updateDownloading, done: done, total: total})
		})
		if err != nil {
			log.Printf("Stage update: %v", err)
			task.send(uiUpdateNotice{phase: updateError, message: "更新文件下载或验证失败，请重试"})
			return
		}
		task.send(uiUpdateNotice{phase: updateInstalling, exe: exe, staged: staged})
	}()
}

func (u *nativeUI) onUpdateNotice() {
	task := u.upd.task
	if task == nil {
		return
	}
	if !u.visible || !u.foregroundActive {
		u.cancelUpdate()
		return
	}
	n := task.take()
	if n.phase == updateIdle {
		return
	}
	if n.phase != updateDownloading {
		task.cancel()
		u.upd.task = nil
	}
	switch n.phase {
	case updateAvailable:
		u.upd.phase, u.upd.latest = updateAvailable, n.info
		u.upd.statusText = fmt.Sprintf("发现新版本 %s", n.info.Tag)
	case updateUpToDate:
		u.upd.phase, u.upd.latest = updateUpToDate, nil
		u.upd.statusText = "已是最新版本"
	case updateDownloading:
		if n.total > 0 {
			pct := min(int64(100), n.done*100/n.total)
			u.upd.statusText = fmt.Sprintf("正在下载 %s (%d%%)…", u.upd.latest.Tag, pct)
		}
	case updateInstalling:
		u.installUpdate(n, updater.ReplaceAndLaunch)
		return
	case updateError:
		u.upd.phase, u.upd.statusText = updateError, n.message
	}
	u.layout()
}

// Commit on the UI thread. Edits or work may have started during download.
func (u *nativeUI) installUpdate(n uiUpdateNotice, replace func(string, string, []string) error) {
	if u.busy || u.dirty {
		n.discard()
		u.upd.phase = updateAvailable
		u.fail(fmt.Errorf("请完成当前操作并保存更改后再更新"))
		u.layout()
		return
	}
	// Reuse the config lock for native EDITs, shortcuts and hit targets.
	u.upd.phase, u.upd.statusText = updateInstalling, "正在安装更新…"
	u.busy = true
	u.layout()
	if err := replace(n.exe, n.staged, []string{"--data", u.data}); err != nil {
		n.discard()
		log.Printf("Install update: %v", err)
		u.busy = false
		u.upd.phase, u.upd.statusText = updateError, "安装失败，请检查程序目录的写入权限"
		u.layout()
		return
	}
	u.upd.handoff = true
	u.quit()
}

func (u *nativeUI) refreshUpdateSceneText() {
	t := &u.text.upd
	t.hasUpdate = u.updateAvailable()
	if t.hasUpdate {
		t.badgeText = "有新版本"
	} else {
		t.badgeText = ""
	}
	switch u.upd.phase {
	case updateChecking:
		t.statusText = "正在检查更新…"
		t.buttonText = "正在检查…"
		t.buttonStyle = uiNormal
		t.buttonOn = false
	case updateDownloading, updateInstalling:
		t.statusText = u.upd.statusText
		if t.statusText == "" {
			t.statusText = "正在更新…"
		}
		t.buttonText = "正在更新…"
		t.buttonStyle = uiPrimary
		t.buttonOn = false
	case updateAvailable:
		tag := ""
		if u.upd.latest != nil {
			tag = u.upd.latest.Tag
		}
		t.statusText = fmt.Sprintf("发现新版本 %s", tag)
		t.buttonText = fmt.Sprintf("更新至 %s", tag)
		t.buttonStyle = uiPrimary
		t.buttonOn = !u.busy
	case updateUpToDate:
		t.statusText = "已是最新版本"
		t.buttonText = "检查更新"
		t.buttonStyle = uiNormal
		t.buttonOn = !u.busy
	case updateError:
		t.statusText = u.upd.statusText
		if t.statusText == "" {
			t.statusText = "检查更新失败"
		}
		t.buttonText = "检查更新"
		t.buttonStyle = uiNormal
		t.buttonOn = !u.busy
	default:
		t.statusText = "未检查"
		t.buttonText = "检查更新"
		t.buttonStyle = uiNormal
		t.buttonOn = !u.busy
	}
}
