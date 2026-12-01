package lamzu

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ======== LAMZU INCA 模式 ========
type PerfMode byte

const (
	PerfOffice   PerfMode = 0 // 办公：0x0B=0, 0x13=0 [2](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
	PerfSpeed    PerfMode = 1 // 高速：0x0B=1, 0x13=0 [2](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
	Perf20000FPS PerfMode = 2 // 20000FPS：0x0B=1, 0x13=1 [2](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
)

type PollingRate int

const (
	Poll1000 PollingRate = 1000
	Poll2000 PollingRate = 2000
	Poll4000 PollingRate = 4000
	Poll8000 PollingRate = 8000
)

type Config struct {
	// 命中白名单
	HitMode       PerfMode
	HitPoll       PollingRate
	HitMotionSync bool
	HitSleepSec   int

	// 未命中（默认）
	DefaultMode       PerfMode
	DefaultPoll       PollingRate
	DefaultMotionSync bool
	DefaultSleepSec   int

	Whitelist []string
}

// LoadLegacy reads an existing configuration without changing the source file.
func LoadLegacy(path string) (*Config, error) {
	cfg := &Config{
		HitMode:       Perf20000FPS,
		HitPoll:       Poll2000,
		HitMotionSync: false,
		HitSleepSec:   600,

		DefaultMode:       PerfOffice,
		DefaultPoll:       Poll1000,
		DefaultMotionSync: false,
		DefaultSleepSec:   30,

		Whitelist: []string{},
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if i := strings.IndexByte(line, '='); i > 0 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			val := strings.TrimSpace(line[i+1:])

			switch key {
			// Validate legacy scheduler settings without importing them.
			case "interval_seconds":
				sec, e := parseInt(val)
				if e != nil || sec <= 0 {
					return nil, fmt.Errorf("invalid interval_seconds: %s", val)
				}

			case "auto_switch":
				if _, e := parseBool(val); e != nil {
					return nil, e
				}

			case "hit_mode":
				m, e := parsePerf(val)
				if e != nil {
					return nil, e
				}
				cfg.HitMode = m

			case "hit_poll":
				n, e := parseInt(val)
				if e != nil {
					return nil, e
				}
				cfg.HitPoll = PollingRate(n)
				if _, e := pollingToYY(cfg.HitPoll); e != nil {
					return nil, e
				}

			case "hit_motion_sync":
				b, e := parseBool(val)
				if e != nil {
					return nil, e
				}
				cfg.HitMotionSync = b

			case "hit_sleep_seconds":
				n, e := parseInt(val)
				if e != nil || n < 0 || n > 65535 {
					return nil, fmt.Errorf("invalid hit_sleep_seconds: %s", val)
				}
				cfg.HitSleepSec = n

			case "default_mode":
				m, e := parsePerf(val)
				if e != nil {
					return nil, e
				}
				cfg.DefaultMode = m

			case "default_poll":
				n, e := parseInt(val)
				if e != nil {
					return nil, e
				}
				cfg.DefaultPoll = PollingRate(n)
				if _, e := pollingToYY(cfg.DefaultPoll); e != nil {
					return nil, e
				}

			case "default_motion_sync":
				b, e := parseBool(val)
				if e != nil {
					return nil, e
				}
				cfg.DefaultMotionSync = b

			case "default_sleep_seconds":
				n, e := parseInt(val)
				if e != nil || n < 0 || n > 65535 {
					return nil, fmt.Errorf("invalid default_sleep_seconds: %s", val)
				}
				cfg.DefaultSleepSec = n

			default:
				// 未知 key 忽略
			}
			continue
		}

		// 白名单行：只取 basename，转小写
		proc := strings.ToLower(filepath.Base(line))
		cfg.Whitelist = append(cfg.Whitelist, proc)
	}

	if err := sc.Err(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func parseInt(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty int")
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("not int: %s", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "on", "yes":
		return true, nil
	case "0", "false", "off", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid bool: %s", s)
	}
}

func parsePerf(s string) (PerfMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "office":
		return PerfOffice, nil
	case "speed":
		return PerfSpeed, nil
	case "20000fps":
		return Perf20000FPS, nil
	default:
		return 0, fmt.Errorf("unknown perf mode: %s", s)
	}
}

// ======== INCA 回报率编码（抓包） ========
// 1000->0x01, 2000->0x20, 4000->0x40, 8000->0x80 [2](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
func pollingToYY(p PollingRate) (byte, error) {
	switch p {
	case Poll1000:
		return 0x01, nil
	case Poll2000:
		return 0x20, nil
	case Poll4000:
		return 0x40, nil
	case Poll8000:
		return 0x80, nil
	default:
		return 0, fmt.Errorf("unsupported polling rate: %d", p)
	}
}
