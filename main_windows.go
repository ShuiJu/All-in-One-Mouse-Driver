package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
	"mousehub/internal/updater"
	"os"
	"path/filepath"
	"runtime"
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
	updateWaitPID := flag.Int("update-wait-pid", 0, "Internal: wait for previous process PID to exit")
	updateCleanup := flag.String("update-cleanup", "", "Internal: delete previous .old executable")
	flag.Parse()
	if *version {
		fmt.Fprintln(commandOutput(), appVersion)
		return
	}
	qaMode = *qa
	if *dialogFile != "" {
		runFileDialog(*dialogFile)
		return
	}
	exe, _ := os.Executable()
	data := *dataArg
	if data == "" {
		data = filepath.Join(filepath.Dir(exe), "data")
	}
	if qaMode && *dataArg == "" {
		data = filepath.Join(filepath.Dir(exe), "data-qa")
	}
	if *probe {
		devices, err := (hub.WindowsHardware{}).Probe()
		payload := map[string]any{"version": appVersion, "devices": devices, "conflicts": platform.LegacyProcesses()}
		if err != nil {
			payload["error"] = err.Error()
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Fprintln(commandOutput(), string(b))
		return
	}
	if *updateWaitPID > 0 {
		updater.WaitForProcessExit(*updateWaitPID, 15*time.Second)
	}
	if *updateCleanup != "" {
		updater.CleanupOldBinary(*updateCleanup)
	}
	instance := singleInstance()
	if instance == 0 {
		return
	}
	defer syscall.CloseHandle(instance)
	if !qaMode && exe != "" {
		if _, err := os.Stat(exe + ".old"); err == nil {
			updater.CleanupOldBinary(exe + ".old")
		}
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		message(err.Error())
		return
	}
	logger, err := os.OpenFile(filepath.Join(data, "mousehub.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		defer logger.Close()
		log.SetOutput(logger)
	}
	var hardware hub.Hardware = hub.WindowsHardware{}
	if qaMode {
		hardware = readOnlyHardware{allBrands: *qaAllBrands}
	}
	engine, err := hub.NewEngine(filepath.Join(data, "config.json"), hardware, platform.ForegroundProcessName, legacyProcesses)
	if err != nil {
		message("配置读取失败，原文件已保留：\n" + err.Error())
		return
	}
	ui, err := newNativeUI(engine, data)
	if err != nil {
		message(err.Error())
		return
	}
	ui.upd.dataArg = *dataArg
	defer ui.cleanup()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.SetNotify(ui.notify)
	engine.SetVisible(!*hidden)
	go engine.Run(ctx)
	ui.run(*hidden)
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
