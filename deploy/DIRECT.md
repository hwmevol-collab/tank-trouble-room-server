# 自建六位房号目录：只做直连

适合一小群有可用直连路径的好友。目录传递房号、席位与 WebRTC 协商消息，地图和战斗由玩家设备处理。此方案不部署 TURN，不能保证任意两个网络都能连通。已有服务器必须由管理员先确认域名、端口和隔离方式；以下仅供独立部署。

1. 准备 Go 1.26、Python 3、可用的域名、有效 HTTPS 证书、支持 WebSocket 的反向代理。域名指向能收 UDP 的主机。只在需要时加可用的 AAAA 记录。允许 TCP 443 和 UDP 3478，不向公网开放 8787。使用独立的非特权账户。
2. 在项目根目录编译。以下是 Linux x86-64 示例。已有同版目录程序可直接用作 directory。
   
       cd server
       go test -count=1 ./...
       CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ../directory .
       CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o ../binding ./cmd/stun-only
       cd ..
       python3 deploy/grants.py /var/lib/arena-private init

   最后一条只在首次部署时运行，由服务账户执行，父目录须允许其创建状态目录。访问口令在私有目录的 invite 文件中，设备记录在 grants 子目录。绝不要把这些目录放到网站、游戏资源或 Git 仓库。维护方法见 [访问控制](ACCESS.md)。
3. 由进程管理器分别启动 binding 和 directory。binding 只提供 STUN Binding。给目录进程设置以下环境变量，替换示例域名，取消 TURN_URLS、TURN_SECRET 等中继环境变量，不传 -relay：

       ACCESS_DIR=/var/lib/arena-private
       MAX_ROOMS=10
       MAX_RELAYS=0
       STUN_URL=stun:rooms.example.org:3478

   推荐 systemd 的 ExecStart 指向程序绝对路径，目录参数为 -listen 127.0.0.1:8787，Restart=on-failure。小规模起步可设 MemoryMax=128M 和 CPUQuota=20%。两个进程分开管理。
4. 专用 HTTPS 虚拟主机仅转发 /signal 和 /healthz。/signal 用 HTTP/1.1 WebSocket Upgrade，长连接读超时至少 60 秒，覆盖 X-Real-IP 为代理实际看到的来源地址；不要信任客户端传入的来源头。其余路径返回 404。管理端在本机看 http://127.0.0.1:8787/stats，不对外开放。
5. 启动后检查 /healthz 返回 ok，外部 /stats 不可达。用一台未授权设备确认不能开房；再用两台已授权设备在「好友联机 → 六位房间号」添加同一域名，开房、准备、开始、回大厅和退出。检查 rooms、playing、connections、activeRelays 回落，relay 保持零。连接失败时要分清目录授权错误与网络直连失败。

升级时等房间和连接清空，保护现有授权目录，备份旧二进制和单元文件，再在同一文件系统原子替换程序。重启、停止都只操作独立目录单元；若需回退，只还原旧程序，不要用旧 grants 覆盖新增授权。老程序可能无法新建大乱斗房间。
