package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"
	"gssh/internal"
)

var (
	authHost       string
	authPort       int
	authUser       string
	authPassword   string
	authKeyPath    string
	authPassphrase string
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "服务器凭据管理",
}

var authAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "添加服务器凭据（密码加密存储，不进入 AI 上下文）",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		name := args[0]
		if authHost == "" {
			fmt.Fprintln(os.Stderr, "错误: --host 必填")
			os.Exit(1)
		}
		if authUser == "" {
			authUser = "root"
		}
		if authPort == 0 {
			authPort = 22
		}

		// 如果没提供密码且没提供密钥，交互式读取密码
		if authPassword == "" && authKeyPath == "" {
			fmt.Printf("输入 %s@%s 的密码: ", authUser, authHost)
			bytes, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err == nil {
				authPassword = string(bytes)
			}
		}

		if authPassword == "" && authKeyPath == "" {
			fmt.Fprintln(os.Stderr, "错误: 必须提供 --password 或 --key")
			os.Exit(1)
		}

		client := getClient()
		cred := internal.Credential{
			Name:       name,
			Host:       authHost,
			Port:       authPort,
			Username:   authUser,
			Password:   authPassword,
			KeyPath:    authKeyPath,
			Passphrase: authPassphrase,
		}
		if err := client.AuthAdd(cred); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}

		printResult(
			map[string]string{"name": name, "host": authHost, "status": "added"},
			func() { fmt.Printf("✓ 服务器 '%s' 已添加 (%s@%s:%d)\n", name, authUser, authHost, authPort) },
		)
	},
}

var authLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "列出已保存的服务器（不显示密码）",
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		creds, err := client.AuthLs()
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}

		printResult(creds, func() {
			if len(creds) == 0 {
				fmt.Println("暂无服务器，用 'gssh auth add' 添加")
				return
			}
			fmt.Printf("%-15s %-20s %-8s %-15s\n", "NAME", "HOST", "PORT", "USER")
			for _, c := range creds {
				fmt.Printf("%-15s %-20s %-8d %-15s\n", c.Name, c.Host, c.Port, c.Username)
			}
		})
	},
}

var authRmCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "删除服务器凭据",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := getClient()
		if err := client.AuthRm(args[0]); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		printResult(
			map[string]string{"name": args[0], "status": "removed"},
			func() { fmt.Printf("✓ 服务器 '%s' 已删除\n", args[0]) },
		)
	},
}

func init() {
	authAddCmd.Flags().StringVarP(&authHost, "host", "H", "", "主机地址")
	authAddCmd.Flags().IntVarP(&authPort, "port", "p", 22, "SSH 端口")
	authAddCmd.Flags().StringVarP(&authUser, "user", "u", "root", "用户名")
	authAddCmd.Flags().StringVarP(&authPassword, "password", "P", "", "密码（不提供则交互输入）")
	authAddCmd.Flags().StringVarP(&authKeyPath, "key", "k", "", "私钥路径")
	authAddCmd.Flags().StringVarP(&authPassphrase, "passphrase", "", "", "私钥密码")

	authCmd.AddCommand(authAddCmd)
	authCmd.AddCommand(authLsCmd)
	authCmd.AddCommand(authRmCmd)
	rootCmd.AddCommand(authCmd)
}
