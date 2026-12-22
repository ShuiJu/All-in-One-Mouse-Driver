# OP1w 4K v2 支持
## Goal
接入 LOD、轮询率、强制最高帧数、Motion Sync、Power Saving、Deep Sleep，提供用户指定的日常/游戏预设，并接入用户产品图片。
## Next Step
修复和验证已完成，交付 build/MouseHub-cachefix.exe。
### Phase 1: 协议与结构分析
**Status:** complete
### Phase 2: 协议、配置、UI 集成
**Status:** complete
### Phase 3: 测试、构建、文档
**Status:** complete
## Errors / Resolutions
- 无可用 REA native engine / MCP：使用已安装 CLI 资源证据及本地 pefile / Capstone，不改全局安装。
- 初始 worker 模型不可用：按技能的独立分工指引使用可用角色继续。
- Python shell quoting / GBK：保存脚本并显式 UTF-8。
- Get-PnpDevice 拒绝访问：改用项目原有 Win32 HID 枚举，实物只读成功。
- 默认 Go cache 权限失败：改用工作区 build/go-cache。
- 实物 A0 大报告返回 A1 头：按官方行为兼容并增加实物格式回归测试。

### Phase 4: 修复设备变化通知导致重复应用
**Status:** complete

要求：已成功应用的日常/竞技参数未改变时，后续检查和无关设备通知不重复Apply；实际重连仅处理对应鼠标。

### Phase 5: 推送远端并发布 V0.1.1
**Status:** complete

用户明确授权推送仓库和发布。已核对远端master=本地HEAD，最新V0.1.0，补丁版本为V0.1.1。
