package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"gssh/internal"
)

var daemonPort int

var daemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "守护进程管理",
}

var daemonStartCmd = &cobra.Command{
	Use:   "start",
	Short: "启动 daemon 守护进程",
	Run: func(cmd *cobra.Command, args []string) {
		store := getStore()
		d := internal.NewDaemon(store)
		if err := d.Start(daemonPort); err != nil {
			fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("gssh daemon 已启动，端口 %d\n", d.Port())
		fmt.Println("按 Ctrl+C 停止")

		// 保持运行
		select {}
	},
}

var daemonStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "停止 daemon",
	Run: func(cmd *cobra.Command, args []string) {
		store := getStore()
		port, err := store.GetDaemonPort()
		if err != nil {
			fmt.Println("daemon 未运行")
			return
		}
		// 通过 HTTP 停止太复杂，直接用端口找进程 kill
		// Windows 和 Unix 不同，用简单方法
		killProcessOnPort(port)
		// 删除端口文件
		os.Remove(internal.DefaultDataDir() + "/daemon.port")
		fmt.Println("daemon 已停止")
	},
}

var daemonStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "查看 daemon 状态",
	Run: func(cmd *cobra.Command, args []string) {
		store := getStore()
		port, err := store.GetDaemonPort()
		if err != nil {
			fmt.Println("daemon 未运行")
			return
		}
		client := internal.NewClient(port)
		if err := client.Health(); err != nil {
			fmt.Printf("daemon 端口 %d 但无响应: %v\n", port, err)
		} else {
			fmt.Printf("daemon 运行中，端口 %d\n", port)
		}
	},
}

func init() {
	daemonStartCmd.Flags().IntVarP(&daemonPort, "port", "p", 8422, "监听端口")
	daemonCmd.AddCommand(daemonStartCmd)
	daemonCmd.AddCommand(daemonStopCmd)
	daemonCmd.AddCommand(daemonStatusCmd)
	rootCmd.AddCommand(daemonCmd)
}

// 自动启动 daemon（后台进程）
func autoStartDaemon() error {
	store := getStore()
	port := 8422
	// 尝试读取已有端口
	if p, err := store.GetDaemonPort(); err == nil {
		port = p
	}

	cmd := exec.Command(os.Args[0], "daemon", "start", "--port", strconv.Itoa(port))
	setDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}

	// 等待端口文件出现
	for i := 0; i < 50; i++ {
		time.Sleep(200 * time.Millisecond)
		if p, err := store.GetDaemonPort(); err == nil {
			if client := internal.NewClient(p); client.Health() == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("daemon 启动超时")
}

func killProcessOnPort(port int) {
	// 简单实现：不在跨平台上完美，但够用
	if runtime.GOOS == "windows" {
		exec.Command("cmd", "/c", fmt.Sprintf(
			"for /f \"tokens=5\" %%a in ('netstat -ano ^| findstr :%d ^| findstr LISTENING') do taskkill /PID %%a /F",
			port)).Run()
	} else {
		exec.Command("fuser", "-k", fmt.Sprintf("%d/tcp", port)).Run()
	}
}

// 辅助：JSON 编码
func jsonEncoder(v interface{}) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
