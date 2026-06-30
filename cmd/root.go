package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gssh/internal"
)

var (
	jsonOutput bool
	dataDir    string
)

var rootCmd = &cobra.Command{
	Use:   "gssh",
	Short: "gssh - AI 友好的 SSH 会话管理工具",
	Long: `gssh 是一个为 AI/LLM 设计的 SSH 会话管理工具。

核心特性:
  - 有状态会话: 工作目录、环境变量跨命令保持
  - 长任务托管: nohup 后台运行，断线不死
  - 日志跟随: docker logs 风格的实时日志
  - 文件传输: SFTP 双向传输
  - 凭据隔离: 密码加密存储，不进入 AI 上下文

快速开始:
  gssh daemon start                    # 启动守护进程
  gssh auth add gpu1 -H 1.2.3.4 -u root -P password
  gssh session create --server gpu1    # 创建会话
  gssh exec <session> "nvidia-smi"     # 执行命令（状态保持）
  gssh run  <session> "python train.py" # 启动长任务
  gssh logs <task> -f                   # 实时跟随日志
  gssh cp local.txt <session>:remote/   # 上传文件`,
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "JSON 格式输出（AI 友好）")
	rootCmd.PersistentFlags().StringVar(&dataDir, "data-dir", "", "数据目录（默认 ~/.gssh）")
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// Backend 统一后端接口（daemon 模式和直连模式都实现）
type Backend interface {
	AuthAdd(cred internal.Credential) error
	AuthLs() ([]internal.Credential, error)
	AuthRm(name string) error
	SessionCreate(server, name string) (*internal.Session, error)
	SessionLs() ([]*internal.Session, error)
	SessionInspect(id string) (map[string]interface{}, error)
	SessionStop(id string) error
	Exec(sessionID, cmd string) (*internal.ExecResult, error)
	ExecStream(sessionID, cmd string) error
	Run(sessionID, cmd string) (*internal.Task, error)
	TaskLs() ([]*internal.Task, error)
	TaskStop(id string) error
	LogsTail(sessionID, taskID string, tail int) (string, error)
	LogsFollow(sessionID, taskID string, tail int) error
	LogsFollowMax(sessionID, taskID string, tail, maxLines int) error
	Upload(sessionID, localPath, remotePath string) error
	Download(sessionID, remotePath, localPath string) error
	UploadRecursive(sessionID, localPath, remotePath string) error
	DownloadRecursive(sessionID, remotePath, localPath string) error
	Health() error
}

// 获取 store 实例
func getStore() *internal.Store {
	dir := dataDir
	if dir == "" {
		dir = internal.DefaultDataDir()
	}
	store, err := internal.NewStore(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
	return store
}

// 获取后端：优先 daemon（HTTP API），失败则用直连模式
func getBackend() Backend {
	store := getStore()

	// 尝试连接 daemon
	client, err := internal.NewClientFromStore(store)
	if err == nil {
		if err := client.Health(); err == nil {
			return client
		}
	}

	// daemon 不可用，回退到直连模式
	// 如果是 daemon 子命令，不回退
	if daemonMode {
		fmt.Fprintln(os.Stderr, "daemon 未运行，正在自动启动...")
		if err := autoStartDaemon(); err != nil {
			fmt.Fprintf(os.Stderr, "自动启动失败: %v\n请手动运行 'gssh daemon start'\n", err)
			os.Exit(1)
		}
		store = getStore()
		client, err = internal.NewClientFromStore(store)
		if err != nil {
			fmt.Fprintf(os.Stderr, "连接 daemon 失败: %v\n请运行 'gssh daemon start'\n", err)
			os.Exit(1)
		}
		if err := internal.WaitForDaemon(getPort(store), 0); err != nil {
			fmt.Fprintf(os.Stderr, "等待 daemon 超时: %v\n", err)
			os.Exit(1)
		}
		return client
	}

	// 直连模式：CLI 直接发起 SSH，不需要 daemon
	return internal.NewDirectClient(store)
}

// 标记是否是 daemon 子命令
var daemonMode bool

// 兼容旧代码
func getClient() Backend {
	return getBackend()
}

func getPort(store *internal.Store) int {
	port, _ := store.GetDaemonPort()
	return port
}

// 打印 JSON 或文本
func printResult(v interface{}, textFn func()) {
	if jsonOutput {
		fmt.Print(toJSON(v))
	} else {
		textFn()
	}
}

func toJSON(v interface{}) string {
	data, err := jsonEncoder(v)
	if err != nil {
		return "{}"
	}
	return string(data) + "\n"
}
