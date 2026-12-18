# 无账号私服的授权与容量

设置 ACCESS_DIR 才会启用私服强制授权。该目录不可位于网站根目录、客户端或公开仓库。若目录缺少有效 invite 文件，私服进程拒绝启动。未设 ACCESS_DIR 的自建目录是开放模式，不要在私人服务器上省略它。

## 邀请、轮换与撤销

在服务器上使用目录进程专用账号，在项目根执行。下例为独立部署的本地目录；调整后保持与实际服务路径一致。

```sh
python3 deploy/grants.py .local/access init
python3 deploy/grants.py .local/access list
python3 deploy/grants.py .local/access rotate
python3 deploy/grants.py .local/access revoke 设备编号前十位
```

init 生成独立随机口令文件 invite。通过可信渠道单独给好友口令，不要放在配置码、URL、日志或截图里。服务器设置页的「测试连接」可验证口令并申请授权，点「保存并使用」把设备凭据加密保存在本机。设备重新进入编辑页可查编号。list 列出编号及 UTC 创建时间，revoke 接受不冲突的编号前缀。撤销单机前如有必要先 rotate 更换邀请码，否则持有旧邀请的人能再申请一份。更换邀请码不影响已签发设备。客户端删除服务器只清本机配置。授权测试成功后即使未保存也会留下记录，管理员可按时间与编号清理。

## 访问边界

- WSS /signal，TT3 v4、0.3.1。authorize 消息按 pass 换取 192 位随机设备 bearer，或带 device 验证。服务器只存单向摘要标识，不存设备 bearer 明文。授权不等于席位：创建、加入、信令恢复都需设备凭据，原房间仍用独立 token 和每次重拨的新 key；恢复还校验同一设备。已绑定的每条消息及每秒清理任务检查撤销，撤销后停止下发 ICE 并移除席位。Windows 用 Electron safeStorage；Android 使用 Android Keystore 的 AES-GCM 密钥。签发口令不进设备配置码。
- 服务端检查版本、房间上限、席位、来信大小、SDP 方向和节流。每个 IP 每分钟最多 45 次未入席请求（包括测试）。反向代理必须覆盖 X-Real-IP，后端只监听回环。未通过身份验证不给 TURN 凭据。六位房号不能代替授权。
- MAX_ROOMS 限房间；MAX_RELAYS 限客户端申报的实际中继线路，0 表示只发 STUN。名额用尽时，新线路不再获得中继凭据，已占用名额的线路可以续期。客户端路径申报不是可信计费依据。coturn 的 total-quota、user-quota、max-bps、bps-capacity 才约束真实分配和带宽；两端都中继、预收集和切换时会产生额外分配，不能将分配个数直接当作玩家数。直接连接不会消耗转发流量。临时 TURN 凭据的 TTL 与会话分离，服务端撤销不能让已有 TURN 票据或已授权的分配瞬间消失。小规模私服建议 TURN_TTL=10m，先在隔离环境验证轮换。
- TURN_TX_COUNTER 是服务器能读取的**累计出站字节**文本文件，TURN_LEDGER 是私有可写账本。两者应同时设置。MONTH_BYTES 为月预算，0 表示只统计。每 5 秒取差值，UTC 自然月重置；首次采样从当前值开始。读数回落按接口重置处理，重启沿用持久账本。读写失败时按超额处理。达到预算后停止签发中继凭据并清退已识别的中继会话，直连仍可用。/stats 有 monthBytes、meterFault、activeRelays 等汇总。
- 首选独立中继网卡或仅包含 TURN 的系统累计计数器。共享主站网卡会把网站流量也计入；错过计数器重置、进程停止跨月或开通当月中途起算都可能与服务商账单不同。额度是应用层限流，不保证账单绝对封顶：必须再设服务商硬上限或网络侧独立出口策略，限制只作用于游戏服务。

## Docker 私服示例

先读 [SELFHOST](SELFHOST.md)。使用 private.yml 覆盖，切勿先启动开放模式。容器内目录进程以 65534:65534 运行，需由管理员给 **.local/access 子目录** 单独安排对应读写权限。容器只挂载这一处私有状态和只读计量源，不挂网站目录或密钥仓库。设置 TURN_TX_COUNTER 为现有绝对路径，MONTH_BYTES 为批准的正整数，例如专用主机上的接口计数文件及自行设定的预算。用两份文件同时执行 config --quiet 和 up。生产机已有 Nginx 时不要运行独占 80/443 的整套示例。
