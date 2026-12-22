# Findings
项目为 Go / Win32，现有 lamzu、vaxee 协议与 hub 配置/设备抽象。REA MCP 不可用，已安装 rea CLI 6.4.0。
已从官方工具资源提取内嵌 DLL（build/op1-analysis/device.dll），SHA/资源树由 REA inspect-pe-resources 保存于 resources.json。主 EXE 自己实现 OP1w 专用 HID，不能照用内嵌旧 DLL 的通用 x2 命令。
主EXE 0x403d10: A1 12 查询，A0 0x411读，payload0x10起1024字节，parse0x4041e0。
0x404720: 写传感器/LOD A1 14 0f 1c + payload0x10，映射函数0x404ce0。
0x404b80: 写性能 A1 15 0f 0a + payload0x10，保留其他参数很重要。
官方资源：省电/深睡范围均1..120分钟，均可独立关闭；LOD选项含0.7..1.7和2.0mm，待控制映射确认。
技能建议独立分工：UI、hub集成和两项只读协议分析已分配，主agent负责最终协议实现/测试构建。初始worker模型不可用，改用可用角色后继续。

最终事实：正常设备 VID 3367，wired PID1984，receiver1970，拒绝引导1983/1969；FF01:0002，featureLen1041。旧DLL中的22D4不适用。raw字段/虚拟地址、Glass模式LOD限制和用户预设见docs/op1w-4k-v2.md。
实物只读成功，配置为4000Hz/LOD0.9mm/maxfps开/MS关/PS关/DS3min。A0请求可返回A1头。发现官方工具在运行，未关闭、未写设置。
图片源鼠标图片/OP1w4Kv2.jpg转换透明asset并嵌入。UI截图已搬至build/op1-analysis/ui-evidence/native-ui，避免将二进制证据留在未忽略计划目录。

重复应用根因：nativeWndProc将全局DBT_DEVNODES_CHANGED(wParam7)和任意HID插拔都交给DevicesChanged；engine.step看到topologyChanged就清空全部e.last，导致所有鼠标相同参数重新Apply并生成成功事件。当前前台状态刷新本身保留last，不是该条原因。运行日志文件仅有历史LAMZU内容，没有截图时刻触发记录；结论来自明确代码路径及待加入复现测试。
