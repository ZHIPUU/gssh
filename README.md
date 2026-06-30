# gssh — AI 友好的 SSH 会话管理工具

## 项目介绍

`gssh` 是一个专为 AI/LLM Agent 设计的 SSH 会话管理与远程任务执行工具。它通过本地 daemon 守护进程代理所有 SSH 操作，提供**有状态会话**、**长任务托管**、**日志跟随**和**文件传输**等能力，并以 CLI + JSON 双模式输出，让大模型能够可靠地操控远程服务器。

### 核心特性

| 特性 | 说明 |
|------|------|
| **有状态会话** | 工作目录（cwd）、环境变量跨命令保持，无需重复 `cd` |
| **长任务托管** | `nohup` 后台运行，SSH 断线不中断，立即返回 task-id |
| **日志跟随** | `docker logs` 风格的 `--tail` / `-f` 实时日志 |
| **文件传输** | SFTP 双向传输，`scp` 风格语法 |
| **凭据隔离** | 密码加密存储，永不出现在命令行参数或 AI 上下文中 |
| **JSON 输出** | 全局 `--json` flag，所有命令输出结构化 JSON |
| **自动启动** | daemon 未运行时自动后台拉起，无需手动管理 |

---

## 安装

### 方式一：go install

```bash
go install gssh@latest
```

### 方式二：Docker

```bash
# 构建镜像
docker build -t gssh .

# 运行容器
docker run -d \
  --name gssh-daemon \
  -p 8422:8422 \
  -v ~/.gssh:/root/.gssh \
  gssh
```

或使用 docker-compose：

```bash
docker-compose up -d
```

### 方式三：直接下载二进制

从 [Releases](../../releases) 页面下载对应平台的二进制文件，放入 `PATH` 即可。

---

## 快速开始

```bash
# 1. 启动守护进程（也可省略，首次使用时自动启动）
gssh daemon start

# 2. 添加服务器凭据
gssh auth add gpu1 -H 192.168.1.100 -u root -P mypassword

# 3. 创建会话（连接服务器）
gssh session create --server gpu1
# 输出: ✓ 会话已创建  ID: a1b2c3

# 4. 执行命令（工作目录自动保持）
gssh exec a1b2c3 "nvidia-smi"
gssh exec a1b2c3 "cd /data/project"
gssh exec a1b2c3 "ls"          # 仍然在 /data/project

# 5. 启动长任务（断线不死）
gssh run a1b2c3 "python train.py --epochs 100"
# 输出: Task ID: t5x6y7

# 6. 实时跟随日志
gssh logs t5x6y7 -f

# 7. 传输文件
gssh cp model.pt a1b2c3:/data/project/    # 上传
gssh cp a1b2c3:/data/project/result.json .  # 下载
```

---

## 命令列表

### 全局 Flag

| Flag | 说明 |
|------|------|
| `--json` | 所有命令以 JSON 格式输出（AI 友好） |
| `--data-dir <path>` | 指定数据目录（默认 `~/.gssh`） |

---

### `gssh daemon` — 守护进程管理

```bash
gssh daemon start [--port 8422]   # 启动守护进程
gssh daemon stop                   # 停止守护进程
gssh daemon status                 # 查看运行状态
```

| Flag | 默认值 | 说明 |
|------|--------|------|
| `-p, --port` | `8422` | 监听端口 |

---

### `gssh auth` — 服务器凭据管理

```bash
gssh auth add <name> -H <host> [-p 22] [-u root] [-P password] [-k keyfile] [--passphrase xxx]
gssh auth ls
gssh auth rm <name>
```

| Flag | 说明 |
|------|------|
| `-H, --host` | 主机地址（必填） |
| `-p, --port` | SSH 端口（默认 22） |
| `-u, --user` | 用户名（默认 root） |
| `-P, --password` | 密码（不提供则交互输入） |
| `-k, --key` | 私钥文件路径 |
| `--passphrase` | 私钥密码 |

> 密码以加密形式存储在 `~/.gssh/` 下，`auth ls` 不显示密码。

---

### `gssh session` — 会话管理

```bash
gssh session create --server <name> [--name alias]   # 创建会话
gssh session ls                                        # 列出活跃会话
gssh session inspect <session-id>                      # 查看详情（含 GPU 状态）
gssh session stop <session-id>                         # 关闭会话
```

| Flag | 说明 |
|------|------|
| `-s, --server` | 服务器名称（必填） |
| `-n, --name` | 会话别名（可选） |

别名：`session` 可缩写为 `sess` 或 `s`。

---

### `gssh exec` — 执行命令（状态保持）

```bash
gssh exec <session-id> <command...>
```

在会话中执行命令，**工作目录和环境变量跨调用保持**。退出码与远程命令一致。

```bash
gssh exec a1b2c3 "nvidia-smi"
gssh exec a1b2c3 "pip install torch"
```

---

### `gssh run` — 启动长任务

```bash
gssh run <session-id> <command...>
```

以 `nohup` 方式在远程后台运行，**SSH 断线不中断**，立即返回 task-id。

```bash
gssh run a1b2c3 "python train.py --epochs 100"
# ✓ 任务已启动  Task ID: t5x6y7
```

---

### `gssh logs` — 查看日志

```bash
gssh logs <task-id|session-id> [--tail N] [-f]
```

| Flag | 说明 |
|------|------|
| `-n, --tail` | 显示最后 N 行（默认 100） |
| `-f, --follow` | 实时跟随日志 |

```bash
gssh logs t5x6y7             # 查看最后 100 行
gssh logs t5x6y7 --tail 50   # 查看最后 50 行
gssh logs t5x6y7 -f          # 实时跟随
```

---

### `gssh task` — 长任务管理

```bash
gssh task ls              # 列出所有任务
gssh task stop <task-id>  # 停止任务
```

---

### `gssh cp` — 文件传输（双向 SFTP）

```bash
gssh cp <local-path> <session-id>:<remote-path>   # 上传
gssh cp <session-id>:<remote-path> <local-path>   # 下载
```

```bash
gssh cp data.csv a1b2c3:/data/input/
gssh cp a1b2c3:/data/output/result.json ./
```

---

## `--json` 用法

所有命令均支持全局 `--json` flag，输出结构化 JSON，便于 AI Agent 解析：

```bash
gssh --json session create --server gpu1
```

```json
{
  "id": "a1b2c3",
  "server": "gpu1",
  "name": "",
  "host": "192.168.1.100",
  "created_at": 1719567890,
  "status": "active",
  "has_tmux": true,
  "work_dir": "/root"
}
```

```bash
gssh --json exec a1b2c3 "nvidia-smi --query-gpu=name,memory.used --format=csv,noheader"
```

```json
{
  "stdout": "NVIDIA A100, 12345 MiB\n",
  "stderr": "",
  "exit_code": 0
}
```

---

## 架构

```
┌──────────────────────────────────────────────────────────┐
│                        本地机器                           │
│                                                          │
│   ┌──────────┐     HTTP      ┌────────────────────┐      │
│   │  gssh    │ ◄──────────► │  gssh daemon       │      │
│   │  CLI     │   localhost   │  (端口 8422)        │      │
│   │          │               │                    │      │
│   │ --json   │               │  ┌──────────────┐  │      │
│   │  输出    │               │  │ SSH 会话池    │  │      │
│   └──────────┘               │  │ (cwd 保持)   │  │      │
│                              │  ├──────────────┤  │      │
│                              │  │ 任务管理器    │  │      │
│                              │  │ (nohup 托管)  │  │      │
│                              │  ├──────────────┤  │      │
│                              │  │ SFTP 传输     │  │      │
│                              │  └──────────────┘  │      │
│                              │                    │      │
│                              │  ~/.gssh/          │      │
│                              │  ├── daemon.port   │      │
│                              │  ├── state.json    │      │
│                              │  └── credentials/  │      │
│                              └────────┬───────────┘      │
└───────────────────────────────────────┼──────────────────┘
                                        │ SSH/SFTP
                                        ▼
┌──────────────────────────────────────────────────────────┐
│                      远程 GPU 服务器                      │
│                                                          │
│   SSH 服务 (22) ──► Shell (tmux) ──► 训练任务 (nohup)     │
│                                      日志文件             │
└──────────────────────────────────────────────────────────┘
```

### 工作原理

1. **CLI → Daemon**：`gssh` CLI 通过 HTTP 调用本地 daemon（localhost:8422）
2. **Daemon → SSH**：daemon 维护 SSH 连接池，管理会话状态
3. **会话状态**：每个会话绑定一个 SSH 连接，cwd 和 env 在连接内保持
4. **长任务**：`run` 命令通过 `nohup` 启动远程进程，日志写入文件，daemon 定期检查进程状态
5. **自动启动**：daemon 未运行时，CLI 自动后台拉起 daemon 进程

---

## 安全设计

### 凭据隔离

- 密码/私钥以加密形式存储在 `~/.gssh/credentials/` 下
- `auth ls` 命令**不显示密码**，仅展示名称、主机、端口、用户名
- 密码不作为命令行参数出现在 `ps` 列表中（支持交互输入）
- 凭据只存在于 daemon 内存中，**不进入 AI 上下文**

### 通信隔离

- CLI ↔ daemon 通信仅限 `localhost`
- daemon 不监听外部网络接口
- SSH 连接由 daemon 直接发起，不经过第三方

### 会话隔离

- 每个会话独立 SSH 连接，互不干扰
- 会话可随时 `stop` 释放连接
- 长任务以 `nohup` 运行，与 SSH 会话解耦

---

## Docker 部署

### Dockerfile

多阶段构建，最终镜像基于 alpine，仅约 20MB：

```dockerfile
FROM golang:1.21-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o gssh .

FROM alpine:latest
RUN apk add --no-cache openssh-client
WORKDIR /app
COPY --from=builder /build/gssh .
RUN mkdir -p /root/.gssh
VOLUME /root/.gssh
EXPOSE 8422
ENTRYPOINT ["./gssh", "daemon", "start", "--port", "8422"]
```

### docker-compose.yml

```yaml
version: '3.8'
services:
  gssh-daemon:
    build: .
    container_name: gssh-daemon
    ports:
      - "8422:8422"
    volumes:
      - ~/.gssh:/root/.gssh
    restart: unless-stopped
```

```bash
# 启动
docker-compose up -d

# 查看日志
docker-compose logs -f gssh-daemon

# 停止
docker-compose down
```

> 如果 8422 端口被占用，将 `docker-compose.yml` 中端口映射改为 `8423:8422`，并使用 `gssh --data-dir ~/.gssh daemon start --port 8423` 启动。

---

## 许可证

MIT
