# 坦克动荡 · 经典合集 — 自建六位房间号联机服务端

![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8.svg)
![Docker Compose](https://img.shields.io/badge/Docker-Compose-2496ED.svg)

本仓库**仅包含独立自研的 Go 房间号目录信令与 STUN/TURN 部署配置**，不包含任何游戏本体、原作素材或客户端程序。

> [!IMPORTANT]
> **普通玩家请先看这里：大部分联机场景不需要部署本服务端！**
> - **同一 Wi-Fi**：房主直接在客户端进入「好友联机 → 局域网开房」，好友搜房或「IP 直连」即可。
> - **异地好友联机（零成本推荐）**：使用 **Radmin VPN / ZeroTier / Tailscale / 蒲公英** 组建虚拟局域网后，房主进「局域网开房」选择虚拟网卡 IPv4 并点击「复制地址」，好友用「IP 直连」粘贴即可。
> - **只有在你想用「六位房间号」走公网联机时**，才需要按本仓库说明自行部署服务端。

## 架构说明

- **房间目录与信令服务（`server/`）**：仅负责分配六位房间号、同步大厅席位状态与转发 WebRTC 信令（`/signal`），不参与游戏对战模拟。
- **P2P / 中继数据通道**：对局状态由房主端权威模拟，客机通过 WebRTC DataChannel 直连或经由 TURN 中继转发。
- **版本与玩法支持**：支持经典 1～3 代与 2～8 人大乱斗（协议 `v=4`、`expansion="mayhem-1"`）。
- **访问控制与配额**：支持无账号口令鉴权（换取 192 位设备凭据）、最大房间数 / 中继并发数限制与月流量限额。

## 仓库目录结构

```text
.
├── server/                 # Go 房间号目录信令服务、访问控制、STUN-only 工具与 Dockerfile
├── deploy/                 # Docker Compose / Caddy / coturn 配置、授权脚本与部署文档
│   ├── SELFHOST.md         # 方案 A：Docker Compose + Caddy + coturn 完整部署指南
│   ├── DIRECT.md           # 方案 B：纯直连目录 + STUN 轻量部署指南
│   └── ACCESS.md           # 无账号私服口令授权、设备撤销与流量计量说明
└── scripts/
    └── configure_room.py   # 生成客户端便携 TT1: 配置码的脚本
```

## 部署方案对比

| 方案 | 适用场景 | 所需条件 | 部署文档 |
|---|---|---|---|
| **方案 A：Docker Compose + Caddy + coturn（推荐）** | 跨运营商、复杂 NAT 环境，需 TURN 中继兜底 | 公网 IPv4、域名 A 记录、Docker Compose、Python 3 | [deploy/SELFHOST.md](deploy/SELFHOST.md)<br>[deploy/ACCESS.md](deploy/ACCESS.md) |
| **方案 B：纯直连目录 + STUN（轻量）** | 好友间具备 UDP 直连条件，仅需六位房号与 STUN 打洞 | 公网主机、Go 1.26、Python 3、域名与反代（Nginx/Caddy） | [deploy/DIRECT.md](deploy/DIRECT.md) |

> [!TIP]
> 部署前请务必阅读 [deploy/ACCESS.md](deploy/ACCESS.md)。生产环境不要以无 `ACCESS_DIR` 的开放模式直接暴露在公网，并妥善保管 `.local/` 私有状态目录，切勿将其提交到公开仓库。

## 生成客户端配置码与接入

服务端上线并确认 `/healthz` 返回 `ok` 后，在仓库根目录执行以下命令生成便携的 `TT1:` 服务器配置码（配置码**不含**访问口令）：

```bash
python3 scripts/configure_room.py --url wss://你的域名/signal
```

将生成的 `TT1:...` 配置码（以及通过 `deploy/grants.py` 生成的访问口令，若启用了鉴权）分别发给好友：

1. 在客户端进入「**好友联机 → 六位房间号 → 添加服务器**」。
2. 在「**地址**」栏粘贴 `TT1:` 配置码，或直接填写 `wss://你的域名/signal`。
3. 若服务器启用了口令授权，在「**访问口令**」栏输入管理员提供的口令，点击「**测试连接**」并「**保存并使用**」。

## 常见问题

- **Q：哪里下载游戏客户端？**  
  本仓库仅开源联机服务端与部署脚本，不提供游戏本体下载。请回到原发布页（B站 / 资源站 / 网盘说明）获取客户端。
- **Q：不想买云服务器能异地联机吗？**  
  可以。用 Radmin VPN（纯电脑）或 ZeroTier / Tailscale / 蒲公英（电脑与手机跨端）组虚拟局域网后，直接走客户端的「局域网开房 → 复制地址 → IP 直连」，完全不需要部署本服务端。
- **Q：8 人大乱斗对服务器带宽要求高吗？**  
  若玩家间 WebRTC 直连成功，服务器几乎不消耗转发流量；仅当双方 NAT 无法直连触发 TURN 中继时才会走服务器出口带宽。建议在 [deploy/ACCESS.md](deploy/ACCESS.md) 中配置 `MAX_RELAYS` 与 `MONTH_BYTES` 预算上限。

## 开源许可

本项目代码采用 [MIT License](LICENSE) 开源（制作：B站 Slpeey）。
