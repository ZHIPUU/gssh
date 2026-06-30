package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var taskCmd = &cobra.Command{
	Use:   "task",
	Short: "长任务管理",
}

var taskLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "列出所有任务",
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		tasks, err := client.TaskLs()
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(tasks, func() {
			if len(tasks) == 0 {
				fmt.Println("暂无任务")
				return
			}
			fmt.Printf("%-10s %-10s %-10s %-12s %-20s\n", "ID", "SESSION", "PID", "STATUS", "COMMAND")
			for _, t := range tasks {
				cmd := t.Command
				if len(cmd) > 20 {
					cmd = cmd[:17] + "..."
				}
				fmt.Printf("%-10s %-10s %-10d %-12s %-20s\n", t.ID, t.SessionID, t.PID, t.Status, cmd)
			}
		})
	},
}

var taskStopCmd = &cobra.Command{
	Use:   "stop <task-id>",
	Short: "停止任务",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		if err := client.TaskStop(args[0]); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(
			map[string]string{"id": args[0], "status": "stopped"},
			func() { fmt.Printf("✓ 任务 %s 已停止\n", args[0]) },
		)
	},
}

func init() {
	taskCmd.AddCommand(taskLsCmd)
	taskCmd.AddCommand(taskStopCmd)
	rootCmd.AddCommand(taskCmd)
}


