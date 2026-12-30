# Mouse Hub

<img src="assets/logo-256.png" width="96" alt="Mouse Hub 图标">

面向 LAMZU、VAXEE、Endgame Gear、雷柏鼠标及水月雨 MOONDROP 无线耳机的 Windows 原生配置工具，可根据前台程序自动切换鼠标或麦克风参数。

由 [lamzu-autoswitch](https://github.com/ShuiJu/lamzu-autoswitch) 与 [vaxee-autoswitch](https://github.com/ShuiJu/vaxee-autoswitch) 两个独立项目合并而来，保留两者的旧配置与迁移路径。

**Windows x64 · Go + Win32 / GDI · 单进程常驻 · V1.0.1 · GPL-3.0**

## 核心功能

- **按程序四级绑定自动切换**：支持默认配置、全局绑定、品牌绑定、单台设备绑定四层；「自动切换预览」可查看任意程序实际命中哪份配置。自动切换默认开启。
- **多设备独立配置、继承与复制**：同型号设备按设备标识分别保存参数并可重命名；调校页底部参数预览可一键「恢复同品牌设置」，或把兼容参数复制到其他同品牌设备。更换 USB 端口或接收器后能否沿用原标识取决于系统提供的设备身份，无法保证始终不变。
- **下发后读回核对**：所有下发参数经读回核对一致后才确认成功，读回失败不显示为应用成功；出现漂移时可「重新应用配置」或「复制设备设置到此配置」。
  - 「系统设置 → 设备诊断」支持按需刷新当前或全部设备、重试失败读取、一键复制脱敏诊断摘要。
- **配置导入导出预览与旧 `.conf` 迁移**：「配置与联动」导入前可预览影响，并选择完整替换、选配导入或仅合并程序绑定；「系统设置」页可导入 LAMZU / VAXEE 前身项目的 `.conf`，源文件不会被修改。
- **托盘常驻与前台懒检更新**：关闭按钮收进托盘；更新只在窗口实际前台展示时懒检一次，托盘与游戏期间零联网；检测到新版本在侧栏提示，可在「系统设置 → 关于应用」一键下载校验并原地替换重启，保留 `data/`。

## 支持设备与参数

| 品牌 | 型号 | 连接接口 | 支持参数 | 当前验证状态 |
|---|---|---|---|---|
| LAMZU | INCA | 2.4 GHz 接收器 `37B0:0010`（`mi_02` 控制接口，仅此接口） | 性能模式（办公 / 高速 / 20,000 FPS）、回报率 1000 / 2000 / 4000 / 8000 Hz、Motion Sync、抬升高度 0.7 / 1.0 / 2.0 mm、休眠 0–65535 秒、轨迹模式（魔改固件） | 核心参数与魔改固件轨迹写入 / 读回已实物验证；LOD 写入、断电保持与光学测量待验证 |
| LAMZU | PARO | 同上，仅 `37B0:0010` `mi_02` | 同上 | 代码与固件协议适配完成；无 PARO 实机验收 |
| VAXEE | E1 | 控制集合 `FF05:0001`；接收器 PID `0x2001` | 性能模式（标准 / 竞技）、回报率 1000 / 2000 / 4000 Hz、Motion Sync、轨迹 `顺滑灵敏 / 稳定易控` | 16 组参数组合实测全部通过，包含写入读回与原值恢复 |
| VAXEE | NP-01S V2 | 同上 | 同上 | 16 组参数组合实测全部通过 |
| Endgame Gear | OP1w 4K v2 | 无线 `3367:1970`（模式 `0x22`）／有线 `3367:1984`（模式 `0x11`） | 回报率 125 / 1000 / 2000 / 4000 Hz、最高传感器帧数、Motion Sync、Power Saving / Deep Sleep（各 0–120 分钟）、LOD 0.7–1.7 mm（Glass Mode 时 1.0 / 2.0 mm）、日常 / 竞技预设 | 只读、型号识别与配置切换已实机验证；未做全参数写入与基线恢复测试 |
| 雷柏 | VT3s | 2.4 GHz 接收器 `24AE:1411` | 回报率 125–8000 Hz 七档、性能模式、无线射频策略、通讯协议、移动同步、LOD 1.0–2.0 mm、无线休眠、电量与充电状态、按键扫描率 1000–8000 Hz、释放去抖 1 / 2 / 4 / 8 ms、光微动改装开关 | 协议与界面适配完成，尚无归档实机验收记录 |
| 雷柏 | VT2 RT | 2.4 GHz 接收器 `24AE:1B20` | 同上基础参数，外加按键触发页面、LOD 0.7–1.7 mm、只读写当前生效板载配置 | 协议与界面适配完成，尚无归档实机验收记录 |
| MOONDROP | GM01 | 2.4 GHz 接收器 `35D8:012D` | 电量、拾音模式（原声 / 双麦 ENC）、芯片级数字增益 0–15 dB | 实机只读验证：固件 `1.5.0`、电量 90%、ENC 关、数字增益 +10 dB；未向实机发送写入命令 |
| MOONDROP | GM01 Pro | 2.4 GHz 接收器 `35D8:0133` | 同 GM01 | 未做实机验证 |

### LAMZU（INCA / PARO）

- 仅支持 `37B0:0010` 接收器的 `mi_02` 控制接口；不支持 INCA / PARO 有线接口。
- 接收器名称与实际所连鼠标型号分开显示，型号来自鼠标身份回复，不按接收器名称猜测。
- 轨迹模式 `顺滑轨迹 / 稳定轨迹` 只对魔改固件开放：收到有效 `TR/v1` 能力回复后才显示按钮；原厂固件、旧固件、设备离线或鼠标休眠时按钮禁用，其他已支持参数照常可用。
- 轨迹选择只在本次通电期间保留，断电后固件恢复稳定轨迹；电脑端保存的选择仍留在配置文件中。配置未指定轨迹时不写入该项，其余参数照常应用。
- 抬升高度缺省沿用鼠标设置：新建配置与缺此项的旧配置不指定该项，读回后显示当前档位，明确选择并保存后才随配置下发；选中项与参数预览采用有效读回值。
- INCA 官方驱动抓包只确认了抬升高度读取，实机写入、写后读回、断电保持与光学高度测量仍待验证；INCA 既有 25 组参数组合实测未包含 LOD。
- 两款鼠标使用各自型号的适配固件，不能混刷；Mouse Hub 不下载、不刷写、不自动升级固件。

<details>
<summary>魔改固件产物名称与时序配置（开发参考）</summary>

表内仅列出适配使用的产物名称，不提供下载链接。

| 型号 | 固件 | 更新器 |
|---|---|---|
| INCA | `INCA_Mouse_840_APP_v0.0.0.19_TrajectorySwitch_E1Table_NoDownshift_FactoryFPS.hex` | `LAMZU_INCA_840_v0.0.0.19_TrajectorySwitch_E1Table_NoDownshift_FactoryFPS.exe` |
| PARO | `LAMZU_PARO_Mouse_840_APP_v0.0.0.19_TrajectorySwitch_E1Table_NoDownshift_FactoryFPS.hex` | `LAMZU_PARO_840_v0.0.0.19_TrajectorySwitch_E1Table_NoDownshift_FactoryFPS.exe` |

PARO 从自己的原厂固件独立适配；INCA 与 PARO 不能混刷；两种型号的顺滑与稳定模式均按 E1 普通周期表适配无线请求定时。

下表仅列出 profile code 与实际 divider 匹配时的 TIMER1 平均请求周期配置，**不代表实测 USB 回报间隔**；驱动界面仍提供 1K / 2K / 4K / 8K 档位。

| 无线档位 | profile code / divider | 顺滑轨迹 | 稳定轨迹 |
|---|---|---:|---:|
| 125 Hz | `08` / 64 | 7990 µs | 7990 µs |
| 250 Hz | `04` / 32 | 3990 µs | 3990 µs |
| 500 Hz | `02` / 16 | 1990 µs | 1990 µs |
| 1000 Hz | `01` 或 `10` / 8 | 996 µs | 996 µs |
| 2000 Hz | `20` / 4 | 498 µs | 498 µs |
| 4000 Hz | `40` / 2 | 248 µs | 248.875 µs |
| 8000 Hz | `80` / 1 | 124 µs | 124.4375 µs |

8K 由普通 4K 比例扩展，不采用 E1 的特殊 123 µs 包路径；未知 code、code 与实际 divider 不匹配或有线状态下保持原厂 125 µs 节拍并清零分数相位；切换模式先恢复 125 µs，下次 IRQ 再应用目标；传感器 FPS、TIMER0/2、16 位累积 / ring / ACK 路径保留；所有 direct / async downshift CPI 上限统一为 30,000。

PARO 仿真覆盖 52 组命令 / 边界、16 行 × 2048 次补丁 IRQ 周期累计、12 组恢复、28 组直接 / 异步 DPI 场景，仍无 PARO 实机验收。

</details>

### VAXEE（E1 / NP-01S V2）

- 控制集合为 `FF05:0001`；两只鼠标的接收器都报告相同 USB PID `0x2001`（`VAXEE 4K Wireless 1.0`），型号靠官方查询读回的小端鼠标 PID 区分：`0x1010`（E1）、`0x1011`（NP-01S V2）。
- 轨迹模式使用官方名 `顺滑灵敏 / 稳定易控`，由设备原生支持。
- 标准模式限 1000 Hz；已接入 1000 / 2000 / 4000 Hz，500 Hz 未加入。
- 官方支持但 Mouse Hub 未接入：LOD（低 / 高）、按键消抖（0 / 2 / 4 ms）、4 档 DPI、按键响应时间、配对、按键校准、配置预设、板载配置、固件升级。

### Endgame Gear OP1w 4K v2

- 无线接收器为 `3367:1970`（模式 `0x22`），有线为 `3367:1984`（模式 `0x11`）；`1983` / `1969` 引导模式会被拒绝；空接收器不会被当成在线鼠标。

| 预设 | 回报率 | 最高传感器帧数 | Motion Sync | Power Saving | Deep Sleep |
|---|---|---|---|---|---|
| 日常 | 1000 Hz | 关 | 关 | 1 分钟 | 2 分钟 |
| 竞技 | 4000 Hz | 开 | 关 | 关 | 3 分钟 |

- 初始 LOD 为 1.0 mm，切换两套预设时保留已选 LOD；Glass Mode 开关保留现值。
- Power Saving / Deep Sleep 各可设 1–120 分钟，0 表示关闭。
- 2000 / 4000 Hz 使用无省电模式；省电限 1000 Hz。
- 写入时先读当前值，只改所需字段并只发送变化组；设备确认后再读回核对。忙碌、失败、错误报告编号、短包、读回不一致均不显示成功；不发送配对、恢复出厂、固件升级命令。
- 旧 v1 / v2 配置读取后自动补 Endgame 参数：`game` 或 `-game` 后缀配置补竞技预设，其他补日常预设；设备专属参数优先于品牌参数。
- 只读、型号识别与配置切换已实机验证；未执行全参数写入与基线恢复测试；真实 USB 回报间隔、实际休眠唤醒耗时、不同固件版本待现场验证。详见 [`docs/op1w-4k-v2.md`](docs/op1w-4k-v2.md) 与 [`docs/validation.md`](docs/validation.md)。

### 雷柏（VT3s / VT2 RT）

- 2.4 GHz 接收器分别为 `24AE:1411`（VT3s）、`24AE:1B20`（VT2 RT）。
- 回报率七档：125 / 250 / 500 / 1000 / 2000 / 4000 / 8000 Hz；支持性能模式、无线射频策略（智能调节 / 满格射频）、通讯协议（高效协议 Turbo / 初始协议）与移动同步。
- LOD 步进 0.1 mm：VT3s 为 1.0–2.0 mm，VT2 RT 为 0.7–1.7 mm。
- 无线休眠可关闭或设为 2–120 整分钟；日常默认 2 分钟，游戏默认 10 分钟。
- 电量显示百分比与充电状态；慢充与快充均显示「充电中」，电量 100% 也以接收器报告为准；状态未知时保留有效电量，不显示「未充电」。
- VT3s 光微动改装的设备级开关默认关闭，关闭态零额外读写；开启后动态解锁「按键触发」页面。按键扫描率支持 1000 / 2000 / 4000 / 8000 Hz；提供解除 8 ms 释放下限开关、释放去抖 1 / 2 / 4 / 8 ms 与「恢复原厂默认」，释放安全写序不修改按下时间。
- 选中 VT2 RT 后侧栏动态出现「按键触发」页面，其他设备不显示：左右键触发行程 1–10、RT 开关与 RT 行程 1–10、点击触感类型 1–3、点击反馈 0–10、点击音效 1–10、音量 0–100。
- VT2 RT 只读写鼠标当前生效的板载配置，不提供配置槽切换界面。
- 检测到 `A HUB.exe` 或 `RAPOO AHUB 2.0.exe` 运行时，Mouse Hub 暂停雷柏通信。
- DPI、改键、按键校准、配置预设、板载配置槽、固件仍由官方工具管理。

### MOONDROP（GM01 / GM01 Pro）

- 两款设备均通过 2.4 GHz 接收器连接；GM01 接收器为 `35D8:012D`，GM01 Pro 为 `35D8:0133`。
- 显示有效电量；协议不提供充电状态位，因此没有充电状态显示。
- 拾音模式支持原声拾音（ENC 关）或双麦 ENC 环境降噪；能力按固件实际回复判断。
- 芯片级数字增益有独立开关，范围 0–15 dB、1 dB 整数步进，支持快捷档位、刻度、下拉列表与数值输入。
- 日常、游戏、新建配置均默认开启 `+15 dB` 增益、关闭 ENC；不覆盖已有显式设置，已有设备级与品牌级设置保留。
- GM01 实机只读状态为耳机在线、固件 `1.5.0`、电量 90%、ENC 关闭、数字增益开启且为 `+10 dB`；读回上限放宽至 15 dB 后仍为 `+10 dB`，可排除旧上限截断。
- 未向实机发送 `OP=0x01`；`+15 dB`（`0x96`）及写后读回仅在模拟传输中验证；GM01 Pro 未实机验证；旧固件能力降级与离线恢复未实机验收。详见 [`docs/protocol-notes.md#三-moondrop-gm01--gm01-pro`](docs/protocol-notes.md#三-moondrop-gm01--gm01-pro)。

Mouse Hub 未接入 DPI、VAXEE 的 LOD、按键响应时间、配对、按键校准、配置预设、板载配置管理、鼠标固件升级；自定义改键与宏不在范围内。完整对照见 [`docs/features.md`](docs/features.md)。

## 快速开始

### 下载运行

打开 [最新发布](https://github.com/ShuiJu/All-in-One-Mouse-Driver/releases/latest) 下载 `MouseHub.V1.0.1.exe`，放进有写入权限的独立目录后直接运行，无需安装 Go。

默认数据目录为可执行文件旁的 `data/`，其中 `config.json` 保存配置，`mousehub.log` 保存日志。

### 从源码构建

构建环境为 Windows x64、Go 1.24 或更新；`go.mod` 无外部模块依赖，无 CGO。

```powershell
git clone https://github.com/ShuiJu/All-in-One-Mouse-Driver.git
cd All-in-One-Mouse-Driver
powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1
.\build\MouseHub.exe
```

脚本先执行 `go test ./...`，生成 `build/MouseHub.exe` 及同内容附件 `build/MouseHub.V1.0.1.exe`；源码构建的数据目录为 `build/data/`。`build/` 为本地输出，不随 Git 提交。

### 首次配置

使用自动切换前，先从托盘退出下列旧工具或官方工具，否则 Mouse Hub 会暂停控制对应品牌，避免同时下发设置。

| 品牌 | 需先退出的进程 |
|---|---|
| LAMZU | `lamzu-autoswitch*.exe`（示例 `LAMZU-AutoSwitch.exe`） |
| VAXEE | `vaxee-autoswitch*.exe`（示例 `vaxee-autoswitch.exe`） |
| Endgame Gear | `Endgame_Gear_OP1w_4k_v2_Configuration_Tool_v1_02.exe`、`Endgame_Gear_OP1w_4k_v2_Configuration_Tool.exe`、`Endgame Gear OP1w 4k v2 Configuration Tool.exe` |
| 雷柏 | `A HUB.exe`、`RAPOO AHUB 2.0.exe`（大小写不敏感精确匹配） |

1. 唤醒鼠标或打开耳机，在首页「设备总览」选择设备（超过四台时通过底部设备栏翻页切换）。
2. 在「配置与联动」选择或新建配置，也可在调校页右上角切换正在编辑的配置，修改后点击「保存配置」（`Ctrl+S`）；窗口标题与左侧状态卡始终显示当前已保存生效的配置名称。
3. 将配置卡片拖到程序卡片上绑定，或通过程序筛选、添加 `.exe`、「5 秒后捕获并绑定」关联目标程序。
4. 把日常配置「设为默认」；切回未绑定程序时会自动回到默认配置。暂停自动切换后，保存配置会直接应用到当前选中的设备。

### 配置迁移与备份

- 「系统设置」页「导入 LAMZU 配置」或「导入 VAXEE 配置」可读取前身项目 `.conf` 文件，源文件不会被修改。
- 「配置与联动」页「导入 / 导出」用于迁移或备份 Mouse Hub 配置；导入前可预览影响并选择完整替换、选配导入或仅合并程序绑定。
- 手动升级时退出旧实例、替换可执行文件并保留 `data/`。

### 托盘与命令行参数

点击关闭按钮（X）会收进托盘，双击托盘图标或再次启动程序可恢复窗口，右键托盘菜单退出。

| 参数 | 作用 |
|---|---|
| `--hidden` | 启动后直接收进托盘 |
| `--data <directory>` | 指定独立数据目录 |
| `--probe` | 输出包含版本、设备身份与旧工具冲突信息的 JSON，不应用配置 |
| `--version` | 输出版本号（如 `V1.0.1`）并退出，不打开窗口或访问设备 |
| `--qa` | 不写入设备的隔离 UI 验证模式 |

```powershell
.\MouseHub.V1.0.1.exe --hidden --data D:\MouseHubData
.\MouseHub.V1.0.1.exe --probe
.\MouseHub.V1.0.1.exe --version
```

## 后台行为与资源占用

Mouse Hub 使用原生 Win32 / GDI 界面，单进程常驻，不内置 WebView、Electron 或常驻网络服务。

1. **前台程序变化由 Windows 事件通知**，HID 插拔通知触发重新发现；自动切换失败不启动定时重试。
2. **只有窗口前台激活时才主动刷新**。游戏期间不以定时器轮询鼠标，也不在非前台态主动查询电量或挂接雷柏被动电量报告句柄，即使窗口未最小化但处于后台或副屏；切换到已绑定程序时仍按需应用目标配置，目标参数未变化时复用已成功应用的缓存；雷柏 VT2 RT 在已有干净基线时只下发变化字段。
3. **切回前台时补刷状态**。每次切到前台激活态，后台刷新型号、连接状态、电量和当前设置并恢复雷柏电量监听，保留参数下发缓存。
4. **耳机状态每 45 秒刷新一次**。该定时器只在前台激活态且发现 MOONDROP 接收器时运行，并且只刷新耳机设备状态，完全跳过所有鼠标设备；切出前台或收进托盘即停止定时器并关闭雷柏电量监听。
5. **休眠设备按需恢复**。Mouse Hub 不发送专门唤醒命令；待恢复鼠标由 Raw Input 活动触发重试；耳机离线不启用鼠标 Raw Input，而在后续前台切换时按设备节流重探。
6. **收进托盘即释放窗口资源**。窗口隐藏后释放画布双缓冲、按需解码的鼠标图片及缩放缓存、字体句柄与输入控件；文件选择器使用临时辅助进程，选完退出；无动画、无持续绘制循环、无工作集强制裁剪。

同一 V1.0.1 隔离 QA 进程的空闲采样如下，分别记录配置页可见和收进托盘两种状态：

| 指标 | 配置页可见 | 收进托盘 |
|---|---:|---:|
| 采样时长 | 5.006 秒 | 5.005 秒 |
| CPU 时间增量 | 0 ms（0%） | 0 ms（0%） |
| 工作集 | 42.70 MiB | 38.89 MiB |
| 私有内存 | 66.69 MiB | 62.93 MiB |
| 进程句柄数 | 311 | 310 |
| GDI 对象数 | 50 | 18 |
| USER 对象数 | 20 | 18 |
| `EDIT` 子窗口数 | 2 | 0 |

CPU 百分比以单个逻辑核心为基准，资源值取各区间结束时读数；原始数据见 `build/qa-phase3/idle-metrics.json`。

历史实机参考：V0.1 时期三设备在线、自动切换开启、收起托盘 30 秒，CPU 时间增量约 0.0156 秒（单核约 0.052%）；该数据仅作历史实机参考，与 V1.0.1 隔离 QA 数据分开记录。

## 开发、验证与文档

### 常用命令

```powershell
go test -count=1 ./...
go vet ./...
go run . --probe
go run ./cmd/readback
go run ./cmd/verify -brand endgame -out build/op1w-baseline.json
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\measure-idle.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\capture-qa.ps1
```

命令行工具位于 `cmd/readback`、`cmd/verify`、`cmd/restore`；冲突进程检测源码位于 `internal/platform/processes_windows.go`。

`--probe` 与 `cmd/readback` 为只读检查，发送桥接与查询报文，不发送设置写入。`tools/measure-idle.ps1` 用于采样实际进程 CPU 时间与内存。

隔离 UI 验证使用 `build/MouseHub.V1.0.1.exe` 运行 `tools/capture-qa.ps1`，生成 31 张实窗截图，覆盖五品牌、设备诊断、程序筛选、弹出菜单与按键触发；QA 模式使用模拟设备，不联网、不访问实机硬件。

### 实机验证边界

- 已完成实物验证：LAMZU INCA 核心参数及魔改固件轨迹写入 / 读回；VAXEE E1 16 组、NP-01S V2 16 组参数组合实测，覆盖标准 1K，以及竞技 1K / 2K / 4K 下 Motion Sync 开 / 关与顺滑灵敏 / 稳定易控的全部组合，写入读回与原值恢复通过；OP1w 4K v2 只读、型号识别与配置切换；MOONDROP GM01 只读状态。
- 历史实机组合测试共 57 组，包含 INCA 25 组、E1 16 组、NP-01S V2 16 组；该结果不扩大为 PARO 或后续固件版本的验收结论。
- 未实机验收：PARO，目前只有原厂固件静态证据与受控机器码仿真；雷柏 VT3s / VT2 RT 暂无归档实机验收记录；GM01 Pro；MOONDROP 写入路径。
- LAMZU LOD 的实机写入、写后读回、断电保持与光学高度测量仍待验证；OP1w 4K v2 未做全参数写入与基线恢复测试。
- V1.0.0 / V1.0.1 尚未完成覆盖上述设备的整机实机复测，现有实机结论来自对应历史验证记录；模拟结果与实机结果分开记录。

### 文档索引

| 文档 | 内容 |
|---|---|
| [`docs/features.md`](docs/features.md) | 功能对照与支持范围 |
| [`docs/protocol-notes.md`](docs/protocol-notes.md) | 协议说明；MOONDROP 通信与只读验证见 [`docs/protocol-notes.md#三-moondrop-gm01--gm01-pro`](docs/protocol-notes.md#三-moondrop-gm01--gm01-pro) |
| [`docs/op1w-4k-v2.md`](docs/op1w-4k-v2.md) | OP1w 4K v2 预设与静态协议证据 |
| [`docs/validation.md`](docs/validation.md) | 验证记录与未覆盖边界 |
| [`docs/project-state.md`](docs/project-state.md) | 项目现状 |
| [`docs/code-review.md`](docs/code-review.md) | 代码审查报告（CR-01 至 CR-12） |

## 项目前身与许可

| 前身项目 | 仓库 | 整合起点 |
|---|---|---|
| LAMZU AutoSwitch | https://github.com/ShuiJu/lamzu-autoswitch | commit `d673ccf`：https://github.com/ShuiJu/lamzu-autoswitch/commit/d673ccf41ddac1d632527be9f0cdd498cdadb406 |
| VAXEE AutoSwitch | https://github.com/ShuiJu/vaxee-autoswitch | commit `4ceb1df`：https://github.com/ShuiJu/vaxee-autoswitch/commit/4ceb1df22a3809dde4a286298261a706b9cd7c38 |

项目采用 GPL-3.0，许可证见 [`LICENSE`](LICENSE)，并保留原项目许可证。

Mouse Hub 是独立维护的社区配置工具，与各品牌官方无关。
