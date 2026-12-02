# memoryHub

面向个人的多机知识搬运程序：管理自己的机器（Node）、独立知识目录（Knowledge Space）、单向同步方向与访问授权。

## 一句话定位

同一个人有多台机器。每台断网也能写自己的知识目录；一台常驻 Lighthouse Hub 汇集全部空间的副本；公共目录（Shared）只从 Hub 只读分发出去。

## 快速构建

依赖：Go 1.22+（零外部 Go 模块依赖）；运行时需要本机安装 `syncthing`（macOS: `brew install syncthing`，Ubuntu/Debian: `apt install syncthing`）。

```bash
# 本地编译（macOS）
go build -o memoryhub ./cmd/memoryhub

# 交叉编译给 Lighthouse（Linux amd64）
GOOS=linux GOARCH=amd64 go build -o memoryhub-linux-amd64 ./cmd/memoryhub

# 运行测试
go test ./...
```

## 快速上手（默认入口全部收口在 `~/.memoryhub/`）

```bash
# 1. Lighthouse 上初始化 Hub 并启动后台守护
memoryhub init hub --addr tcp://0.0.0.0:22000
memoryhub daemon start
memoryhub invite create mac-office --addr tcp://<lighthouse-ip>:22000

# 2. 个人电脑上入网（自动挂载 ~/.memoryhub/shared 只读入口）
memoryhub join <invite-token>
memoryhub daemon start

# 3. 回到 Lighthouse 登记节点
memoryhub node register <receipt-token>

# 4. 在个人电脑建知识空间并直接写文件（默认挂载到 ~/.memoryhub/spaces/<id>）
memoryhub space create work-notes
memoryhub receipt   # 如为入网后新建的空间，把新回执再在 Hub 执行一次 node register
```

## 文档索引

- [docs/PRD.md](./docs/PRD.md) — memoryHub v1 产品需求与规格文档（含目标、已拍板决策、领域模型、核心机制、验收标准与实现红线）。
- [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) — memoryHub v1 技术架构设计（Go 单二进制、Syncthing 封装、默认目录布局、Ed25519 离线入网与 CLI 命令面）。

## 变更原则

产品核心行为已按 v1 规格冻结。后续如调整产品定义或边界，须**先更新 [docs/PRD.md](./docs/PRD.md)，再修改代码**。
