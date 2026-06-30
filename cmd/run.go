package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use:   "run <session-id> <command>",
	Short: "启动长任务（nohup 后台运行，断线不死，立即返回 task-id）",
	Args:  cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		sessionID := args[0]
		command := args[1]
		for _, a := range args[2:] {
			command += " " + a
		}

		client := getClient()
		task, err := client.Run(sessionID, command)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}

		printResult(task, func() {
			fmt.Printf("✓ 任务已启动\n")
			fmt.Printf("  Task ID: %s\n", task.ID)
			fmt.Printf("  PID:     %d\n", task.PID)
			fmt.Printf("  日志:    %s\n", task.LogFile)
			fmt.Printf("\n用 'gssh logs %s -f' 实时查看日志\n", task.ID)
			fmt.Printf("用 'gssh task stop %s' 停止任务\n", task.ID)
		})
	},
}

func init() {
	rootCmd.AddCommand(runCmd)
}
