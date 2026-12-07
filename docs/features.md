# 功能对照与支持范围

本文档列出 Mouse Hub 已接入的鼠标与无线耳机功能。通信报文和验证边界见 [协议说明](protocol-notes.md)、[OP1w 4K v2 说明](op1w-4k-v2.md) 与 [验证记录](validation.md)。

## 鼠标功能对照表

| 功能项 | LAMZU 官方 | VAXEE 官方 | Endgame Gear 官方（OP1w 4K v2） | Mouse Hub 当前状态 |
|---|---|---|---|---|
| 型号范围 | 多型号 | 多型号 | OP1w 4K v2 | LAMZU INCA（实机验证）/ PARO（协议适配）；VAXEE E1 / NP-01S V2（实机验证，其他 PID 可识别名称）；Endgame Gear OP1w 4K v2（只读验证） |
| 连接方式 | 无线接收器 / 有线 | 无线接收器 / 有线 | 无线接收器 / 有线 | LAMZU 仅支持 `37B0:0010` 无线接收器 `mi_02`；VAXEE 支持 `FF05:0001` 控制集合；OP1w 4K v2 支持接收器 `3367:1970` 与有线 `3367:1984`（`FF01:0002`） |
| 性能模式 | 办公 / 高速 / 20,000 FPS | 标准 / 竞技 | 强制传感器最高帧数开关 | 已接入（OP1w 4K v2 提供保留 LOD 的日常/竞技预设） |
| 回报率 | 最高 8000 Hz（视接收器而定） | 500–4000 Hz（标准模式限 1000 Hz） | 125 / 1000 / 2000 / 4000 Hz | LAMZU：1K / 2K / 4K / 8K；VAXEE：1K / 2K / 4K（500 Hz 未加入）；OP1w 4K v2：125 / 1K / 2K / 4K |
| Motion Sync | 支持 | 支持 | 支持 | 三品牌均已接入 |
| 休眠 / 省电定时 | 单一休眠秒数 | 当前网页端未见 | Power Saving + Deep Sleep 独立分钟数 | LAMZU 已接入（0–65535 秒）；OP1w 4K v2 已接入两项定时器（0–120 分钟，省电限 1000 Hz）；VAXEE 未接入 |
| 追踪轨迹 | 原厂未开放 | 顺滑灵敏 / 稳定易控（`trackTrailSetting`） | 无 | VAXEE 原生支持；LAMZU 仅在检测到魔改固件 `TR/v1` 标记时开放「顺滑轨迹 / 稳定轨迹」 |
| LOD（静默高度） | 支持 | 支持（低 / 高） | 0.7–1.7 mm；Glass Mode 1.0 / 2.0 mm | OP1w 4K v2 已接入（保留设备当前 Glass Mode 开关）；LAMZU / VAXEE 尚未接入 |
| 电量与充电状态 | 支持 | 支持 | 支持 | 三品牌均支持按需缓存读取，不做高频后台轮询 |
| 写入后读回核对 | 支持 | 支持 | 支持 | 已接入：所有下发参数均经读回核对一致后才确认成功 |
| DPI 与档位管理 | 支持 | 支持（4 档） | 支持（多档及独立滤波） | 尚未接入（OP1w 4K v2 写入时原样保留已有 CPI 档位数据） |
| 按键消抖 / Debounce | 支持 | 0 / 2 / 4 ms | 支持 | 尚未接入 |
| 直线修正 / 波纹 / 角度调整 | 支持 | 当前网页端未见 | 支持 | 尚未接入 |
| 板载配置 / 恢复出厂 / 配对 | 支持 | 支持还原默认 | 支持 | 尚未接入；Mouse Hub 采用电脑端按进程自动切换策略 |
| 固件版本检查与升级 | 支持 | 支持 | 支持 | 尚未接入 GUI，且不会自动下载或刷写固件 |
| 自定义改键与宏 | 支持 | 支持改键 | 支持改键 | 按项目定位明确排除 |

## MOONDROP GM01 / GM01 Pro 无线耳机

| 功能项 | Mouse Hub 当前状态 |
|---|---|
| 连接与电量 | 2.4 GHz 接收器；识别耳机在线状态并显示有效电量；协议无充电状态位 |
| 拾音模式 | 原声拾音（ENC 关）或双麦 ENC 环境降噪；按固件实际回复判断能力 |
| 芯片级数字增益 | 独立开关，0–15 dB 整数步进；支持快捷档位、刻度、下拉列表与数值输入 |
| 配置 | 日常、游戏和新建配置默认 +15 dB 开、ENC 关；已有设备级和品牌级设置保留 |
| 验证范围 | GM01 `v1.5.0` 已实机只读验证；GM01 Pro 未做实机验证，设备写入与核对仅做模拟测试 |

## 协议参考来源

- VAXEE WebHID 配置页公开脚本（v3.6）：
  - `https://vcc.vaxee.co/settings.php`、`https://vcc.vaxee.co/mode.php`
  - `https://vcc.vaxee.co/api/paramter.js?v=3.6`、`https://vcc.vaxee.co/api/api.js?v=3.6`、`https://vcc.vaxee.co/api/api_core.js?v=3.6`
  - `https://vcc.vaxee.co/assets/js/vcc-mouse/connect.js?v=3.6`
- LAMZU WebHID 配置端公开脚本（v1.0.32）：
  - `https://lamzu.net/#/project/items`（`static/js/index-93e057a1.js`）
- Endgame Gear OP1w 4K v2 官方配置工具静态分析：
  - `Endgame_Gear_OP1w_4k_v2_Configuration_Tool_v1_02.exe`，详见 [OP1w 4K v2 说明](op1w-4k-v2.md)
