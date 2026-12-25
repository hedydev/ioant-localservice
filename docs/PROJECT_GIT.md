# ILS · Git 项目（ILS-05）

## 功能边界

管理员 → 全局功能 → **Git 项目**（`#/project-git`）。注册项目列表只读显示实际工作树、当前分支及 HEAD、Git 可见已跟踪/未跟踪变更数、来源、采样时间。开发源码与 ILS 构建工作树独立标记；同一目录不会重复显示。构建工作树 Detached HEAD 显示为固定提交，构建指定分支仍显示但不将缺少当前分支误判为分支不一致；关系尚待核实。额外工作树必须由本机所有者逐一登记。Git-only 项目不成为构建、发布、服务项目，原有 API 与数据保持不变。

页面进入及「刷新本机」只读取本地工作树与短时缓存（15 秒）。**不会自动发起远程请求**；每个项目点击「查询远程」才执行一次 `ls-remote`，查看远端实际 branch tips 和默认分支。全局单一在途检查、单项目重复请求最短 10 秒、5 秒单次命令时限、18 秒全局时限，最多 120 个分支；超过上限/超时显示待核实、不会暗示已完整扫描。远程数据成功后有效 5 分钟；过期或失败清除远程分支头及计算结果，不把旧值当作当前状态。最后成功时间与最后尝试时间分别保留。页面不自动读取所有项目远程，也不会在后台轮询。

分支明细显示本地分支与真实查询远程的同名分支头、同名分支本地超前/落后数；相对远程默认基准的提交图关系（相同/已包含/可快进/分叉）。基准默认远程 HEAD，HEAD 无法确认时仅在实际存在 `main` 时明确以 `main` 比较。相对基准使用远程头，只有远端无同名分支才使用本地头。未知 commit、浅克隆、替换历史/外部 graft、超时、不匹配 origin、远程失败等均不得推断安全合并；**可快进只是提交图关系，不是代码审查、冲突判断或合并许可**。不执行 fetch、pull、switch、checkout、merge、push、删除、自动修复或 Git 配置写入。子模块工作树内容不纳入计数；外部 clean/process filter 存在时不执行状态检查，数字显示 `—`。

## 所有者本机登记

ILS 原有 `build-sources/{id}.json` 仅代表发布构建工作树，不自动猜测开发目录。为独立登记开发路径和额外 Git-only 项目，应用数据目录内创建 **`project-git-sources.json`**（本机所有者普通文件，权限 `0600`，禁止符号链接）。示例：

~~~json
{
  "version": 1,
  "sources": [
    {
      "project_id": "registered-project-id",
      "path": "/Users/example/Documents/workspace/development-repo",
      "origin": "github.com/example/repo",
      "worktrees": ["/Users/example/Documents/workspace/reviewed-feature-worktree"]
    },
    {
      "project_id": "git-only-project-id",
      "name": "Git-only Project",
      "path": "/Users/example/Documents/workspace/git-only-repo",
      "origin": "github.com/example/git-only-repo"
    }
  ]
}
~~~

实际路径必须是当前 ILS 运行用户 `~/Documents/workspace/` 内的绝对、真实、明确目录，不允许符号链接、目录遍历、可被组/其他用户写入的根目录；Git 元数据和 linked-worktree commondir 也必须在允许范围。项目 ID 用现有 ILS ID 或独立 Git-only slug（小写字母/数字/连字符/下划线，最多 63 字符）；一个明确 GitHub origin 仅对应一组，大小写归一、小写、不带 `.git`。额外工作树与主开发目录必须是同一个实际 origin；最多 64 个登记、100 个明确路径，每个最多 3 个额外路径。无注册表、无路径、无 Git、缺失 origin 或来源不匹配均有区别，不自动遍历 home 或搜索其他工作树。只有确认用户拥有、应在 ILS 显示的仓库才登记。无独立源登记的 ILS 项目仍显示构建工作树。

远程只支持标准 GitHub SSH / HTTPS origin；严格解析 sanitized identity，拒绝带用户密码、query、任意主机/传输/自定义命令。HTTPS origin 也只通过归一后的同一个 GitHub 仓库身份使用 SSH `ls-remote`（界面保留真实配置的 origin transport；从不改写仓库 origin，亦不触发 HTTPS 凭据交互）。SSH 固定系统二进制、禁交互、严格已知主机、禁止更新主机密钥及端口转发，使用已有本机身份（无密码提示）；若需自定义 SSH 配置、没有可用 SSH 身份或网络不可达，显示远程未核实，而不是修改身份设置。局部 Git 检查禁用可选写锁、钩子、fsmonitor、自动 lazy fetch 和外部网络传输；拒绝非预期 include、外部对象库。Git 输出有大小上限，API 不返回原始 stderr、完整命令、credential、文件名列表、绝对外部路径或 token。只显示登记目录名称、归一仓库身份、分支名、SHA 和统计。此页不复制 Dev Center 的 Git 操作能力。

## API（仅管理员）

- `GET /api/project-git`：全部注册项目和明确 Git-only 登记的本机/缓存汇总。无网络。
- `POST /api/projects/{project}/git/refresh`：无自定义参数，只对已登记项目检查本机并查询固定 origin 的远端 refs。请求不创建或改变仓库、分支与发布记录。返回仅该项目。
- 两个接口需要已有 ILS 管理员 Bearer token；访客、未知项目、无效本机登记、并发检查拒绝。使用原有 CSRF/认证边界。

## 验收

本功能以候选独立服务数据目录验收；不动正式服务和任何业务仓库内容。测试使用独立 Xcode 之外的 Git fixtures（干净/脏、detached、非 Git、路径越界、源不匹配、外部 filter/include、远端分叉/快进/已包含/缺失对象、失败不留陈旧远端、重复查询与单飞、Git-only 与发布注册分离、访客拒绝、旧 API 不变）。实际所有正式登记与运行环境的 SSH 认证可用性需要部署后逐项目核验，远端状态未知时仍能查看本机信息。

### 2026-12-25 独立候选验收记录

- 全量 Go 测试通过（172 个顶层测试，含新增 Git 检查及嵌套路由/安全用例）；实际 Chrome 桌面与模拟 iPhone 13 viewport，访客隐藏入口且 API 返回 401。
- 独立数据目录导入已核对的 28 个项目：10 个 ILS 发布、18 个 Git-only。43 个角色工作树观察（同目录双角色在 UI 合并）：41 可读取，2 个实际 detached，0 超时/路径无效/origin 不匹配；冷启动列表 6.95 秒，缓存读取 0.002 秒。实际 BR 与 CD 的开发、发布、额外工作树及分支分别展示。
- 首次加载 28 项未发起远程请求；仅点击一个 Git-only 的实际 HTTPS origin（Aureate）后通过同仓库身份 SSH 成功获取远程 refs，原始 origin 及 `.git/config` SHA256 前后不变。此前实际查询 Hero Skills 得到 15 条远端分支、17 条本地/远端合集，显示基准及本地超前/落后。已核验桌面/手机无页面横向溢出；退出管理员不显示管理入口。
- 本次只创建隔离候选和临时验证数据，无正式 ILS 重启、无源仓库切换、提交、推送、fetch、合并或业务数据修改。未查询其余 26 个仓库远程、未对远程合并权限/CI 状态作推断；正式部署及全量远端状态由实际使用时按需核验。

### 2026-12-25 08:18 正式交付

- 正式源码 8856a84，最终候选重新执行 Git overview 单元与 Web UI 测试并编译。正式服务安全替换，启动前 119 个历史构建均结束；实际 367 个发布/内部测试记录前后一致，16 条项目/平台游客下载范围请求 206。原项目服务/OTA/构建配置保留。
- 业主本机清单实际登记 28 项（10 发布 / 18 Git-only，5 额外工作树）；正式管理员接口真实返回 41 可读取、2 固定提交，首屏没有自动远程查询。访客 Git GET/POST 返回 401。真实 Aureate HTTPS 源按同一身份 SSH 查询到 2 个分支。
- 正式发布后页面仍为只读；未更改任何业务项目 Git 配置、未执行合并/推送（除本 ILS 源码及文档 Git 交付）。仅管理员按需查询远端。
