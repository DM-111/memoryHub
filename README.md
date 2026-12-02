# memoryHub

面向个人的多机知识搬运程序：管理自己的机器（Node）、独立知识目录（Knowledge Space）、单向同步方向与访问授权。

> 当前阶段：仓库初始化完成，v1 产品规格已冻结，尚未进入代码实现。

## 一句话定位

同一个人有多台机器。每台断网也能写自己的知识目录；一台常驻 Lighthouse Hub 汇集全部空间的副本；公共目录（Shared）只从 Hub 只读分发出去。

## 文档索引

- [docs/PRD.md](./docs/PRD.md) — memoryHub v1 产品需求与规格文档（含目标、已拍板决策、领域模型、核心机制、验收标准与实现红线）。
- [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) — memoryHub v1 技术架构设计（Go 单二进制、Syncthing 封装、默认目录布局、Ed25519 离线入网与 CLI 命令面）。

## 变更原则

产品核心行为已按 v1 规格冻结。后续如调整产品定义或边界，须**先更新 [docs/PRD.md](./docs/PRD.md)，再修改代码**。
