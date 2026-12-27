package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"mousehub/internal/hub"
	"mousehub/internal/lamzu"
	"mousehub/internal/platform"
	"mousehub/internal/updater"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const appVersion = "V0.2.5"

func main() {
	runtime.LockOSThread()
	probe := flag.Bool("probe", false, "Read device identities and supported status/settings without applying settings")
	version := flag.Bool("version", false, "Print the Mouse Hub version and exit")
	dataArg := flag.String("data", "", "Portable data directory")
	hidden := flag.Bool("hidden", false, "Start in the system tray")
	dialogFile := flag.String("file-dialog", "", "Internal native file-picker request")
	qa := flag.Bool("qa", false, "Isolated UI verification without device writes")
	qaAllBrands := flag.Bool("qa-all-brands", false, "Include every supported brand in isolated UI verification")
	lamzuDump12 := flag.Bool("diagnostic-lamzu-dump12", false, "Diagnostic: log LAMZU packet prefixes during profile writes")
	goMetricsPath := flag.String("diagnostic-go-metrics", "", "Diagnostic: write Go heap metrics to this JSON file")
	updateWaitPID := flag.Int("update-wait-pid", 0, "Internal: wait for previous process PID to exit")
	updateCleanup := flag.String("update-cleanup", "", "Internal: delete previous .old executable")
	flag.Parse()
	if *version {
		fmt.Fprintln(commandOutput(), appVersion)
		return
	}
	qaMode = *qa
	lamzu.SetPacketDumpDiagnostics(*lamzuDump12)
	if *dialogFile != "" {
		runFileDialog(*dialogFile)
		return
	}
	if *probe {
		conflicts := platform.LegacyProcesses()
		devices, err := (hub.WindowsHardware{}).Probe(conflicts)
		payload := map[string]any{"version": appVersion, "devices": devices, "conflicts": conflicts}
		if err != nil {
			payload["error"] = err.Error()
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Fprintln(commandOutput(), string(b))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		message(err.Error())
		return
	}
	data, err := resolveDataDirectory(exe, *dataArg, qaMode)
	if err != nil {
		message(err.Error())
		return
	}
	if *updateWaitPID != 0 {
		if err := updater.WaitForProcessExit(*updateWaitPID, 15*time.Second); err != nil {
			message("无法确认旧版本已退出。请关闭 Mouse Hub 后重新打开。\n旧版本备份已保留。")
			return
		}
	}
	instance := singleInstance()
	if instance == 0 {
		return
	}
	defer func() {
		if instance != 0 {
			syscall.CloseHandle(instance)
		}
	}()
	if err := os.MkdirAll(data, 0700); err != nil {
		message(err.Error())
		return
	}
	logger, err := os.OpenFile(filepath.Join(data, "mousehub.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		defer logger.Close()
		log.SetOutput(logger)
	}
	stopGoMetrics := startGoMetrics(*goMetricsPath)
	defer stopGoMetrics()
	var hardware hub.Hardware = hub.WindowsHardware{}
	foreground := platform.ForegroundProcessName
	if qaMode {
		hardware = readOnlyHardware{allBrands: *qaAllBrands}
		foreground = func() (string, error) { return "mousehub.exe", nil }
	}
	engine, err := hub.NewEngine(filepath.Join(data, "config.json"), hardware, foreground, legacyProcesses)
	if err != nil {
		message("配置读取失败，原文件已保留：\n" + err.Error())
		return
	}
	ui, err := newNativeUI(engine, data)
	if err != nil {
		message(err.Error())
		return
	}
	defer ui.cleanup()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.SetNotify(ui.notify)
	engine.SetVisible(!*hidden)
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.Run(ctx)
		// run stops accepting updates and cancels the active request before
		// main cancels ctx. Include staging cleanup in the same bounded join.
		ui.upd.workers.Wait()
	}()
	ui.cleanupUpdateBackup(instance, exe, *updateCleanup)
	ui.run(*hidden)
	cancel()
	// Run joins retiring battery readers. A stuck synchronous driver must
	// not prevent process exit or allow a second controller during teardown.
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		log.Print("Engine or updater shutdown timed out, retaining instance mutex until process exit")
		instance = 0
	}
}

// Resolve a relative --data in the original working directory, before the
// updater starts the replacement with the executable directory as its cwd.
func resolveDataDirectory(exe, arg string, qa bool) (string, error) {
	if arg == "" {
		name := "data"
		if qa {
			name = "data-qa"
		}
		arg = filepath.Join(filepath.Dir(exe), name)
	}
	return filepath.Abs(arg)
}

// A subsequent successful normal startup can also retire a backup left by
// failed initialization. Never accept an unrelated path from the command line.
func (u *nativeUI) cleanupUpdateBackup(instance syscall.Handle, exe, requested string) {
	if qaMode || instance == 0 || u == nil || u.hwnd == 0 || exe == "" {
		return
	}
	backup := exe + ".old"
	if requested != "" && !strings.EqualFold(filepath.Clean(requested), backup) {
		return
	}
	updater.CleanupOldBinary(backup)
}

// The GUI executable inherits redirected stdout, but may have no console
// when launched directly from a shell. Only CLI modes attach to the parent.
func commandOutput() *os.File {
	if fd := os.Stdout.Fd(); fd != 0 && fd != uintptr(syscall.InvalidHandle) {
		return os.Stdout
	}
	if ok, _, _ := kernel32.NewProc("AttachConsole").Call(^uintptr(0)); ok != 0 {
		if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			return out
		}
	}
	return os.Stdout
}
