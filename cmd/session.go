package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var sessionName string

var sessionCmd = &cobra.Command{
	Use:     "session",
	Aliases: []string{"sess", "s"},
	Short:   "会话管理",
}

var sessionCreateCmd = &cobra.Command{
	Use:   "create --server <name>",
	Short: "创建 SSH 会话（连接服务器）",
	Run: func(cmd *cobra.Command, args []string) {
		if sessionServer == "" {
			fmt.Fprintln(os.Stderr, "错误: --server 必填")
			os.Exit(1)
		}
		client := getClient()
		sess, err := client.SessionCreate(sessionServer, sessionName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(sess, func() {
			fmt.Printf("✓ 会话已创建\n")
			fmt.Printf("  ID:       %s\n", sess.ID)
			fmt.Printf("  服务器:   %s\n", sess.Server)
			fmt.Printf("  工作目录: %s\n", sess.WorkDir)
			fmt.Printf("  tmux:     %v\n", sess.HasTmux)
			fmt.Printf("\n使用 'gssh exec %s \"命令\"' 执行命令\n", sess.ID)
		})
	},
}

var sessionLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "列出活跃会话",
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		sessions, err := client.SessionLs()
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(sessions, func() {
			if len(sessions) == 0 {
				fmt.Println("暂无活跃会话")
				return
			}
			fmt.Printf("%-10s %-15s %-12s %-20s %-10s\n", "ID", "SERVER", "STATUS", "WORKDIR", "TMUX")
			for _, s := range sessions {
				fmt.Printf("%-10s %-15s %-12s %-20s %-10v\n",
					s.ID, s.Server, s.Status, truncate(s.WorkDir, 20), s.HasTmux)
			}
		})
	},
}

var sessionInspectCmd = &cobra.Command{
	Use:   "inspect <session-id>",
	Short: "查看会话详情（含 GPU 状态）",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		info, err := client.SessionInspect(args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(info, func() {
			fmt.Printf("会话 ID:   %v\n", info["id"])
			fmt.Printf("服务器:    %v\n", info["server"])
			fmt.Printf("工作目录:  %v\n", info["workDir"])
			fmt.Printf("tmux:      %v\n", info["hasTmux"])
			fmt.Printf("存活:      %v\n", info["alive"])
			if gpu, ok := info["gpu"]; ok {
				fmt.Printf("GPU:       %v\n", gpu)
			}
		})
	},
}

var sessionStopCmd = &cobra.Command{
	Use:   "stop <session-id>",
	Short: "关闭会话",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		if err := client.SessionStop(args[0]); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(
			map[string]string{"id": args[0], "status": "stopped"},
			func() { fmt.Printf("✓ 会话 %s 已关闭\n", args[0]) },
		)
	},
}

var sessionServer string

func init() {
	sessionCreateCmd.Flags().StringVarP(&sessionServer, "server", "s", "", "服务器名称")
	sessionCreateCmd.Flags().StringVarP(&sessionName, "name", "n", "", "会话名称（可选）")

	sessionCmd.AddCommand(sessionCreateCmd)
	sessionCmd.AddCommand(sessionLsCmd)
	sessionCmd.AddCommand(sessionInspectCmd)
	sessionCmd.AddCommand(sessionStopCmd)
	rootCmd.AddCommand(sessionCmd)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
