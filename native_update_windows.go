package main

import (
	"context"
	"fmt"
	"os"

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
	phase   updatePhase
	info    *updater.ReleaseInfo
	done    int64
	total   int64
	message string
	launch  bool
}

type uiUpdateState struct {
	phase       updatePhase
	latest      *updater.ReleaseInfo
	statusText  string
	checkedOnce bool
	dataArg     string
	notices     chan uiUpdateNotice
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

func (u *nativeUI) sendUpdateNotice(n uiUpdateNotice) {
	if u.upd.notices == nil {
		return
	}
	if n.phase == updateDownloading {
		// Drop stale progress updates instead of blocking the worker goroutine.
		select {
		case u.upd.notices <- n:
		default:
			return
		}
	} else {
		select {
		case u.upd.notices <- n:
		default:
			select {
			case <-u.upd.notices:
			default:
			}
			u.upd.notices <- n
		}
	}
	if u.hwnd != 0 {
		winPost.Call(u.hwnd, appUpdateNotice, 0, 0)
	}
}

func (u *nativeUI) maybeAutoCheckUpdate() {
	if qaMode || !u.visible || u.upd.checkedOnce {
		return
	}
	switch u.upd.phase {
	case updateChecking, updateDownloading, updateInstalling:
		return
	}
	u.startCheckUpdate()
}

func (u *nativeUI) startCheckUpdate() {
	if qaMode {
		u.upd.phase = updateError
		u.upd.statusText = "UI 验证模式不联网检查"
		u.layout()
		return
	}
	switch u.upd.phase {
	case updateChecking, updateDownloading, updateInstalling:
		return
	}
	u.upd.checkedOnce = true
	u.upd.phase = updateChecking
	u.upd.statusText = "正在检查更新…"
	u.layout()

	go func() {
		info, hasUpdate, err := (&updater.Client{}).CheckLatest(context.Background(), appVersion)
		switch {
		case err != nil:
			u.sendUpdateNotice(uiUpdateNotice{phase: updateError, message: err.Error()})
		case hasUpdate && info != nil:
			u.sendUpdateNotice(uiUpdateNotice{phase: updateAvailable, info: info})
		default:
			u.sendUpdateNotice(uiUpdateNotice{phase: updateUpToDate})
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
		u.upd.statusText = "UI 验证模式不执行更新"
		u.layout()
		return
	}
	if u.upd.latest == nil || u.upd.phase == updateDownloading || u.upd.phase == updateInstalling || u.busy {
		return
	}
	if u.dirty {
		u.fail(fmt.Errorf("请先保存或重置更改后再更新"))
		return
	}
	info := *u.upd.latest
	dataArg := u.upd.dataArg
	u.upd.phase = updateDownloading
	u.upd.statusText = fmt.Sprintf("正在下载 %s…", info.Tag)
	u.layout()

	go func() {
		exe, err := os.Executable()
		if err != nil {
			u.sendUpdateNotice(uiUpdateNotice{phase: updateError, message: "无法定位当前程序：" + err.Error()})
			return
		}
		staged, err := updater.DownloadAndStage(context.Background(), &updater.Client{}, info, exe, func(done, total int64) {
			u.sendUpdateNotice(uiUpdateNotice{phase: updateDownloading, done: done, total: total})
		})
		if err != nil {
			u.sendUpdateNotice(uiUpdateNotice{phase: updateError, message: err.Error()})
			return
		}
		u.sendUpdateNotice(uiUpdateNotice{phase: updateInstalling, message: "正在校验并替换…"})
		var extraArgs []string
		if dataArg != "" {
			extraArgs = []string{"--data", dataArg}
		}
		if err := updater.ReplaceAndLaunch(exe, staged, extraArgs); err != nil {
			_ = os.Remove(staged)
			u.sendUpdateNotice(uiUpdateNotice{phase: updateError, message: err.Error()})
			return
		}
		u.sendUpdateNotice(uiUpdateNotice{phase: updateInstalling, launch: true, message: "正在重启新版本…"})
	}()
}

func (u *nativeUI) onUpdateNotice() {
	if u.upd.notices == nil {
		return
	}
	shouldLaunch := false
	for {
		select {
		case n := <-u.upd.notices:
			switch n.phase {
			case updateAvailable:
				u.upd.phase = updateAvailable
				u.upd.latest = n.info
				u.upd.statusText = fmt.Sprintf("发现新版本 %s", n.info.Tag)
			case updateUpToDate:
				u.upd.phase = updateUpToDate
				u.upd.latest = nil
				u.upd.statusText = "已是最新版本"
			case updateDownloading:
				if u.upd.phase != updateInstalling {
					u.upd.phase = updateDownloading
					tag := ""
					if u.upd.latest != nil {
						tag = u.upd.latest.Tag
					}
					if n.total > 0 {
						pct := min(int64(100), n.done*100/n.total)
						u.upd.statusText = fmt.Sprintf("正在下载 %s (%d%%)…", tag, pct)
					} else {
						u.upd.statusText = fmt.Sprintf("正在下载 %s…", tag)
					}
				}
			case updateInstalling:
				u.upd.phase = updateInstalling
				u.upd.statusText = n.message
				if n.launch {
					shouldLaunch = true
				}
			case updateError:
				u.upd.phase = updateError
				u.upd.statusText = n.message
				if u.upd.statusText == "" {
					u.upd.statusText = "检查更新失败"
				}
			}
		default:
			if shouldLaunch {
				u.quit()
				return
			}
			if u.visible {
				u.layout()
			}
			return
		}
	}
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
