# Progress
已检查工作树，原有未跟踪的一些对话历史.txt 保留。
## Errors / limits
REA doctor reported no native decompiler engine / no active Codex MCP registration; retained installed CLI resource inspection and used local pefile/capstone static disassembly. No global setup changed.
Python command quoting then default GBK decoding failed while generating HID boilerplate; fixed with saved script and explicit UTF-8.
Get-PnpDevice read-only inventory denied by sandbox; no device write attempted.

完成：独立endgame协议、hub配置迁移/读回/恢复、原生UI/产品图片、冲突检测、读回/验收CLI和说明文档。
最终检查：go test -count=1 ./...通过；后续协议时序微调后build.ps1内go test ./...再次通过，已构建build/MouseHub.exe；git diff --check通过。
构建SHA256：4d3c3aaa95b0c11af1332393c65a82ab44a550ceda59fadf1e20b3460a611a1f
没有执行硬件设置写入、配对、刷写或重置。原有用户对话历史文件保留。

最终提示文案已区分官方配置工具冲突；再次build.ps1全部通过。最终构建SHA256：92253187c0f13b928524882972a929a0fc93df4e7882f57e4077f970c980d39f

修复重复应用：移除topologyChanged全量清缓存；忽略DBT_DEVNODES_CHANGED全局广播，接口移除附带路径。重复发现/状态刷新保持成功缓存，真实同路径重连只读核对对应设备，参数一致不Apply，重置后仅Apply该设备。新增日常/竞技重复通知、无关设备、对应鼠标重连测试及Win32通知路径ABI测试；LAMZU重连旧测试调整为仅一台。go test -count=1 ./...全通过；git diff --check通过。构建build/MouseHub-cachefix.exe，未关闭现有进程或写入硬件。SHA256=4ecb720e1e153f3fd1f1c665f01d2f6ebea7b5882bbd1e806cb4f2bb2b623565

发布完成：本地提交/远端master/V0.1.1均为bcad56f1b4c8da789e9bdc83984bc7468fc67b8d。Git推送408/连接失败后通过GitHub API逐个SHA校验Git对象并force=false更新，同一提交未变。V0.1.1已正式发布并为latest，附件4070400字节，服务端SHA256=50e525c962793518ed603bdab1aeb7bfd70749c49a81d65ca62f5c01347c9c4a匹配本地。无认证公开API读取确认中文说明无替换字符、非draft/prerelease，附件uploaded。URL=https://github.com/ShuiJu/All-in-One-Mouse-Driver/releases/tag/V0.1.1
