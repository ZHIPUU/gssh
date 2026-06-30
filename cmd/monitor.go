package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// statsBarLines 状态栏占用的行数（含边框）
const statsBarLines = 5

// Monitor 服务器资源监控器，在终端顶部显示固定状态栏
type Monitor struct {
	client    Backend
	sessionID string
	stopCh    chan struct{}
	enabled   bool
}

// NewMonitor 创建监控器
func NewMonitor(client Backend, sessionID string) *Monitor {
	// 非终端（管道/重定向）或 JSON 模式下不启用
	fi, _ := os.Stdout.Stat()
	if (fi.Mode() & os.ModeCharDevice) == 0 {
		return &Monitor{enabled: false}
	}
	if jsonOutput {
		return &Monitor{enabled: false}
	}
	return &Monitor{
		client:    client,
		sessionID: sessionID,
		stopCh:    make(chan struct{}),
		enabled:   true,
	}
}

// Start 启动监控器：设置滚动区域 + 开始后台轮询
func (m *Monitor) Start() {
	if !m.enabled {
		return
	}

	// 移动光标到终端顶部
	fmt.Print("\033[1;1H")
	// 清屏
	fmt.Print("\033[2J")

	// 留出 statsBarLines 行给状态栏
	// 设置滚动区域：从 statsBarLines+1 行到终端底部
	// DECSTBM 命令会自动 clamp 到终端实际高度
	fmt.Printf("\033[%d;999r", statsBarLines+1)

	// 移动光标到滚动区域起始位置
	fmt.Printf("\033[%d;1H", statsBarLines+1)

	// 启动后台轮询
	go m.pollLoop()
}

// Stop 停止监控器：恢复终端设置
func (m *Monitor) Stop() {
	if !m.enabled {
		return
	}
	close(m.stopCh)

	// 重置滚动区域
	fmt.Print("\033[r")
	// 移动光标到终端底部
	fmt.Print("\033[999;1H\n")
}

// pollLoop 后台轮询服务器状态
func (m *Monitor) pollLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	m.updateStats()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.updateStats()
		}
	}
}

// updateStats 获取服务器状态并更新顶部状态栏
func (m *Monitor) updateStats() {
	// 保存当前光标位置
	fmt.Print("\033[s")

	// 移动到终端顶部
	fmt.Print("\033[1;1H")

	// 获取服务器状态
	stats := m.fetchStats()

	// 绘制状态栏
	width := 80 // 默认宽度，会被实际内容覆盖
	line := strings.Repeat("─", width)

	fmt.Printf("\033[36m┌%s┐\033[0m\n", line[:width-2])
	fmt.Printf("\033[36m│\033[0m \033[1mCPU\033[0m %-12s  \033[1mMEM\033[0m %-16s  \033[1mGPU\033[0m %-8s \033[36m│\033[0m\n",
		stats["cpu"], stats["mem"], stats["gpu_util"])
	fmt.Printf("\033[36m│\033[0m \033[1mVRAM\033[0m %-14s \033[1mDISK\033[0m %-20s \033[1mGPU\033[0m %-10s\033[36m│\033[0m\n",
		stats["vram"], stats["disk"], stats["gpu_name"])
	fmt.Printf("\033[36m│\033[0m \033[2m%-76s\033[36m│\033[0m\n", stats["session"])
	fmt.Printf("\033[36m└%s┘\033[0m\n", line[:width-2])

	// 恢复光标位置
	fmt.Print("\033[u")

	// 强制刷新
	os.Stdout.Sync()
}

// fetchStats 通过 SSH exec 获取服务器资源状态
func (m *Monitor) fetchStats() map[string]string {
	result := map[string]string{
		"cpu":      "N/A",
		"mem":      "N/A",
		"gpu_util": "N/A",
		"gpu_name": "N/A",
		"vram":     "N/A",
		"disk":     "N/A",
		"session":  fmt.Sprintf("Session: %s", m.sessionID),
	}

	// 单条命令获取所有状态
	cmd := `echo "===GSSH_STATS==="; ` +
		`grep 'cpu ' /proc/stat | awk '{usage=($2+$4)*100/($2+$4+$5)} END {printf "%.0f%%", usage}'; echo; ` +
		`free -m | awk '/Mem:/{printf "%dM/%dM", $3, $2}'; echo; ` +
		`nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total --format=csv,noheader,nounits 2>/dev/null || echo "NA,0,0,0"; echo; ` +
		`df -h / | awk 'NR==2{printf "%s/%s(%s)", $3, $2, $5}'`

	r, err := m.client.Exec(m.sessionID, cmd)
	if err != nil || r == nil {
		return result
	}

	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	// 找到标记行之后的数据
	start := 0
	for i, line := range lines {
		if strings.Contains(line, "===GSSH_STATS===") {
			start = i + 1
			break
		}
	}

	if start < len(lines) {
		result["cpu"] = strings.TrimSpace(lines[start])
	}
	if start+1 < len(lines) {
		result["mem"] = strings.TrimSpace(lines[start+1])
	}
	if start+2 < len(lines) {
		gpuParts := strings.Split(strings.TrimSpace(lines[start+2]), ",")
		if len(gpuParts) >= 4 {
			result["gpu_name"] = strings.TrimSpace(gpuParts[0])
			result["gpu_util"] = strings.TrimSpace(gpuParts[1]) + "%"
			result["vram"] = fmt.Sprintf("%s/%s MiB", strings.TrimSpace(gpuParts[2]), strings.TrimSpace(gpuParts[3]))
		}
	}
	if start+3 < len(lines) {
		result["disk"] = strings.TrimSpace(lines[start+3])
	}

	return result
}
