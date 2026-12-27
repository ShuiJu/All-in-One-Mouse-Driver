package vaxee

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ---------------- Perf/Poll ----------------

type PerfMode byte

const (
	// 按你修正后的映射（基于抓包 Data Fragment）：
	// competitive_ms_off = 0x01
	// standard_ms_off    = 0x02
	// competitive_ms_on  = 0x03
	// standard_ms_on     = 0x04
	PerfCompetitiveMSOff PerfMode = 0x01
	PerfStandardMSOff    PerfMode = 0x02
	PerfCompetitiveMSOn  PerfMode = 0x03
	PerfStandardMSOn     PerfMode = 0x04
)

type PollingRate int

const (
	Poll1000 PollingRate = 1000
	Poll2000 PollingRate = 2000
	Poll4000 PollingRate = 4000
)

// ---------------- Trajectory ----------------
// 追踪轨迹：顺滑灵敏（Smooth & Responsive）/ 稳定易控（Stable & Controlled），VAXEE 官方模式名
// 抓包确认：cmd=0x13，byte3=0x02 表示“顺滑灵敏”，byte3=0x01 表示“稳定易控”。[1](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/config.txt)
// E1 固件逆向机制：全链路无 XY 软件滤波，模式值写入 RAM 0x20004BC8；稳定易控在 4K 使用 248.875 µs 周期（顺滑灵敏 248 µs），
// 并在调度门控 0x20001EFC 先等待 ROM[0x860] 发送就绪，未就绪时不消费单槽位移缓存（反压）。界面不要写成滤波/微动策略等推测描述。
type TrajectoryMode byte

const (
	TrajSmoothSensitive TrajectoryMode = 2 // 顺滑灵敏：0e a5 13 02 01 00 ... [1](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/config.txt)
	TrajStableControl   TrajectoryMode = 1 // 稳定易控：0e a5 13 01 01 00 ... [1](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/config.txt)
)

func parseTraj(s string) (TrajectoryMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "smooth_sensitive", "smooth", "sensitive", "smoothsens":
		return TrajSmoothSensitive, nil
	case "stable_control", "stable", "control", "stablectrl":
		return TrajStableControl, nil
	default:
		return 0, fmt.Errorf("unknown trajectory mode: %s", s)
	}
}

// ---------------- Config ----------------

type Config struct {
	HitMode PerfMode
	HitPoll PollingRate
	HitTraj TrajectoryMode

	DefaultMode PerfMode
	DefaultPoll PollingRate
	DefaultTraj TrajectoryMode

	Whitelist []string
}

func normalizeProcessName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(name))
}

// LoadLegacy reads an existing configuration without changing the source file.
func LoadLegacy(path string) (*Config, error) {
	cfg := &Config{
		HitMode: PerfCompetitiveMSOff,
		HitPoll: Poll1000,
		HitTraj: TrajSmoothSensitive,

		DefaultMode: PerfStandardMSOff,
		DefaultPoll: Poll1000,
		DefaultTraj: TrajStableControl,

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

			case "hit_traj":
				t, e := parseTraj(val)
				if e != nil {
					return nil, e
				}
				cfg.HitTraj = t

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

			case "default_traj":
				t, e := parseTraj(val)
				if e != nil {
					return nil, e
				}
				cfg.DefaultTraj = t

			default:
				// 未知 key 忽略，便于扩展
			}
			continue
		}

		// 白名单行：只取 basename，转小写
		proc := normalizeProcessName(line)
		if proc == "" {
			continue
		}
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
	case "standard_ms_off":
		return PerfStandardMSOff, nil
	case "competitive_ms_off":
		return PerfCompetitiveMSOff, nil
	case "competitive_ms_on":
		return PerfCompetitiveMSOn, nil
	case "standard_ms_on":
		return PerfStandardMSOn, nil
	default:
		return 0, fmt.Errorf("unknown perf mode: %s", s)
	}
}

// 回报率映射：按抓包分段标注（1000/2000/4000）
// 1000->0x02, 2000->0x03, 4000->0x04
func pollingToYY(p PollingRate) (byte, error) {
	switch p {
	case Poll1000:
		return 0x02, nil
	case Poll2000:
		return 0x03, nil
	case Poll4000:
		return 0x04, nil
	default:
		return 0, fmt.Errorf("unsupported polling rate: %d", p)
	}
}
