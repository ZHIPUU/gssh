package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var cpRecursive bool
var cpQuiet bool

var cpCmd = &cobra.Command{
	Use:   "cp <src> <dst>",
	Short: "文件/文件夹传输（双向 SFTP，支持递归和进度）\n格式: gssh cp local.txt <session>:remote/path  (上传)\n      gssh cp <session>:remote/path local.txt  (下载)\n      gssh cp -r ./folder <session>:/remote/dir/  (递归上传文件夹)",
	Args:  cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		src := args[0]
		dst := args[1]

		client := getClient()

		srcRemote := isRemotePath(src)
		dstRemote := isRemotePath(dst)

		if dstRemote && !srcRemote {
			// 上传: local → session:remote
			sessionID, remotePath := splitRemote(dst)
			if cpRecursive {
				if err := client.UploadRecursive(sessionID, src, remotePath); err != nil {
					fmt.Fprintf(os.Stderr, "上传失败: %v\n", err)
					os.Exit(1)
				}
			} else {
				if err := client.Upload(sessionID, src, remotePath); err != nil {
					fmt.Fprintf(os.Stderr, "上传失败: %v\n", err)
					os.Exit(1)
				}
			}
			printResult(
				map[string]string{"direction": "upload", "local": src, "remote": remotePath},
				func() { fmt.Printf("✓ 已上传 %s → %s:%s\n", src, sessionID, remotePath) },
			)
		} else if srcRemote && !dstRemote {
			// 下载: session:remote → local
			sessionID, remotePath := splitRemote(src)
			if cpRecursive {
				if err := client.DownloadRecursive(sessionID, remotePath, dst); err != nil {
					fmt.Fprintf(os.Stderr, "下载失败: %v\n", err)
					os.Exit(1)
				}
			} else {
				if err := client.Download(sessionID, remotePath, dst); err != nil {
					fmt.Fprintf(os.Stderr, "下载失败: %v\n", err)
					os.Exit(1)
				}
			}
			printResult(
				map[string]string{"direction": "download", "remote": remotePath, "local": dst},
				func() { fmt.Printf("✓ 已下载 %s:%s → %s\n", sessionID, remotePath, dst) },
			)
		} else {
			fmt.Fprintln(os.Stderr, "错误: 一端必须是 <session-id>:<path>，另一端是本地路径")
			fmt.Fprintf(os.Stderr, "  src=%s (remote=%v)\n  dst=%s (remote=%v)\n", src, srcRemote, dst, dstRemote)
			os.Exit(1)
		}
	},
}

// isRemotePath 判断路径是否为 <session-id>:<remote-path> 格式
// 区分 Windows 盘符（如 D:/path）和远程路径（如 9ca7acb1b94c:/root/path）
func isRemotePath(p string) bool {
	idx := strings.Index(p, ":")
	if idx <= 0 {
		return false
	}
	prefix := p[:idx]
	if len(prefix) == 1 {
		return false
	}
	return true
}

func splitRemote(p string) (string, string) {
	idx := strings.Index(p, ":")
	return p[:idx], p[idx+1:]
}

func init() {
	cpCmd.Flags().BoolVarP(&cpRecursive, "recursive", "r", false, "递归传输文件夹")
	cpCmd.Flags().BoolVarP(&cpQuiet, "quiet", "q", false, "静默模式（不显示进度）")
	rootCmd.AddCommand(cpCmd)
}
