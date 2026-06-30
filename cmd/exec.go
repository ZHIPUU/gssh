package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var execNoStream bool // --no-stream 强制缓冲模式

var execCmd = &cobra.Command{
	Use:   "exec <session-id> <command>",
	Short: "在会话中执行命令（默认实时流式输出 + 服务器状态栏）",
	Args:  cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		sessionID := args[0]
		command := args[1]
		for _, a := range args[2:] {
			command += " " + a
		}

		client := getClient()

		// JSON 模式或 --no-stream：缓冲模式，返回完整结果
		if jsonOutput || execNoStream {
			result, err := client.Exec(sessionID, command)
			if err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
				os.Exit(1)
			}

			printResult(result, func() {
				if result.Stdout != "" {
					fmt.Print(result.Stdout)
				}
				if result.Stderr != "" {
					fmt.Fprint(os.Stderr, result.Stderr)
				}
				if result.ExitCode != 0 && result.Stdout == "" && result.Stderr == "" {
					fmt.Fprintf(os.Stderr, "退出码: %d\n", result.ExitCode)
				}
			})

			if result.ExitCode != 0 {
				os.Exit(result.ExitCode)
			}
			return
		}

		// 默认：流式模式 + 状态栏监控
		monitor := NewMonitor(client, sessionID)
		monitor.Start()
		defer monitor.Stop()

		if err := client.ExecStream(sessionID, command); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	execCmd.Flags().BoolVar(&execNoStream, "no-stream", false, "禁用流式输出（缓冲模式，等命令结束）")
	rootCmd.AddCommand(execCmd)
}
