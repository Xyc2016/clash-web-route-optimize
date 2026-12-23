# Clash Route

为 macOS 和 Windows 上的 Clash Verge Rev 自动选择线路。一个 Go 程序负责巡检、测速和故障切换。运行时不需要 Python、SQLite 或额外的配置文件。

## 快速使用（macOS）

安装 Go 1.23 或更新版本，启动 Clash Verge Rev，在项目目录执行：

```sh
go build -o clash-route .
./clash-route --health --dry-run
./clash-route --service github --dry-run
```

试运行会发起网络请求，跳过切换和本地历史写入。去掉 `--dry-run` 后，程序可修改分组并保存到当前订阅的 `profiles.yaml`。无参数运行一轮优化，`--health` 仅巡检和修复，`--daemon` 持续运行。可以重复传入 `--service`。

| 服务 | 必须已有的 Selector |
|---|---|
| github | GitHub |
| google | GoogleSearch |
| google-all | Google |
| cloudflare | Cloudflare |
| final | Final |
| x | Twitter |
| meta | Meta |
| dxstudio | DXStudio |
| fal | Fal |

默认检查前六组（不含需显式传 `--service meta`、`--service dxstudio`、`--service fal` 启用的分组，避免影响未配置对应分组的环境）。请确认当前订阅的 selected 列表已有对应条目，且规则将探测域名分配到对应分组。默认控制套接字为 `/tmp/verge/verge-mihomo.sock`，代理为 `http://127.0.0.1:7897`。可通过 `--socket`、`--proxy-url`、`--profile` 指定其他路径或地址。

## 订阅节点限制

Windows 默认启用 `--subscription-nodes`，macOS 可显式启用。程序读取当前 Verge 原始订阅，按顺序匹配探测地址与同组增强规则中的域名，取各自策略组直接列出的节点交集，再与运行中选择器的实际节点取交集。不会展开嵌套组。切换前重新读取订阅。没有共同节点、命中直连或无法读取订阅时停止本轮切换并记录错误。

支持 DOMAIN、DOMAIN-SUFFIX、DOMAIN-KEYWORD 和 MATCH。按域名筛选时跳过 IP-CIDR、IP-CIDR6 和 GEOIP。可用 `clash-route.exe --allowed-host example.org --allowed-host api.example.org` 查询订阅交集，附加 `--allowed-group` 可计入该组的增强域名。交集只限制选点范围，涉及地区或账号权限的服务仍需单独验证。

## Windows 使用与登录自启

在项目目录用 PowerShell 执行以下命令。先检查分组和订阅，再按需安装后台任务。

```powershell
go build -o clash-route.exe .
.\optimize.cmd --dry-run
go build -ldflags="-H=windowsgui" -o clash-route-daemon.exe .
.\install-windows.ps1
```

Windows 默认使用命名管道 `\\.\pipe\verge-mihomo` 和 `%APPDATA%\io.github.clash-verge-rev.clash-verge-rev\profiles.yaml`。`optimize.cmd` 和计划任务都检查 GitHub、GoogleSearch、Google、Cloudflare、Twitter、Meta、DXStudio 和 Fal，保留 Final 的原有策略。直接运行程序且不指定服务仍会检查默认六组。

安装脚本会立即启动任务，并在当前用户登录 30 秒后自动启动。后台日志写到 `%USERPROFILE%\.local\state\clash-web-route-optimize\daemon.log`，每 8 MiB 轮转，保留上一份。更新前先停用并删除旧任务，再重新编译和安装。以下命令也可用于卸载自启。

```powershell
Stop-ScheduledTask -TaskName 'Clash Web Route Optimize'
Unregister-ScheduledTask -TaskName 'Clash Web Route Optimize' -Confirm:$false
```

## macOS 登录自启

先停用旧版定时任务，避免两个版本同时切线。首次安装和更新都执行：

```sh
./install.sh
tail -f ~/Library/Logs/clash-route.log
```

脚本编译到 `~/.local/bin/clash-route`，生成并加载一个 LaunchAgent。卸载自启时执行：

```sh
launchctl bootout "gui/$(id -u)/local.clash-route"
rm ~/Library/LaunchAgents/local.clash-route.plist
```

## 选线规则

- 每分钟轻量巡检，失败 3 秒后复核。优先尝试其他 IPv4 入口，最多探测 12 个备用节点。入口根据 Verge 生成配置和本地 DNS 推断。
- 每 20 分钟按最近 4 小时的域名延迟排序，半衰期 1 小时，失败计 4000ms。每次只测一个节点的多个目标，全部不超过 350ms 即尝试验证。连续失败的优化每分钟重试一次，最多追加 3 次。
- 健康线路切换后保护 30 分钟，通常要求提速超过 40ms。通过本地代理复核后保存选择，失败时检查当前选择并尝试回滚。历史和锁位于 `~/.local/state/clash-web-route-optimize/`，按服务使用独立 JSON 文件。

当分组当前选择的是另一个策略组时，优化前会测量该组的延迟。组测速失败时，如果实际访问正常，就保留当前选择。日志记录各域名测速、验证失败、切换和保留原因。macOS 仍由 LaunchAgent 收集日志。

开发检查使用 `go test -race ./...` 和 `go vet ./...`。测试使用模拟控制器和临时配置。
