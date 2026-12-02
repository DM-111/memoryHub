# memoryHub 技术架构设计（v1）

- **状态**：已确认（对应 [PRD v1](./PRD.md)）
- **日期**：2026-12-02
- **核心目标**：用极简的 CLI 隐藏所有底层同步与权限复杂度，让用户「装上就能用」，并严格遵守 PRD v1 的单向同步、离线可写与安全边界。

---

## 1. 已确认的技术决策

| 维度 | 决策 | 理由 |
| --- | --- | --- |
| 底层同步引擎 | **封装独立 Syncthing 实例** | 文件夹级 `sendonly`/`receiveonly`、断网增量追平、穿透与文件监听均经过充分验证，不重复造轮子。 |
| 开发语言与交付 | **Go 单二进制（`memoryhub`）** | 交叉编译 `darwin-arm64` / `linux-amd64` 单文件分发，零运行时依赖；标准库自带 Ed25519、HTTP、子进程管理。 |
| 目录映射与只读副本 | **内部存储 + 可写 Symlink + 只读派生拷贝** | 对用户完全透明：可写入口多路径实时共享且卸载不删数据；只读入口隔离 Syncthing 同步目录并防误写。 |
| 默认路径与用户体验 | **开箱预设 `~/.memoryhub/` 入口，支持自定义覆盖** | 不传路径时自动挂载到 `~/.memoryhub/spaces/<id>` 与 `~/.memoryhub/shared`，零心智负担；显式传参可挂载到任意已有父目录。 |

---

## 2. 目录布局（对用户透明 vs 内部隐藏）

所有数据与状态默认收口在 `~/.memoryhub/`（可通过 `MEMORYHUB_HOME` 覆盖）：

```text
~/.memoryhub/
├── shared/                      # 默认入口：Shared（Node 上只读；Hub 上默认可写）
├── spaces/                      # 默认入口：各 Knowledge Space
│   └── <space-id>/              # Node 上为本机可写空间；Hub 上为各节点只读副本
└── .internal/                   # 内部目录（用户无需感知或手动操作）
    ├── config.json              # 节点角色、身份、空间元数据、映射表、预留远程授权配置
    ├── keys/                    # Ed25519 节点私钥与公钥
    ├── syncthing/               # 独立托管的 Syncthing 配置、证书与日志（不干扰宿主机已有 Syncthing）
    ├── store/                   # 本机作为发送方的空间正文目录（Syncthing: sendonly）
    │   ├── spaces/<space-id>/
    │   └── shared/              # 仅 Hub 存在
    ├── sync/                    # 本机作为接收方的原始同步目录（Syncthing: receiveonly）
    │   ├── spaces/<space-id>/   # 仅 Hub 存在
    │   └── shared/              # 仅普通 Node 存在
    └── replicas/                # 只读派生副本（由 sync/ 刷新生成，文件 0444 / 目录 0555）
        ├── spaces/<space-id>/   # 仅 Hub 存在
        └── shared/              # 仅普通 Node 存在
```

### 目录映射规则

1. **可写入口**（普通 Node 的自有 Space、Hub 本机的 `Shared`）：
   - 映射路径为指向 `.internal/store/...` 的符号链接（Symlink）。
   - 支持同一空间挂载到多个路径；编辑任一入口实时生效。
2. **只读入口**（普通 Node 的 `Shared`、Hub 上全网各 Space 副本）：
   - Syncthing 将远端变更拉取到 `.internal/sync/...`（`receiveonly`）。
   - 同步完成事件（或定时对账）触发刷新器，将 `.internal/sync/...` 镜像到 `.internal/replicas/...` 并设置只读权限（文件 `0444`、目录 `0555`）。
   - 映射路径为指向 `.internal/replicas/...` 的符号链接。
3. **挂载与卸载安全检查**：
   - 用户自定义挂载路径时，父目录必须已存在，且目标路径不得已存在文件或目录（拒绝覆盖）。
   - 卸下映射（`memoryhub unmount <path>`）仅删除对应符号链接并更新映射表，不删除 `.internal/store/` 或 `.internal/sync/` 中的知识，也不影响 Hub 副本。

---

## 3. 同步引擎封装设计（Syncthing）

`memoryhub` 以子进程（或独立常驻守护进程）方式托管一个专属 Syncthing 实例，仅监听本地回环 REST API（随机可用端口 + 随机 API Key，不暴露给公网）：

- **冲突与版本策略**：所有文件夹关闭 Syncthing 版本控制，设置 `maxConflicts = 0`（对应 PRD「同步层不保留版本历史，冲突份数为 0」）。
- **独立文件夹映射**：
  - 每个 Space 使用稳定 ID 作为独立 Syncthing Folder（发送方 `sendonly`，Hub 端 `receiveonly`）。
  - `Shared` 作为独立 Syncthing Folder（Hub 端 `sendonly`，各普通 Node 端 `receiveonly`）。
  - 入网登记 / 元数据同步通道（如需同步空间注册清单）作为独立通道，不与用户知识目录混用。
- **忽略与隔离**：不干扰用户空间内部自行使用的 `.git/`（由用户决定是否把 `.git` 放在目录内；同步本身不依赖 `git commit`）。

---

## 4. 离线入网与身份验签（Ed25519）

无中心账号，所有信任建立基于 Ed25519 非对称签名与离线材料交换：

1. **身份初始化**：
   - `memoryhub init hub` / `memoryhub init node` 生成本机 Ed25519 密钥对与 Syncthing Device ID。
2. **签发邀请（Hub）**：
   - 邀请载荷包含：`network_id`、`hub_node_id`、`hub_pubkey`、`hub_syncthing_id`、`hub_addresses`、`node_name`、`invite_id`、`issued_at`、`expires_at`，由 Hub 私钥签名，编码为离线文本/文件。
3. **节点加入与生成回执（Node）**：
   - 核验邀请的 Hub 签名与有效期；写入 Hub 信任信息与 `Shared` 接收配置。
   - 生成回执载荷：`invite_id`、`node_id`、`node_name`、`node_pubkey`、`node_syncthing_id`、本机已有本地 Space 清单（支持先本地建空间再入网），由 Node 私钥签名。
4. **Hub 登记（Hub）**：
   - 核验回执签名与对应 `invite_id`；检查 `node_id` 与 Space ID 冲突（**冲突则拒绝接管**）。
   - 将该节点加入 Syncthing 设备列表，为其声明的 Space 配置 `receiveonly` 文件夹并自动挂载到 `~/.memoryhub/spaces/<space-id>`，同时将 `Shared` 共享给该节点。

---

## 5. 面向用户的 CLI 命令面（v1）

遵循「开箱即用、默认路径零配置、按需自定义」原则：

```bash
# 1. 初始化
memoryhub init hub [--addr <host:port>]
memoryhub init node [--name <node-name>]

# 2. 离线入网
memoryhub invite create <node-name> [--out <file>]
memoryhub join <invite-file-or-token> [--out <receipt-file>]
memoryhub node register <receipt-file-or-token>

# 3. 空间管理（默认自动挂载到 ~/.memoryhub/spaces/<space-id>）
memoryhub space create <space-id> [--mount <custom-path>]
memoryhub space list
memoryhub space mount <space-id> <path>
memoryhub unmount <path>

# 4. Shared 入口管理（默认已挂载到 ~/.memoryhub/shared）
memoryhub shared mount <path> [--writable]   # --writable 仅 Hub 允许

# 5. 运行与状态观测
memoryhub daemon start|stop|status           # 管理后台守护与托管 Syncthing
memoryhub status                             # 查看本机角色、节点连接、空间与 Shared 同步状态
```

---

## 6. 远程访问模型预留（v1 默认关闭）

为遵守 PRD 中「v1 保持关闭、模型保留、授权绑连接不绑 Agent 名字」的约束，在 `.internal/config.json` 中预留如下结构（v1 运行时强制 `enabled: false`）：

```json
{
  "remote_access": {
    "enabled": false,
    "connections": [
      {
        "connection_id": "conn_example",
        "read_all_spaces": false,
        "read_spaces": ["shared"],
        "write_spaces": []
      }
    ]
  }
}
```

- 校验约束：`write_spaces` 禁止通配，且其中每个空间在本机必须是发送方（Hub 仅允许对发送方为自身的 `shared` 或自有空间配置写权限）。

---

## 7. 代码模块规划（Go）

```text
memoryHub/
├── cmd/memoryhub/          # CLI 入口与子命令定义
├── internal/
│   ├── config/             # 配置模型、持久化与校验（含 remote_access 预留结构）
│   ├── crypto/             # Ed25519 密钥生成、邀请/回执签发与验签
│   ├── store/              # 内部目录布局管理、Symlink 映射、只读派生副本刷新器
│   ├── syncthing/          # Syncthing 子进程托管、配置生成与 REST API 封装
│   ├── network/            # 入网流程、Space 登记与冲突检测、状态汇总
│   └── daemon/             # 常驻循环、事件监听（同步完成触发只读副本刷新）
└── docs/
    ├── PRD.md
    └── ARCHITECTURE.md
```
