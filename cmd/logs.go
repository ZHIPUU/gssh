package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

var (
	logsTail     int
	logsFollow   bool
	logsMaxLines int // 新增：收到 N 行后自动退出
)

var logsCmd = &cobra.Command{
	Use:   "logs <task-id|session-id> [-f] [--tail N] [--max-lines N]",
	Short: "查看日志（docker logs 风格：--tail/-f，-f 时显示状态栏，--max-lines 限制行数后自动退出）",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		id := args[0]
		client := getClient()

		// 先尝试作为 task ID
		tasks, _ := client.TaskLs()
		isTask := false
		var sessionID string
		for _, t := range tasks {
			if t.ID == id {
				isTask = true
				sessionID = t.SessionID
				break
			}
		}
		if !isTask {
			sessionID = id
		}

		if logsFollow {
			// 实时跟随 + 状态栏
			monitor := NewMonitor(client, sessionID)
			monitor.Start()
			defer monitor.Stop()

			if isTask {
				if err := client.LogsFollowMax("", id, logsTail, logsMaxLines); err != nil {
					fmt.Fprintf(os.Stderr, "错误: %v\n", err)
					os.Exit(1)
				}
			} else {
				if err := client.LogsFollowMax(id, "", logsTail, logsMaxLines); err != nil {
					fmt.Fprintf(os.Stderr, "错误: %v\n", err)
					os.Exit(1)
				}
			}
		} else {
			// 静态读取
			var output string
			var err error
			if isTask {
				output, err = client.LogsTail("", id, logsTail)
			} else {
				output, err = client.LogsTail(id, "", logsTail)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
				os.Exit(1)
			}
			printResult(map[string]string{"logs": output}, func() {
				fmt.Print(output)
			})
		}
	},
}

func init() {
	logsCmd.Flags().IntVarP(&logsTail, "tail", "n", 100, "显示最后 N 行")
	logsCmd.Flags().BoolVarP(&logsFollow, "follow", "f", false, "实时跟随日志（显示状态栏）")
	logsCmd.Flags().IntVar(&logsMaxLines, "max-lines", 0, "收到 N 行后自动退出（0=不限制，AI 友好）")
	rootCmd.AddCommand(logsCmd)
}

// copyMaxLines 从 reader 逐行读取并写入 writer，达到 maxLines 行后停止
// maxLines <= 0 表示不限制
func copyMaxLines(w io.Writer, r io.Reader, maxLines int) error {
	if maxLines <= 0 {
		_, err := io.Copy(w, r)
		return err
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB 缓冲，支持长行
	count := 0
	for scanner.Scan() {
		line := scanner.Text() + "\n"
		if _, err := w.Write([]byte(line)); err != nil {
			return err
		}
		count++
		if count >= maxLines {
			return nil
		}
	}
	return scanner.Err()
}
