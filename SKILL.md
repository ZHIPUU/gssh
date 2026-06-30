# SKILL: gssh — SSH 远程操作技能

## 工具概述

`gssh` 是一个 AI 友好的 SSH 会话管理工具，允许 AI Agent 通过 CLI 命令操控远程服务器。核心能力包括：有状态会话（cwd 跨命令保持）、长任务托管（nohup 断线不死）、日志跟随、SFTP 文件传输。所有命令支持 `--json` 全局 flag 输出结构化数据。

**架构**：`gssh` CLI → 本地 daemon（HTTP localhost:8422）→ SSH → 远程服务器。daemon 未运行时自动启动。

---

## 命令速查

| 命令 | 用途 |
|------|------|
| `gssh daemon start` | 启动守护进程 |
| `gssh daemon status` | 查看状态 |
| `gssh auth add <name> -H <host> -u <user> -P <password>` | 添加服务器凭据 |
| `gssh auth ls` | 列出服务器 |
| `gssh auth rm <name>` | 删除服务器 |
| `gssh session create --server <name>` | 创建会话 |
| `gssh session ls` | 列出会话 |
| `gssh session inspect <id>` | 查看会话详情（含GPU） |
| `gssh session stop <id>` | 关闭会话 |
| `gssh exec <session> "<cmd>"` | 执行命令（状态保持） |
| `gssh run <session> "<cmd>"` | 启动长任务 |
| `gssh logs <task> [-f] [--tail N]` | 查看/跟随日志 |
| `gssh task ls` | 列出任务 |
| `gssh task stop <task>` | 停止任务 |
| `gssh cp <src> <dst>` | 双向传输文件 |

**全局 Flag**：`--json`（JSON 输出）、`--data-dir <path>`（数据目录，默认 `~/.gssh`）

---

## 命令详解与示例

### 1. daemon — 守护进程管理

```bash
# 启动守护进程（默认端口 8422）
gssh daemon start

# 指定端口
gssh daemon start --port 8423

# 查看状态
gssh daemon status

# 停止
gssh daemon stop
```

> 通常无需手动启动，首次执行任何命令时 daemon 会自动拉起。

---

### 2. auth — 服务器凭据管理

```bash
# 添加服务器（密码方式）
gssh auth add gpu1 -H 192.168.1.100 -u root -P mypassword

# 添加服务器（密钥方式）
gssh auth add gpu2 -H 10.0.0.50 -u ubuntu -k ~/.ssh/id_rsa

# 交互式输入密码（不在命令行暴露）
gssh auth add gpu3 -H 10.0.0.60 -u root

# 列出已保存的服务器（不显示密码）
gssh auth ls

# 删除
gssh auth rm gpu2
```

**Flag 说明**：

| Flag | 说明 |
|------|------|
| `-H, --host` | 主机地址（必填） |
| `-p, --port` | SSH 端口（默认 22） |
| `-u, --user` | 用户名（默认 root） |
| `-P, --password` | 密码 |
| `-k, --key` | 私钥路径 |
| `--passphrase` | 私钥密码 |

---

### 3. session — 会话管理

```bash
# 创建会话（连接服务器）
gssh session create --server gpu1

# 带别名
gssh session create --server gpu1 --name training

# 列出活跃会话
gssh session ls

# 查看会话详情（含 GPU 状态）
gssh session inspect a1b2c3

# 关闭会话
gssh session stop a1b2c3
```

**输出示例**（`session create`）：
```
✓ 会话已创建
  ID:       a1b2c3
  服务器:   gpu1
  工作目录: /root
  tmux:     true
```

> 会话 ID 是后续所有操作（exec / run / cp）的句柄。

---

### 4. exec — 执行命令（默认实时流式 + 状态栏）

```bash
# 默认：实时流式输出 + 顶部服务器状态栏（CPU/GPU/MEM/VRAM/DISK）
gssh exec a1b2c3 "nvidia-smi"

# 工作目录会保持
gssh exec a1b2c3 "cd /data/project"
gssh exec a1b2c3 "ls"          # 仍然在 /data/project
gssh exec a1b2c3 "pwd"         # 输出: /data/project

# JSON 模式：缓冲等命令结束，返回结构化结果（AI 友好）
gssh --json exec a1b2c3 "hostname"

# 禁用流式（缓冲模式，文本输出）
gssh exec a1b2c3 "ls -la" --no-stream

# 安装依赖
gssh exec a1b2c3 "pip install torch torchvision"

# 查看环境
gssh exec a1b2c3 "python --version"
gssh exec a1b2c3 "conda env list"
```

**关键特性**：
- **默认实时流式输出**：命令输出逐行实时显示（像 SSH 一样），不等命令结束
- **顶部服务器状态栏**：流式输出时，终端顶部固定显示 CPU/GPU/MEM/VRAM/DISK 状态（每 3 秒刷新）
- 工作目录（cwd）和环境变量在**同一会话内跨命令保持**
- 退出码与远程命令一致（非零退出码会传递）
- 命令参数中的空格会被拼接为一个完整命令
- 命令通过 base64 编码传递到远程，**支持任意复杂命令**（含 `||`、`&&`、管道、引号、`$VAR`、子shell 等），不会因特殊字符冲突而失败
- `--json` 模式：缓冲等命令结束，返回 `{stdout, stderr, exit_code}` JSON
- `--no-stream`：禁用流式，缓冲模式文本输出

---

### 5. run — 启动长任务（nohup 后台）

```bash
# 启动训练任务
gssh run a1b2c3 "python train.py --epochs 100 --batch-size 64"

# 启动结构预测
gssh run a1b2c3 "python predict.py --input seqs.fasta --output results/"

# 启动多进程任务
gssh run a1b2c3 "python -m torch.distributed.launch --nproc_per_node=4 train.py"
```

**输出示例**：
```
✓ 任务已启动
  Task ID: t5x6y7
  PID:     12345
  日志:    /tmp/gssh-task-t5x6y7.log

用 'gssh logs t5x6y7 -f' 实时查看日志
用 'gssh task stop t5x6y7' 停止任务
```

**关键特性**：
- 以 `nohup` 后台运行，**SSH 断线不中断**
- 立即返回 task-id，不阻塞
- 日志自动写入远程文件
- 使用 `bash --login` 执行，确保 PATH 和环境变量完整（python/conda 等命令可正常使用）
- 自动 source 会话状态文件（cwd/conda env 保持）

---

### 6. logs — 查看日志

```bash
# 查看最后 100 行（默认）
gssh logs t5x6y7

# 查看最后 50 行
gssh logs t5x6y7 --tail 50

# 实时跟随日志（阻塞，Ctrl+C 退出）
gssh logs t5x6y7 -f
```

**Flag 说明**：

| Flag | 说明 |
|------|------|
| `-n, --tail <N>` | 显示最后 N 行（默认 100） |
| `-f, --follow` | 实时跟随日志（类似 `tail -f`） |

> `logs` 既支持 task-id 也支持 session-id。

---

### 7. task — 长任务管理

```bash
# 列出所有任务
gssh task ls

# 停止任务
gssh task stop t5x6y7
```

---

### 8. cp — 文件传输（双向 SFTP）

```bash
# 上传本地文件到远程
gssh cp model.pt a1b2c3:/data/project/weights/

# 上传目录（自动递归）
gssh cp ./configs/ a1b2c3:/data/project/configs/

# 下载远程文件到本地
gssh cp a1b2c3:/data/project/result.json ./

# 下载日志
gssh cp a1b2c3:/tmp/gssh-task-t5x6y7.log ./
```

**语法规则**：
- 上传：`gssh cp <local-path> <session-id>:<remote-path>`
- 下载：`gssh cp <session-id>:<remote-path> <local-path>`
- 冒号端为远程，无冒号端为本地

---

## `--json` 输出格式说明

所有命令加 `--json` 后输出结构化 JSON。AI Agent 应始终使用 `--json` 以获得可解析的输出。

### session create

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

### exec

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

### run

```bash
gssh --json run a1b2c3 "python train.py"
```
```json
{
  "id": "t5x6y7",
  "session_id": "a1b2c3",
  "command": "python train.py",
  "pid": 12345,
  "log_file": "/tmp/gssh/a1b2c3/t5x6y7.log",
  "exit_file": "/tmp/gssh/a1b2c3/t5x6y7.exit",
  "created_at": 1719567890,
  "status": "running",
  "exit_code": 0
}
```

### session ls

```bash
gssh --json session ls
```
```json
[
  {
    "id": "a1b2c3",
    "server": "gpu1",
    "host": "192.168.1.100",
    "status": "active",
    "has_tmux": true,
    "work_dir": "/root"
  }
]
```

### task ls

```bash
gssh --json task ls
```
```json
[
  {
    "id": "t5x6y7",
    "session_id": "a1b2c3",
    "command": "python train.py",
    "pid": 12345,
    "status": "running",
    "exit_code": 0
  }
]
```

### auth ls

```bash
gssh --json auth ls
```
```json
[
  {
    "name": "gpu1",
    "host": "192.168.1.100",
    "port": 22,
    "username": "root"
  }
]
```

### cp

```bash
gssh --json cp model.pt a1b2c3:/data/
```
```json
{
  "direction": "upload",
  "local": "model.pt",
  "remote": "/data/"
}
```

---

## 典型工作流

### 工作流一：通用远程操作（连接→执行→传输→长任务→跟日志）

```bash
# Step 1: 添加服务器凭据（首次）
gssh auth add gpu1 -H 192.168.1.100 -u root -P mypassword

# Step 2: 创建会话
gssh session create --server gpu1
# → 获得 session-id: a1b2c3

# Step 3: 执行命令（状态保持）
gssh exec a1b2c3 "nvidia-smi"
gssh exec a1b2c3 "cd /data/project"
gssh exec a1b2c3 "git pull"

# Step 4: 传输文件
gssh cp ./config.yaml a1b2c3:/data/project/
gssh cp ./input.fasta a1b2c3:/data/project/

# Step 5: 启动长任务（断线不死）
gssh run a1b2c3 "python train.py --config config.yaml"
# → 获得 task-id: t5x6y7

# Step 6: 跟随日志
gssh logs t5x6y7 -f

# Step 7: 查看任务状态
gssh task ls

# Step 8: 下载结果
gssh cp a1b2c3:/data/project/output/result.json ./
```

---

### 工作流二：蛋白质结构预测场景

AI Agent 在 GPU 服务器上跑 ESMFold / AlphaFold 等结构预测任务的完整流程：

```bash
# === 准备阶段 ===

# 添加 GPU 服务器
gssh auth add gpu-server -H 10.0.0.50 -u root -P password123

# 创建会话
gssh session create --server gpu-server
# → session-id: s1a2b3

# 检查 GPU 状态
gssh --json exec s1a2b3 "nvidia-smi --query-gpu=name,memory.total,memory.used --format=csv,noheader"
# → {"stdout": "NVIDIA A100, 81920 MiB, 1024 MiB\n", "stderr": "", "exit_code": 0}

# 进入工作目录
gssh exec s1a2b3 "cd /data/esmfold"
gssh exec s1a2b3 "ls -la"

# 上传待预测的序列文件
gssh cp ./gfp_variants.fasta s1a2b3:/data/esmfold/input/
gssh cp ./predict.py s1a2b3:/data/esmfold/

# 检查 Python 环境
gssh exec s1a2b3 "conda activate esmfold && python -c 'import esm; print(esm.__version__)'"

# === 执行阶段：启动结构预测长任务 ===

# 启动 ESMFold 批量预测（num_recycles=8）
gssh run s1a2b3 "cd /data/esmfold && conda activate esmfold && python predict.py --input input/gfp_variants.fasta --output output/ --num_recycles 8"
# → task-id: t9x8y7

# 实时跟随日志
gssh logs t9x8y7 -f
# 输出示例:
#   Processing sequence 1/6...
#   ESMFold predicting (238 aa)...
#   pTM=0.85, pLDDT=72.3
#   Processing sequence 2/6...
#   ...

# === 监控阶段 ===

# 检查任务状态
gssh --json task ls
# → [{"id": "t9x8y7", "status": "running", ...}]

# 查看 GPU 利用率
gssh exec s1a2b3 "nvidia-smi"

# 查看最新日志
gssh logs t9x8y7 --tail 20

# === 结果回收阶段 ===

# 任务完成后，下载预测结果
gssh cp s1a2b3:/data/esmfold/output/ ./results/

# 下载 PDB 文件和指标
gssh cp s1a2b3:/data/esmfold/output/metrics.json ./
gssh cp s1a2b3:/data/esmfold/output/variant_1.pdb ./
gssh cp s1a2b3:/data/esmfold/output/variant_2.pdb ./

# 解析指标（通过 exec 执行解析脚本或直接读取 JSON）
gssh --json exec s1a2b3 "cat /data/esmfold/output/metrics.json"
# → {"stdout": "{\"variant_1\": {\"pTM\": 0.85, \"pLDDT\": 72.3}, ...}", ...}

# === 清理 ===

# 停止任务（如需中断）
gssh task stop t9x8y7

# 关闭会话
gssh session stop s1a2b3
```

---

### 工作流三：多服务器并行跑批

```bash
# 添加多台服务器
gssh auth add gpu1 -H 10.0.0.1 -u root -P pass1
gssh auth add gpu2 -H 10.0.0.2 -u root -P pass2

# 分别创建会话
gssh --json session create --server gpu1   # → {"id": "s001", ...}
gssh --json session create --server gpu2   # → {"id": "s002", ...}

# 分别上传数据
gssh cp ./batch_A.fasta s001:/data/
gssh cp ./batch_B.fasta s002:/data/

# 分别启动任务
gssh run s001 "python predict.py /data/batch_A.fasta --out /data/out_A/"
gssh run s002 "python predict.py /data/batch_B.fasta --out /data/out_B/"

# 轮询查看状态
gssh --json task ls
```

---

## 注意事项

### 会话状态保持

- **同一 session-id 内**，`exec` 的 cwd 和环境变量自动保持
- `cd /data/project` 后，后续 `exec` 仍在 `/data/project`
- 不同 session-id 之间状态独立

### 长任务 vs 短命令

| 场景 | 用哪个 | 原因 |
|------|--------|------|
| `ls`, `nvidia-smi`, `cat` | `exec` | 秒级完成，需要立即看输出 |
| `pip install`, `git clone` | `exec` | 可等待，需要输出 |
| `python train.py` | `run` | 长时间运行，断线不死 |
| 结构预测批量任务 | `run` | 可能数小时，必须后台运行 |

### 日志跟随

- `gssh logs <task> -f` 是**阻塞**命令，会持续输出直到 Ctrl+C
- AI Agent 应使用 `--tail N` 非阻塞查看，而非 `-f`（除非需要流式处理）
- 建议轮询：`gssh logs <task> --tail 50` 每隔几秒执行一次

### 安全

- **密码永不出现在 AI 上下文中**：`auth add` 后密码加密存储，`auth ls` 不显示
- 凭据存储在 `~/.gssh/credentials/` 下
- daemon 仅监听 localhost，不暴露到网络

### 错误处理

- `exec` 的退出码与远程命令一致，非零退出码会被传递
- 使用 `--json` 时，错误信息仍走 stderr，JSON 数据走 stdout
- daemon 未运行时自动启动，无需手动 `daemon start`

### 路径格式

- 远程路径格式：`<session-id>:<path>`（如 `a1b2c3:/data/file.txt`）
- 本地路径：普通文件系统路径（如 `./file.txt` 或 `/home/user/file.txt`）
- `cp` 命令必须一端为远程、一端为本地
