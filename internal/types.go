package internal

// 服务器凭据（加密存储）
type Credential struct {
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password,omitempty"`
	KeyPath    string `json:"key_path,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// 会话
type Session struct {
	ID        string `json:"id"`
	Server    string `json:"server"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	CreatedAt int64  `json:"created_at"`
	Status    string `json:"status"` // active / disconnected / stopped
	HasTmux   bool   `json:"has_tmux"`
	WorkDir   string `json:"work_dir,omitempty"`
}

// 长任务
type Task struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Server    string `json:"server"` // 服务器名（session 删除后仍可查日志）
	Command   string `json:"command"`
	PID       int    `json:"pid"`
	LogFile   string `json:"log_file"`
	ExitFile  string `json:"exit_file"`
	CreatedAt int64  `json:"created_at"`
	Status    string `json:"status"` // running / done / stopped / failed
	ExitCode  int    `json:"exit_code,omitempty"`
}

// exec 返回
type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

// 持久化状态
type State struct {
	Credentials map[string]Credential `json:"credentials"` // 加密块，仅存 name→占位
	Sessions    map[string]*Session   `json:"sessions"`
	Tasks       map[string]*Task      `json:"tasks"`
}

// API 请求体
type CreateSessionReq struct {
	Server string `json:"server"`
	Name   string `json:"name"`
}

type ExecReq struct {
	Cmd string `json:"cmd"`
}

type RunReq struct {
	Cmd string `json:"cmd"`
}

type CpReq struct {
	Direction  string `json:"direction"` // upload / download
	RemotePath string `json:"remote_path"`
}

// API 通用响应
type APIResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}
