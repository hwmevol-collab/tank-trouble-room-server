# 自建六位房号服务器

客户端没有内置公共服务。只用局域网或虚拟局域网 IPv4 直连时不需要部署。房号模式需要自建 WSS 和双方可达的 ICE 服务，客户端在「好友联机 → 六位房间号 → 添加服务器」填入相同地址即可，不需要重编译。

## 独立 Linux 主机

需要有授权的公网 IPv4、域名 A 记录、Docker Compose、Python 3，审核并固定镜像版本。服务器只需要 server、deploy。80/443 TCP 用于 Caddy 的 TLS 和 WSS，3478 TCP/UDP、49170–49369 UDP 用于 coturn；Go 8787 只监听回环。检查云安全组、主机防火墙及出口预算。若为云端一对一 NAT，另加 --bind 本机网卡IPv4。以下脚本只生成配置，不修改防火墙和 DNS。公网测试前核对 [coturn 参数](https://github.com/coturn/coturn/blob/master/examples/etc/turnserver.conf) 与 [Caddy TLS](https://caddyserver.com/docs/automatic-https)。

```sh
python3 deploy/configure.py "$ROOM_DOMAIN" "$PUBLIC_IP" --allocations 8 --capacity 1024000
python3 deploy/grants.py .local/access init
# 准备好私有状态目录的权限、TURN_TX_COUNTER 和 MONTH_BYTES，详见 ACCESS.md
rooms() { docker compose -f deploy/compose.yml -f deploy/private.yml "$@"; }
rooms config --quiet
rooms up -d --build
curl -fsS "https://$ROOM_DOMAIN/healthz"
curl -fsS http://127.0.0.1:8787/stats
rooms logs --tail 20 directory relay
rooms stats --no-stream
```

**部署前请先读 [授权和计量](ACCESS.md)。** private.yml 是私服访问控制必需的覆盖文件。前述配置限制的是分配数和带宽，并非容量保证。TURN 通过认证的 UDP/TCP 服务，不包括 5349 TLS。Caddy 只代理 /signal 与 /healthz。目录只负责信令；房主权威模拟，每个客机独立三条 DataChannel。未提供托管服务、账号注册或计费功能。

管理命令：rooms stop、rooms start、rooms restart。更新镜像或环境使用 rooms up -d --build --force-recreate，会使现有内存房间中断。备份 .local 及 Caddy 的证书卷，严禁打包进客户端或仓库。生成可分享的服务器配置码：在有 scripts 的工作副本中执行 `python scripts/configure_room.py --url wss://你的域名/signal`。配置码不带口令。先对远端玩家做实际直连、中继和切网演练，核对选中候选、服务商流量及限额。
