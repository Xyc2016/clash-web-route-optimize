# Clash Web Route Optimize

为 macOS 上的 Clash Verge Rev 按服务选择线路。每分钟检查当前线路，每 20 分钟根据近期表现重新选线。使用 Python 3.9+ 标准库、系统 curl 和 launchd。

## 先试运行

启动 Clash Verge Rev，确认已启用规则模式，且需要优化的域名确实经过对应的 Selector 分组。程序使用本机 Unix socket `/tmp/verge/verge-mihomo.sock` 和 HTTP 代理 `127.0.0.1:7897`。可用 `--socket`、`--proxy-url` 和 `--profile` 覆盖默认路径。

```sh
/usr/bin/python3 -m unittest discover -s tests
./clash-web-route-optimize --service github --dry-run
./clash-web-route-optimize --health --dry-run
```

测试使用模拟节点。试运行会发起网络请求，跳过切换和本地历史写入。去掉 `--dry-run` 后，程序可以切换分组并将验证通过的选择保存到当前订阅的 `profiles.yaml`。

| 参数 | 对应分组 |
| --- | --- |
| `--service github` | GitHub |
| `--service google` | GoogleSearch |
| `--service google-all` | Google |
| `--service x` | Twitter |
| `--service cloudflare` | Cloudflare |
| `--service final` | Final |

可重复指定服务。默认检查全部六组。若本机分组名称不同，请先调整脚本中的 `SERVICES` 或在定时任务模板中限定服务范围。项目不包含订阅或分流规则。

## 工作方式

- 每分钟通过本地代理发起 HEAD 请求，Cloudflare 使用小型 GET。失败后等待 3 秒复核，确认异常才探测备选，优先尝试其他入口。切换后验证失败时尝试恢复原选择。
- 常规优化按订阅、域名和节点统计最近 4 小时的延迟，权重半衰期为 1 小时，失败按 4000ms 计。按组内最差域名得分排序，逐个节点并发测试该组目标。全部目标不超过 350ms 即进入验证，验证失败再继续。
- 切换后健康线路保留 30 分钟。默认提速门槛为 40ms。历史数据库和锁放在 `~/.local/state/clash-web-route-optimize/`。入口识别依赖 Verge 生成的 YAML 格式及本机 IPv4 解析，无法保证不同入口拥有独立上游。

## 安装后台任务

以下命令适用于首次安装。模板使用系统 Python，生成器遇到同名 plist 会停止，避免覆盖已有任务。加载后立即执行。

```sh
mkdir -p "$HOME/.local/bin"
install -m 700 clash-web-route-optimize "$HOME/.local/bin/"
/usr/bin/python3 render_agents.py
for task in health optimize; do
  launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/local.xyc.clash-web-route-$task.plist"
done
tail -f "$HOME/Library/Logs/clash-web-route-health.log"
```

常规优化日志在 `~/Library/Logs/clash-web-route-optimize.log`。仅更新脚本时重新执行 install 即可，下一轮任务自动使用新版本。

如需停止并取消登录自启，卸载这两个任务并移走对应文件。

```sh
mkdir -p "$HOME/Library/LaunchAgents.disabled"
for task in health optimize; do
  file="$HOME/Library/LaunchAgents/local.xyc.clash-web-route-$task.plist"
  launchctl bootout "gui/$(id -u)" "$file" && mv -n "$file" "$HOME/Library/LaunchAgents.disabled/"
done
```
