# ILS 项目服务 / Project Service Registry

## 使用方式

管理员验证后，在全局功能中选择 **项目服务**（`#/project-services`）。页面展示所有 ILS 注册项目、已登记本机服务、TCP 端口、可达性、LaunchAgent 进程状态、PID、采样时间与已授权操作。只有当前页可见且已登录管理员时每 15 秒自动读取状态。登记不存在的项目仍显示「无登记服务」，不等同于项目没有进程。失败的采样不会继续展示旧操作按钮。

设备、OTA、构建、发布历史数据均独立，不被这个功能修改。服务仅观察本机，不从发布包记录或任意同名进程猜测绑定。

## 所有者本机登记（默认只读，不从浏览器写入）

以 ILS 运行用户身份创建 `.localservice/project-services.json`（如果另外指定了 `-data`，则放其数据目录）；文件必须是本用户所有的普通文件，权限 `0600`，不得使用符号链接。先确认项目 ID（GET /api/projects）、服务真实身份、依赖和端口。登记示例（sample-project 需要替换为真实已注册项目；端口及 label 都需要独立核实）：

~~~json
{
  "version": 1,
  "services": [
    {
      "id": "sample-agent",
      "project_id": "sample-project",
      "name": "项目本机服务",
      "kind": "launchd",
      "label": "com.ioant.sample.service",
      "allow_control": false,
      "ports": [38493]
    },
    {
      "id": "sample-port",
      "project_id": "sample-project",
      "name": "非 launchd 管理的服务（仅观察）",
      "kind": "observe",
      "ports": [18542, 18543]
    }
  ]
}
~~~

配置每次读取时重新验证。没有文件时，默认不执行任何命令；未知项目、重复 ID/label、非法端口、未识别字段、任意 shell/command 等导致登记拒绝。查不到数据时状态为「待核实」，不当作停止。

- `observe`：对指定 loopback TCP 端口做有时限的连接探测。即使可达也**不代表身份、业务健康或正在运行的特定进程**。不提供控制。对于不是 LaunchAgent 管理的稳定本机服务，可选 `process_command_sha256`：所有声明监听端口必须归属于同一 PID，且该 PID 属于 ILS 运行用户、完整命令行 SHA256 与本机登记完全匹配，才显示「进程身份已核实」。在本机已核对 PID 后获取哈希：`ps -ww -p <已核实PID> -o command= | python3 -c 'import hashlib,sys; print(hashlib.sha256(sys.stdin.read().strip().encode()).hexdigest())'`。不保存或返回原始命令行及参数，匹配失败回落为仅端口观察，不会自动接管 PID、启停或重启它。
- `launchd`：仅允许 `com.ioant.*`、当前非 root 用户的 GUI LaunchAgent，并默认固定使用 `~/Library/LaunchAgents/<label>.plist`。对于已存在于本机项目运行目录的 LaunchAgent，可由 owner-local 登记提供绝对 `local_plist_path`（只能在 `~/Library/Application Support` 或 `~/Documents/workspace` 下，必须额外精确固定 `plist_sha256`，禁止符号链接）；浏览器无法提供或改变此路径。核验真实路径、所有权、写权限、plist Label，以及已加载任务的 launchd 路径和类型。读取不输出原始 launchctl 环境信息。仅探测本机实际分配的 LAN/Tailscale/loopback 数字地址。声明的端口仅当可达并且由核实 PID 监听时显示「监听已核实」；不冒充 HTTP 业务健康探针或声称子进程监听的身份已核实。计划任务可能已加载但未运行，不能当作永久离线。
- 控制默认关闭。仅在本机所有者确认确实允许该服务启停（并且没有业务任务锁、实盘交易或其他高风险操作冲突）时，加入 `"allow_control": true` 和 `"plist_sha256": "<实际 plist SHA256>"`。在本机使用 `shasum -a 256 ~/Library/LaunchAgents/<label>.plist` 获取实际哈希。文件修改后即禁止控制，重新核实登记后才能恢复。不要把所有拥有相同前缀的服务批量设为可控，不要把 ILS 自身、未经核验的共享基础设施、交易服务、远程节点加入控制。
- 未登记的项目服务可先通过只读端口观察；要支持启停，应独立完成可靠的 LaunchAgent 迁移、工作状态与数据持久化核验，再正式登记。项目服务管理不会主动迁移、创建 LaunchAgent 或修改系统权限。

每行启停/重启前有确认框。服务器必须再次验证管理员令牌、对应项目和服务、观察版本、文件哈希、已加载路径、当前 PID；不接受任意 PID、shell 命令、可执行路径、远程主机。只调用系统 launchctl 的固定操作：对已加载任务停止使用 `bootout gui/UID/label`；启动按需用 `bootstrap gui/UID <固定路径>` 并使用 `kickstart`；重启使用 `kickstart -k`。停止是卸载本用户 domain 当前任务，并不禁止后续登录时由系统配置重新加载；不更改全局 disable 状态。端口冲突或未知状态禁止启动。若 CLI 已退出但没有明确状态回执，页面显示待核实；只刷新、不自动重放。

操作前的审计记录（项目 ID、服务 ID、动作、观察版本、时间）写入本机 `project-service-audit.jsonl`，仅所有者可读。操作后附独立状态和 verified，未成功写入操作前记录则禁止控制。审计不包含令牌、私钥、原始进程环境、业务数据。此功能既有 ILS 管理员身份控制之外，还需所有者本机登记授权。

## API（管理员）

- `GET /api/project-services`：完整注册项目、服务状态、检查时间、可执行动作与观察版本。
- `POST /api/projects/{project}/services/{service}/control`：唯一允许的 body 为 `{"action":"start|stop|restart","expected_revision":"<GET返回的revision>"}`。控制请求绑定观察时点，过期/越权/登记失效拒绝执行；结果包含 `verified`、`message` 与最新 `service`。请求超时、进程变化或无回执不能被客户端解读为成功或自动重试。

## 验收与发布

先用独立数据目录和测试进程运行候选 ILS。验证无管理员时 API/路由不可操作，所有注册项目可见，未核实与真实监听区分，错误/超时无自动重试，跨项目拒绝、旧版本拒绝、未授权/签名改变拒绝、审计记录持久化；仅对可丢弃的测试 LaunchAgent 测试实际启停。生产服务的控制开关必须逐个核验，不应把现有生产服务用作故障注入对象。

## 2026-12-25 生产交接
- 服务登记正式上线：10 个项目、22 个服务，21 个运行、16 个核实监听、7 个精确固定且可手动控制的 LaunchAgent。孤立测试任务真实启动/停止/重启；现有关键服务仅观察。guest 无管理员权限，历史发布及测试记录保持。
- 新包：FreeMaster Mac 141、WinCat Mac 2449、IWB Mac 2724/iOS 2725、Sowhat Mac+iOS 984、Clip Mac+iOS 677、BE FAMOUS iOS 599、BlockUWorld iOS 2005、ChatDock Mac+iOS 1772、Black Relay Mac+iOS 1498、NetScale Mac+iOS 2366。16 个实际下载范围响应 206，iOS OTA manifest 200、IPA 206。手机实际安装验收仍待用户。
- NetScale 的构建路径/ABI修复来自其独立候选分支，未改原 VPN 服务。Sowhat/IWB OTA SSH 目录仅修复两个指定目录的所有者，无递归或权限放宽。既有旧发布未删除。
