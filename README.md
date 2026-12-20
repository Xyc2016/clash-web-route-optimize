# Clash Route

为 macOS 上的 Clash Verge Rev 自动选择线路。一个 Go 程序负责巡检、测速和故障切换。运行时不需要 Python、SQLite 或额外的配置文件。

## 快速使用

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

默认检查全部六组。请确认当前订阅的 selected 列表已有对应条目，且规则将探测域名分配到对应分组。默认控制套接字为 `/tmp/verge/verge-mihomo.sock`，代理为 `http://127.0.0.1:7897`。可通过 `--socket`、`--proxy-url`、`--profile` 指定其他路径或地址。

## 登录自启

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

开发检查使用 `go test -race ./...` 和 `go vet ./...`。测试使用模拟控制器和临时配置。
