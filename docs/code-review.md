# 代码审查报告（2026-12-01 · 基于 V0.2.1）

> **V0.2.2 结案：CR-01 至 CR-12 已全部修复并通过软件回归。** `go vet ./...` 零告警、`go test -count=1 ./...` 全绿；12 个稳态 `/render` 基准维持零分配。下文保留 V0.2.1 的审查基线与复现结论，不代表当前缺陷，也不替代实机写入与长期插拔验证。
>
> - **CR-01 / CR-02**：下发状态同步，三品牌统一休眠短路、电量缓存和单设备唤醒，覆盖并发恢复。
> - **CR-03 / CR-04 / CR-05 / CR-06**：32 位返回值、原生消息边界、HID 错误来源及 LAMZU 64B／65B 请求帧均有回归覆盖。
> - **CR-07 / CR-08**：按品牌比较有效参数、检测被动读回偏离，并取消重复回读。
> - **CR-09 / CR-10 / CR-11**：验证品牌作用域绑定、DPI 工作区裁剪及原生 EDIT 的回退与重置。
> - **CR-12**：验证输出错误、多设备输出、设备键与溢出检查；忽略 ZIP，移除废弃 `ui-walk.ps1`。

下文记录 V0.2.1 的全量静态审查与实机复现结论。

## 历史审查基线（V0.2.1）

- **自动测试（`go test -count=1 ./...`）**：通过（含 `TestLiveIdentity` 默认跳过）。
- **静态检查（`go vet ./...`）**：**未通过（退出码 1）**，`native_windows.go` 存在 3 处 `possible misuse of unsafe.Pointer` 告警。
- **Win64 ABI 实测验证**：已编写独立复现脚本验证 Windows x64 下 32 位 `UINT` 错误码零扩展行为，以及 `LazyProc` 首次调用覆盖 `GetLastError()` 的行为。

### 问题总览表

| 编号 | 级别 | 模块 | 问题简述 | 关键文件 |
|---|---|---|---|---|
| CR-01 | 高 | 引擎状态机 | 自动切换 `Apply` 成功后漏设 `d.Status = "已应用"`，残留 `"自动切换已暂停"` | [`internal/hub/engine.go`](../internal/hub/engine.go) |
| CR-02 | 高 | 休眠与恢复 | LAMZU / VAXEE 缺少与 Endgame 对齐的休眠拦截、恢复排队与唤醒后身份状态恢复 | [`internal/hub/engine.go`](../internal/hub/engine.go) |
| CR-03 | 高 | Win64 调用 | `GetRawInputData` / `GetRawInputDeviceInfoW` 失败返回 `0xFFFFFFFF`，`r == ^uintptr(0)` 在 64 位下恒为 `false` | [`desktop_windows.go`](../desktop_windows.go) |
| CR-04 | 中 | 内存与指针安全 | `go vet` 报错：`native_windows.go` 的 `uintptr -> unsafe.Pointer` 转换违规，单测缺少 `runtime.KeepAlive`；`utf16FromPtr` 无边界上限 | [`native_windows.go`](../native_windows.go)、[`native_test.go`](../native_test.go) |
| CR-05 | 中 | Win32 错误码 | HID 层自封装 `lastErrno()` 二次调用 `GetLastError`，会被 `LazyProc` 解析或协程切换污染 | [`internal/lamzu/hid_windows.go`](../internal/lamzu/hid_windows.go) 等 |
| CR-06 | 中 | LAMZU 协议 | `ReadBattery` 写死 65 字节偏移，`FeatureLen == 64` 时请求报文整体右移 1 字节 | [`internal/lamzu/battery_windows.go`](../internal/lamzu/battery_windows.go) |
| CR-07 | 中 | 参数比对与刷新 | `sameParameters` 未按品牌裁剪无关字段 / 未指定轨迹；`statusRefresh` 发现硬件值偏离时未失效 `e.last` | [`internal/hub/config.go`](../internal/hub/config.go)、[`internal/hub/engine.go`](../internal/hub/engine.go) |
| CR-08 | 中 | Endgame 通信耗时 | `WindowsHardware.Apply` 在 `endgame.ApplySettings` 内部校验后重复执行全量回读，每次切换多阻塞约 650 ms+ | [`internal/hub/devices_windows.go`](../internal/hub/devices_windows.go) |
| CR-09 | 中低 | 配置与联动 UI | 多品牌旧配置导入同名 `.exe` 时，卡片不显示品牌且点击删除 `X` 会误删全部品牌的同名绑定 | [`native_view_profiles_windows.go`](../native_view_profiles_windows.go) |
| CR-10 | 中低 | 高分屏适配 | 初始窗口尺寸将 DPI 缩放封顶在 `1.25x`，与 `WM_DPICHANGED` 不一致；且未用 `AdjustWindowRectExForDpi` 补偿边框 | [`native_windows.go`](../native_windows.go) |
| CR-11 | 低 | 编辑态交互 | `EDIT` 触发 `enChange` 后缺少“放弃更改/重置”入口，回退原值或最小化校验失败仍卡在 `u.dirty == true` | [`native_widgets_windows.go`](../native_widgets_windows.go) |
| CR-12 | 低 | CLI / 工具 / 仓库 | `cmd/verify` 默认路径缺目录静默丢文件、`cmd/readback` 同型号覆盖、`assignDeviceIDs` 组合键隐患、`parseInt` 无溢出检查、旧脚本及根目录 `CHS.zip` | [`cmd/`](../cmd)、[`tools/`](../tools) |

---

## 一、 高优先级：核心状态机与 Win64 调用缺陷

### CR-01：自动切换下发成功后 `d.Status` 误留为 `"自动切换已暂停"`

- **涉及位置**：
  - [`internal/hub/engine.go` 第 422 行、第 506–526 行](../internal/hub/engine.go#L422)
  - [`native_view_devices_windows.go` 第 314–323 行](../native_view_devices_windows.go#L314)
  - [`internal/hub/endgame_config_test.go` 第 190 行](../internal/hub/endgame_config_test.go#L190)
- **根因分析**：
  `Engine.step` 在第 422 行先将 `d.Status` 初始化为 `"自动切换已暂停"`。当 `e.state.Config.AutoEnabled && fgErr == nil` 时：
  - 若命中 `e.last[d.ID]` 缓存跳过写入（第 525 行），代码正确设置了 `d.Status = "已应用"`；
  - 若实际调用 `e.hw.Apply(*d, p)` 并成功返回（第 513–523 行），更新了 `e.last[d.ID]` 和 `d.Applied`，却**遗漏了 `d.Status = "已应用"`**。
- **实际影响**：
  引擎采用纯事件驱动，无后台周期轮询。每当启动首次下发、前台切入绑定游戏或休眠唤醒恢复成功时，`d.Status` 会一直停留在 `"自动切换已暂停"`，直到下一次不触发写入的窗口切换事件到来。在「设备信息」页会出现左侧栏显示绿点「自动切换运行中」、右侧设备状态却显示「自动切换已暂停」的自相矛盾现象。同时 `TestEndgameMouseActivityRecoversCachedDevice` 在 `AutoEnabled == true` 场景下将该错误值写进了测试断言（`d.Status != "自动切换已暂停"`）。
- **修复建议**：
  在 `e.hw.Apply(*d, p) == nil` 分支内补上 `d.Status = "已应用"`，并同步修正 `endgame_config_test.go` 第 190 行的断言为 `d.Status != "已应用"`。

---

### CR-02：LAMZU / VAXEE 鼠标休眠与活动唤醒恢复链路不闭合

- **涉及位置**：
  - [`internal/hub/engine.go` 第 473–555 行](../internal/hub/engine.go#L473)
  - [`internal/hub/devices_windows.go` 第 61–108 行](../internal/hub/devices_windows.go#L61)
- **根因分析与连锁影响**：
  无线接收器在线但鼠标休眠时，`Discover()` 的 `discoverErr` 为 `nil`，单台设备的 `IdentityStatus` 为 `IdentityUnavailable`（若本会话曾识别过，经 `mergeMouseIdentity` 转为 `IdentityCached`）。当前 `Engine.step` 中多处休眠恢复逻辑仅处理了 `endgame`：
  1. **休眠时未短路 HID 访问，冲掉电量缓存且漏挂恢复监听**：
     第 473 行 `else if d.Brand == "endgame" && d.IdentityStatus != IdentityCurrent && !recoveryActivity[d.ID]` 只拦截了 `endgame`。休眠中的 LAMZU / VAXEE 会进入第 489 行在线分支：
     - 第 498 行调用 `e.hw.Battery(*d)` 阻塞等待多次 HID 超时，失败返回 `nil` 后覆盖掉原本保留的 `old.Battery`；
     - 窗口激活触发 `statusRefresh` 时，第 534 行继续对休眠设备调用 `ReadSettings(*d)`（LAMZU 连发 5 个查询、VAXEE 连发 3 个查询等待超时）；且失败分支第 538 行 `if d.Brand == "endgame"` **只将 `endgame` 加入了 `nextTargets` 并清理 `e.last`**，导致 LAMZU / VAXEE 被标为 `"离线"` 后 `recoveryPending` 为 `false`，用户随后晃动唤醒鼠标也不会触发 Raw Input 恢复。
  2. **鼠标活动恢复成功后仍被覆盖回 `"离线"`**：
     当 LAMZU / VAXEE 因写入失败进入 `recoveryTargets`，随后用户移动鼠标触发 `NotifyMouseActivity` 时，`step(false)` 中 `scanNow == false`，`d.IdentityStatus` 仍保持缓存里的 `IdentityCached` 或 `IdentityUnavailable`。即便第 506 行 `e.hw.Apply(*d, p)` 写入并读回核对成功，第 517 行 `if d.Brand == "endgame" { d.IdentityStatus = IdentityCurrent }` **只恢复了 `endgame` 的身份状态**；紧接着第 553–555 行：
     ```go
     if d.IdentityStatus == IdentityUnavailable || d.IdentityStatus == IdentityCached {
         d.Status = "离线"
     }
     ```
     将刚刚成功应用参数的 LAMZU / VAXEE 强行改回 `"离线"`。此外，若程序启动时鼠标正处于休眠，唤醒后因未重新查询身份与 `TR/v1` 能力，`MouseModel`、产品实拍图及 `TrajectorySupported` 也会一直缺失。
  3. **失败事件去重被自身状态覆盖破坏**：
     第 508–512 行在 `Apply` 失败时通过 `if d.Status != old.Status` 抑制重复日志，但因第 554 行紧接着将保存进 `e.state.Devices` 的 `d.Status` 改写为 `"离线"`，下一轮失败时 `old.Status` 恒为 `"离线"`，导致每次失败重试都重复追加活动记录。
- **修复建议**：
  - 将 `IdentityUnavailable` / `IdentityCached` 的离线短路与 `statusRefresh` 失败排队恢复统一推广至三品牌（或提取统一的设备在线判定辅助函数）；
  - `Battery()` 查询返回 `nil`（读取失败）时保留 `old.Battery` / `old.Charging` 而非清空，或仅在身份在线时刷新；
  - 对 `recoveryActivity[d.ID]` 触发的恢复步骤，对目标设备重新读取身份（及 LAMZU `TR/v1` 能力），或在硬件读回成功后同步刷新身份状态；
  - 修正失败事件去重基准，避免第 554 行覆盖导致重复记录。

---

### CR-03：Win64 下 `GetRawInputData` / `GetRawInputDeviceInfoW` 错误检查失效

- **涉及位置**：
  - [`desktop_windows.go` 第 70–94 行](../desktop_windows.go#L70)
- **根因分析**：
  Win32 `GetRawInputData` 与 `GetRawInputDeviceInfoW` 返回类型为 32 位 `UINT`，出错时返回 `(UINT)-1`（即 `0xFFFFFFFF`）。在 Windows x64 调用约定下，32 位返回值写入 `EAX` 时会将 `RAX` 高 32 位清零，因此 `LazyProc.Call` 返回的 `r` 实际为 `0x00000000FFFFFFFF`；而在 64 位 Go 中 `^uintptr(0)` 为 `0xFFFFFFFFFFFFFFFF`。实机运行验证 `r == ^uintptr(0)` **恒为 `false`**。
- **实际影响**：
  第 71、76、86、91 行四处错误分支均无法命中。若 `HRAWINPUT` 句柄已失效或两次调用之间设备断开，第二次读取失败不会返回空串，而是把未填充的全零切片当作有效数据继续解析。
- **修复建议**：
  将四处判断统一改为 `uint32(r) == ^uint32(0)`。

---

## 二、 中优先级：`unsafe` 规范、协议细节与缓存一致性

### CR-04：`go vet` 报告 `unsafe.Pointer` 违规及无上界 UTF-16 指针扫描

- **涉及位置**：
  - [`native_windows.go` 第 354 行、第 491–496 行](../native_windows.go#L354)
  - [`native_test.go` 第 17–20 行](../native_test.go#L17)
  - [`internal/lamzu/hid_windows.go` 第 183–196 行](../internal/lamzu/hid_windows.go#L183)、[`internal/vaxee/hid_windows.go` 第 281–294 行](../internal/vaxee/hid_windows.go#L281)、[`internal/endgame/hid_windows.go` 第 180–193 行](../internal/endgame/hid_windows.go#L180)
- **根因分析**：
  1. `native_windows.go` 在 `wmDPIChanged`（第 354 行）和 `deviceNotificationPath`（第 491、496 行）中将 `uintptr` 参数 `lp` 直接转为 `unsafe.Pointer`，触发 `go vet` 的 `possible misuse of unsafe.Pointer` 错误导致静态检查失败。
  2. 在 `TestDeviceRemovalNotificationCarriesOnlyItsInterfacePath`（`native_test.go` 第 20 行）中，Go 堆分配的 `buf` 在求值 `uintptr(unsafe.Pointer(&buf[0]))` 后即不再被引用，且没有 `runtime.KeepAlive(buf)`；若进入 `deviceNotificationPath` 后发生 GC，`lp` 将悬空。
  3. 三个 HID 包的 `utf16FromPtr` 从 `SP_DEVICE_INTERFACE_DETAIL_DATA_W.DevicePath` 裸指针起无限向后逐字寻找 `\0`，未利用 `required` 缓冲区长度限制上界。
- **修复建议**：
  - `deviceNotificationPath` 接收 `unsafe.Pointer`（或对测试入参使用独立字节切片解析函数 + `runtime.KeepAlive`），内部使用 `unsafe.Add(ptr, 28)` 替代 `uintptr` 加法；对系统回调传入的原始 `LPARAM` 按 Go `syscall`/`unsafe` 惯用法集中封装以通过 `go vet`；
  - 用 `unsafe.Slice((*uint16)(unsafe.Add( unsafe.Pointer(&buf[0]), detailDevicePathOffset )), (int(required)-detailDevicePathOffset)/2)` 替代无界 `utf16FromPtr`。

---

### CR-05：HID 层 `lastErrno()` 单独调用 `GetLastError` 丢失真实错误码

- **涉及位置**：
  - [`internal/lamzu/hid_windows.go` 第 116–151 行](../internal/lamzu/hid_windows.go#L116)
  - [`internal/vaxee/hid_windows.go` 第 165–249 行](../internal/vaxee/hid_windows.go#L165)
  - [`internal/vaxee/identity_windows.go` 第 81–84 行](../internal/vaxee/identity_windows.go#L81)
  - [`internal/endgame/hid_windows.go` 第 113–148 行](../internal/endgame/hid_windows.go#L113)
- **根因分析**：
  Go 标准库 `(*syscall.LazyProc).Call` 在底层 `SyscallN` 返回时已紧邻读取了当前系统线程的 `GetLastError()` 并通过第 3 个返回值返回。上述代码丢弃了 `.Call(...)` 的第 3 个返回值，改为调用 `lastErrno()`（内部发起 `procGetLastError_HID.Call()`）：
  - 首次调用 `procGetLastError_HID` 时，`LazyProc.Find()` 内部执行 `GetProcAddress` 成功会将线程 `LastError` 覆盖为 `0`（实测 `CreateFileW` 报 `errno=2` 后首次调用 `lastErrno()` 返回 `0: The operation completed successfully.`）；
  - `engine.Run` 运行在普通 goroutine（未 `runtime.LockOSThread()`），两次 `Call` 之间可能被 Go 调度器迁移系统线程或插入运行时系统调用。
- **修复建议**：
  删除各 HID 包中的 `lastErrno()` 与 `procGetLastError_HID`，直接接收并返回 `r1, _, err := procXxx.Call(...)` 的 `err`（与 `internal/endgame/device_windows.go` 第 36、46 行保持一致）。

---

### CR-06：LAMZU `ReadBattery` 在 `FeatureLen == 64` 时请求偏移错位

- **涉及位置**：
  - [`internal/lamzu/battery_windows.go` 第 27–35 行](../internal/lamzu/battery_windows.go#L27)
- **根因分析**：
  同包的 `buildIncaCmdVal`、`ReadIdentity`、`QuerySetting` 均判断了 `flen == 65` 时 `off = 1`（首字节填 ReportID `0x00`）、`flen == 64` 时 `off = 0`。但 `ReadBattery` 直接按含 ReportID 的下标赋值 `set[3]=0x02, set[4]=0x02, set[5]=0x00, set[6]=0x83`。当 `dev.FeatureLen == 64` 时，实际发出的 payload 变为 `00 00 00 02 02 00 83`（右移 1 字节），设备不会返回 `0x83` 电量帧。
- **修复建议**：
  按 `off := 0; if flen == 65 { off = 1 }` 统一构造请求偏移（或复用 `buildIncaCmdVal` 辅助函数）。

---

### CR-07：`sameParameters` 字段范围与 `statusRefresh` 缓存同步问题

- **涉及位置**：
  - [`internal/hub/config.go` 第 234–240 行](../internal/hub/config.go#L234)
  - [`internal/hub/engine.go` 第 445 行、第 530–551 行](../internal/hub/engine.go#L445)
  - [`internal/hub/readback_windows.go` 第 97–110 行](../internal/hub/readback_windows.go#L97)
- **根因分析**：
  1. `sameParameters(brand, a, b)` 只为 `endgame` 限定了有效字段，对 `lamzu` 与 `vaxee` 直接比较 `a == b`：
     - 当 LAMZU 配置中 `p.Trajectory == ""`（表示保留固件当前轨迹）而鼠标支持 `TR/v1` 时，`ReadSettings` 会返回具体轨迹（`"smooth"` 或 `"stable"`）。`verifyApplied` 手动将 `actual.Trajectory` 置空规避了误判，但 `engine.go` 第 445 行同路径重连校验直接调用 `sameParameters("lamzu", actual, p)`，会恒判不等并触发多余重写；
     - 若配置文件中 `lamzu` / `vaxee` 条目残留了其他品牌的字段（如非零 `LOD` 或 VAXEE 非零 `Sleep`，`validateParams` 并未禁止），`verifyApplied` 会因无关字段不等报错 `"设置读回不一致"`。
  2. 当 `AutoEnabled == true` 时，切回主窗口触发的 `statusRefresh`（第 548 行 `d.Applied = &actual`）若发现硬件当前设置与 `e.last[d.ID]` 不一致（典型场景：LAMZU 魔改固件鼠标关机再开后 RAM 内轨迹回到 `stable`，但 USB 接收器一直插在电脑上未触发插拔通知），代码仅更新了展示用的 `d.Applied`，未清理或重发 `e.last[d.ID]`，导致后续前台切换回同一配置时也不会补写恢复。
- **修复建议**：
  - 在 `sameParameters` 中按 `lamzu`、`vaxee`、`endgame` 各自支持的字段逐项比对，并统一封装“未指定轨迹时不比较轨迹”的匹配函数供 `verifyApplied` 与 `engine.go` 共用；
  - `statusRefresh` 读回 `actual` 与期望 `p` 不一致时删除 `e.last[d.ID]`（在 `AutoEnabled` 开启时可在当轮或下次切换自动对齐硬件状态）。

---

### CR-08：Endgame Gear `Apply` 存在双重完整回读校验

- **涉及位置**：
  - [`internal/hub/devices_windows.go` 第 188–193 行](../internal/hub/devices_windows.go#L188)
  - [`internal/endgame/protocol.go` 第 245–258 行](../internal/endgame/protocol.go#L245)
- **根因分析**：
  `endgame.ApplySettings` 内部在发送完变更组后，已经执行了一次 `readProfile`（等待 350 ms + 读取 1041 字节配置报告）并严格核对了全部 6 项设置；返回 `WindowsHardware.Apply` 后第 192 行又调用 `verifyApplied(d, p)` -> `endgame.ReadSettings(d.e)`，再次执行 `checkMouse`（300 ms）+ `readProfile`（350 ms）。
- **实际影响**：
  每次切换配置对 OP1w 4K v2 产生双倍回读通信，额外增加约 650 ms 以上的阻塞式 HID I/O，延长 `Engine.io` 锁占用时间。（LAMZU 轨迹写入 `writeTrajectory` 内部 `ReadTrajectory` 与外层 `verifyApplied` 亦有同类重复查询。）
- **修复建议**：
  既然 `endgame.ApplySettings` 已内建完整回读核对（且单测已覆盖回读不一致报错），`WindowsHardware.Apply` 中 `endgame` 分支可直接返回 `endgame.ApplySettings(...)` 结果，避免二次 `ReadSettings`。

---

## 三、 中低优先级：UI 交互、高分屏与辅助工具问题

### CR-09：多品牌旧配置导入同名进程时，UI 无法区分品牌且删除会误伤

- **涉及位置**：
  - [`native_view_profiles_windows.go` 第 180–216 行](../native_view_profiles_windows.go#L180)
  - [`internal/hub/import_windows.go` 第 83–92 行](../internal/hub/import_windows.go#L83)
- **问题描述**：
  分别导入包含同一游戏（如 `cs2.exe`）的 LAMZU `.conf` 与 VAXEE `.conf` 后，`Config.Bindings` 会合法存在两条带 `Brand` 作用域的绑定（`cs2.exe|lamzu` 与 `cs2.exe|vaxee`）。但在「配置与联动」视图中：
  1. 程序卡片只渲染 `b.Process`，未展示 `b.Brand` 标签，两张 `cs2.exe` 卡片在界面上无法区分归属品牌；
  2. 点击单张卡片右上角删除按钮时（第 213 行），回调按 `binding.Process == b.Process` 过滤，会将另一品牌的同名进程绑定一并删除。
- **修复建议**：
  当 `b.Brand != ""` 时在程序卡片上附带品牌标识（如 `cs2.exe · LAMZU`），并将删除回调精确限定为 `binding.Process == b.Process && binding.Brand == b.Brand`。

---

### CR-10：150% / 200% 高分屏初始窗口缩放被封顶在 `1.25x`，且客户区被边框挤占

- **涉及位置**：
  - [`native_windows.go` 第 236–259 行](../native_windows.go#L236)
- **问题描述**：
  1. 程序已开启 `DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2`（`CreateWindowExW` 使用物理像素），但第 236 行写了 `scale := min(1.25, max(1.0, float64(dpi)/defaultDPI))`。在 4K 150%（144 DPI）或 200%（192 DPI）主屏启动时，窗口被限制在 `1600×1025` 物理像素，界面明显偏小；而将窗口跨显示器拖动触发 `WM_DPICHANGED`（第 352–357 行）时又会按系统建议矩形放大到真实 DPI 尺寸，启动与跨屏行为不一致。
  2. `CreateWindowExW` 传入的是外框尺寸（`1280*scale × 820*scale`），未调用 `AdjustWindowRectExForDpi` 由目标客户区 `1280×800` 反算窗口外框，导致客户区实际宽高比与逻辑画布 `1280×800` 存在轻微偏差。
- **修复建议**：
  按显示器真实 `dpi / 96.0` 计算目标客户区像素（结合屏幕工作区 `SPI_GETWORKAREA` 做上限裁剪以防超出小分辨率屏幕），再通过 `AdjustWindowRectExForDpi`（回退 `AdjustWindowRectEx`）求得窗口外框尺寸。

---

### CR-11：编辑态 `u.dirty` 缺少放弃/重置出口

- **涉及位置**：
  - [`native_widgets_windows.go` 第 875–884 行](../native_widgets_windows.go#L875)
  - [`native_actions_windows.go` 第 292–301 行](../native_actions_windows.go#L292)
  - [`native_windows.go` 第 633–647 行](../native_windows.go#L633)
- **问题描述**：
  只要用户在 `EDIT` 输入框内触发过 `enChange`（哪怕把 `"30"` 改成 `"300"` 后又退格回 `"30"`，或输入非法字符后点击关闭收进托盘导致 `suspendCanvas` 销毁输入框回退显示），`u.dirty` 都会一直保持 `true`。界面未提供“放弃更改 / 还原”按钮，而导入/导出配置均被 `requireClean()` 拦截提示“请先保存更改”，用户若不想覆盖保存，只能完全退出程序。
- **修复建议**：
  提供放弃未保存修改的操作（如顶栏处于 `u.dirty` 时提供「重置」按钮或快捷键），并在 `u.config` 与 `e.text` 实际与已提交 `u.state.Config` 完全一致时自动归零 `u.dirty`。

---

### CR-12：CLI 工具、设备标识与仓库维护细节

1. **`cmd/verify` 基线输出目录缺失时静默丢文件**：[`cmd/verify/main_windows.go` 第 24、47 行](../cmd/verify/main_windows.go#L24) 默认写入 `research/hardware-verification.json`，未预先 `os.MkdirAll(filepath.Dir(*output), 0700)` 且 `_ = os.WriteFile(...)` 忽略了写盘错误；在新克隆仓库直接运行会静默丢失基线文件。
2. **`cmd/readback` 多同型号设备键冲突**：[`cmd/readback/main_windows.go` 第 43 行](../cmd/readback/main_windows.go#L43) 直接用 `out[identity.Model] = pages`，接入两只同型号 VAXEE 鼠标或设备休眠（`Model == ""`）时会发生键值覆盖。
3. **`assignDeviceIDs` 冗余哈希与 `serial+path` 组合稳定性**：[`internal/hub/devices_windows.go` 第 62、93、116、148–159 行](../internal/hub/devices_windows.go#L148) 在枚举循环内计算的 `deviceID` 均被末尾 `assignDeviceIDs` 覆盖；且 `"serial:" + d.serial + "|path:" + d.path` 同时绑定了序列号与路径——既无法跨 USB 口迁移身份，反而一旦某次枚举时 `HIDSerial` 因句柄繁忙偶发返回空串，同一接口设备的 `ID` 会改变并导致自定义名称与独立配置失效。
4. **旧配置解析 `parseInt` 无溢出检查**：[`internal/lamzu/config.go` 第 312–325 行](../internal/lamzu/config.go#L312) 与 [`internal/vaxee/config.go` 第 331–344 行](../internal/vaxee/config.go#L331) 手写 `n = n*10 + int(ch-'0')` 未检查 64 位整数溢出，改用 `strconv.Atoi` 更安全。
5. **旧脚本与未忽略压缩包**：旧 `tools/ui-walk.ps1` 硬编码 `H:\CodeFromGithub\...` 本地路径及 v0.1 旧版坐标（现已删除，由 [`tools/capture-qa.ps1`](../tools/capture-qa.ps1) 取代）；工作区根目录的 `CHS.zip` 已由 [`.gitignore`](../.gitignore) 排除。

---

## 建议修复顺序

1. **第一批（正确性与安全）**：修复 **CR-01**（`Apply` 成功状态）、**CR-02**（三品牌统一休眠与唤醒恢复）、**CR-03**（Win64 Raw Input 返回值判断）、**CR-04**（消除 `go vet` 报错并补齐 `KeepAlive`/切片边界），并同步补充回归单测。
2. **第二批（协议与性能）**：修复 **CR-05**（改用 `Call` 原生 `err`）、**CR-06**（LAMZU 64B 电量请求偏移）、**CR-07**（`sameParameters` 与 `statusRefresh` 一致性）、**CR-08**（移除 Endgame 重复回读）。
3. **第三批（体验与工程清理）**：处理 **CR-09 ~ CR-12**（同名品牌绑定区分、高分屏窗口尺寸换算、脏状态重置按钮及 CLI/脚本清理）。
