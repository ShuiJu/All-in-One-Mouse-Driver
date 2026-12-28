package hub

import (
	"fmt"
	"os"
	"strings"

	"mousehub/internal/lamzu"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
)

// ApplyFailureResult keeps raw transport errors and paths out of UI and clipboard text.
func ApplyFailureResult(err error) string {
	switch platform.HIDKind(err) {
	case platform.HIDVerification:
		return "应用失败：设备设置与配置不同"
	case platform.HIDUnsupported:
		return "应用失败：设备不支持所选设置"
	case platform.HIDTimeout:
		return "应用失败：设备响应超时"
	case platform.HIDTransport:
		return "应用失败：设备连接中断"
	case platform.HIDConflict:
		return "应用失败：设备被其他工具占用"
	case platform.HIDProtocol:
		return "应用失败：设备响应异常"
	case platform.HIDInvalid:
		return "应用失败：参数无效"
	default:
		return "应用失败：请检查设备后重试"
	}
}

func (d Device) CanRetry() bool {
	return identityOffline(d) || d.IdentityStatus == IdentityInvalid || d.lastResult == "读取失败" ||
		strings.HasPrefix(d.lastResult, "应用失败") ||
		strings.HasPrefix(d.Status, "应用失败") || strings.HasPrefix(d.Status, "读取设置失败")
}

type Diagnostics struct {
	Lines  [8]string
	Events []string
}

func (d Diagnostics) Summary() string {
	lines := strings.Join(d.Lines[:], "\r\n") + "\r\n近期设备记录\r\n"
	if len(d.Events) == 0 {
		return lines + "暂无记录"
	}
	return lines + strings.Join(d.Events, "\r\n")
}

// Model names come from driver catalogues. Never copy a path, user alias,
// raw identity/error text, configuration, process or free-form log message.
func catalogModel(model string) string {
	if model == "" || len(model) > 56 || strings.ContainsAny(model, "\\/:#@") || strings.Contains(strings.ToLower(model), ".exe") {
		return "未确认"
	}
	for _, r := range model {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == ' ') {
			return "未确认"
		}
	}
	if user := os.Getenv("USERNAME"); user != "" && strings.Contains(strings.ToLower(model), strings.ToLower(user)) {
		return "未确认"
	}
	return model
}

func (s State) Diagnostics(id, version string, c Counters) Diagnostics {
	var out Diagnostics
	lines := &out.Lines
	lines[0] = "Mouse Hub " + version
	lines[1] = "设备　未连接"
	lines[7] = fmt.Sprintf("本次运行　尝试应用 %d 次　成功 %d 次　主动收发报告 %d 次", c.ApplyAttempts, c.ApplySuccesses, c.HIDTransactions)
	d := s.device(id)
	if d == nil {
		return out
	}
	brand, source := "未知", "未确认"
	switch d.Brand {
	case "moondrop":
		brand, source = "MOONDROP", "接收器在线回复"
	case "endgame":
		brand, source = "Endgame Gear", "鼠标设备信息"
	case "lamzu":
		brand, source = "LAMZU", "鼠标固件回复"
	case "vaxee":
		brand, source = "VAXEE", "接收器型号查询"
	case "rapoo":
		brand, source = "雷柏", "无线接收器型号"
	}
	switch d.IdentityStatus {
	case IdentityCurrent, IdentityUnknown:
	case IdentityCached:
		source += "（上次识别）"
	case IdentityDisconnected:
		source = "接收器报告未连接"
	default:
		source = "未确认"
	}
	lines[1] = "接收器　" + brand + "　·　型号　" + catalogModel(d.MouseModel)
	lines[2] = "识别来源　" + source
	if v := d.Firmware; v != "" && len(v) <= 24 && strings.Trim(v, "0123456789.") == "" {
		lines[2] += "　·　固件　" + v
	} else if d.Brand == "moondrop" {
		lines[2] += "　·　固件　未读回"
	}
	var caps []string
	if d.IdentityStatus == IdentityCurrent {
		if d.TrajectorySupported {
			caps = append(caps, "追踪轨迹")
		}
		if d.MicENCSupported {
			caps = append(caps, "双麦降噪")
		}
		if d.MicGainSupported {
			caps = append(caps, "麦克风增益")
		}
		if d.HasObservation() && d.Applied.Poll > 0 {
			caps = append(caps, "回报率")
		}
		if d.Brand == "lamzu" && lamzu.SupportsLOD(d.MousePID) && d.HasObservation() && d.Applied.LOD != 0 {
			caps = append(caps, "抬升高度")
		}
		if d.Brand == "rapoo" && d.HasObservation() {
			if rapoo.SupportsRT(d.MousePID) && d.Applied.RapooRT.Set {
				caps = append(caps, "按键触发")
			}
			if d.Applied.RapooOptical.Set {
				caps = append(caps, "光微动设置")
			}
		}
	}
	if len(caps) == 0 {
		caps = append(caps, "暂无")
	}
	lines[3] = "已确认功能　" + strings.Join(caps, "、")
	result := d.lastResult
	if result == "" {
		result = "暂无结果"
		if d.HasObservation() {
			result = "已读回设置"
		}
	}
	if d.IdentityStatus == IdentityInvalid {
		result = "设备识别失败"
	} else if identityOffline(*d) {
		result += " · 设备离线"
	} else if d.HasObservation() {
		want, _ := s.Config.Target(*d, s.Foreground)
		switch {
		case d.Status == "按键扫描率待重新应用":
			result += " · 扫描率待重新应用"
		case d.MatchesTarget(want):
			result += " · 与目标一致"
		default:
			result += " · 未确认一致"
		}
	}
	lines[4] = "最近结果　" + result
	lines[5] = "通信冲突　未检测到"
	if s.Conflicts[d.Brand] {
		lines[5] = "通信冲突　检测到其他配置工具，已暂停通信"
	}
	lines[6] = "恢复状态　无待处理任务"
	if d.recovering {
		lines[6] = "恢复状态　等待设备响应"
	}
	for _, ev := range s.Events {
		if ev.deviceID == id && ev.outcome != "" {
			out.Events = append(out.Events, ev.Time+"　"+ev.outcome)
			if len(out.Events) == 6 {
				break
			}
		}
	}
	return out
}
