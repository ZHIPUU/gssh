package internal

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// SSHManager 管理所有 SSH 连接和会话
type SSHManager struct {
	mu          sync.Mutex
	sessions    map[string]*ManagedSession
	store       *Store
	sshClients  map[string]*ssh.Client // server name → 共享连接
}

// ManagedSession 一个远程会话（有状态）
type ManagedSession struct {
	ID            string
	Server        string
	Name          string
	sshClient     *ssh.Client
	shellSession  *ssh.Session
	stdin         io.WriteCloser
	stdoutReader  *bufio.Reader
	mu            sync.Mutex
	alive         bool
	hasTmux       bool
	workDir       string
}

func NewSSHManager(store *Store) *SSHManager {
	return &SSHManager{
		sessions:   make(map[string]*ManagedSession),
		sshClients: make(map[string]*ssh.Client),
		store:      store,
	}
}

// 生成短 ID
func generateID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// 创建会话
func (m *SSHManager) CreateSession(id, serverName, sessionName string) (*ManagedSession, error) {
	cred, err := m.store.GetCredential(serverName)
	if err != nil {
		return nil, err
	}

	// 构建 SSH 配置
	config := &ssh.ClientConfig{
		User:            cred.Username,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // MVP 阶段先跳过 host key 校验
		Timeout:         30 * time.Second,
	}

	if cred.Password != "" {
		config.Auth = []ssh.AuthMethod{ssh.Password(cred.Password)}
	} else if cred.KeyPath != "" {
		key, err := loadPrivateKey(cred.KeyPath, cred.Passphrase)
		if err != nil {
			return nil, fmt.Errorf("加载私钥失败: %w", err)
		}
		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	} else {
		return nil, fmt.Errorf("未提供密码或私钥")
	}

	addr := fmt.Sprintf("%s:%d", cred.Host, cred.Port)
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败: %w", addr, err)
	}

	// 设置 keepalive
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			_, _, err := client.SendRequest("keepalive@golang.org", true, nil)
			if err != nil {
				return
			}
		}
	}()

	sess := &ManagedSession{
		ID:        id,
		Server:    serverName,
		Name:      sessionName,
		sshClient: client,
		alive:     true,
	}

	// 初始化持久 shell
	if err := sess.initShell(); err != nil {
		client.Close()
		return nil, fmt.Errorf("初始化 shell 失败: %w", err)
	}

	// 检测 tmux
	sess.hasTmux = sess.checkTmux()

	// 获取初始工作目录
	sess.workDir = sess.detectWorkDir()

	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()

	return sess, nil
}

// 获取会话
func (m *SSHManager) GetSession(id string) (*ManagedSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[id]
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", id)
	}
	if !sess.alive {
		return nil, fmt.Errorf("会话 %s 已断开", id)
	}
	return sess, nil
}

// 关闭会话
func (m *SSHManager) CloseSession(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	sess.close()
	delete(m.sessions, id)
	return nil
}

// 加载私钥
func loadPrivateKey(path, passphrase string) (ssh.Signer, error) {
	keyBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(passphrase))
	}
	return ssh.ParsePrivateKey(keyBytes)
}

// ========== ManagedSession 方法 ==========

// 初始化持久 shell（PTY，ECHO 关闭）
func (s *ManagedSession) initShell() error {
	session, err := s.sshClient.NewSession()
	if err != nil {
		return err
	}

	// 请求 PTY，关闭回显
	modes := ssh.TerminalModes{
		ssh.ECHO: 0,
	}
	if err := session.RequestPty("xterm", 80, 500, modes); err != nil {
		return err
	}

	stdin, _ := session.StdinPipe()
	stdout, _ := session.StdoutPipe()

	if err := session.Shell(); err != nil {
		return err
	}

	s.shellSession = session
	s.stdin = stdin
	s.stdoutReader = bufio.NewReaderSize(stdout, 1024*1024)

	// 等待 shell 就绪：发送标记并等待回显
	readyMarker := "GSSH_READY_" + generateID()
	fmt.Fprintf(stdin, "echo %s\n", readyMarker)

	// 读取直到看到就绪标记
	for {
		line, err := s.stdoutReader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("等待 shell 就绪失败: %w", err)
		}
		line = strings.TrimRight(line, "\r\n")
		// 去除可能的 ANSI 转义序列
		line = stripANSI(line)
		if line == readyMarker {
			break
		}
	}

	// 设置无提示符，减少噪音
	fmt.Fprintf(stdin, "export PS1='' PS2=''\n")
	// 等待一小段时间让设置生效
	time.Sleep(100 * time.Millisecond)
	// 清空缓冲区
	s.drainStdout()

	return nil
}

// 清空 stdout 缓冲（非阻塞）
func (s *ManagedSession) drainStdout() {
	// 设置非阻塞读取不太容易，用一个简单方法：发送标记后读到这里
	marker := "GSSH_DRAIN_" + generateID()
	fmt.Fprintf(s.stdin, "echo %s\n", marker)
	for {
		line, err := s.stdoutReader.ReadString('\n')
		if err != nil {
			return
		}
		if strings.Contains(stripANSI(strings.TrimRight(line, "\r\n")), marker) {
			return
		}
	}
}

// 检测 tmux 是否可用
func (s *ManagedSession) checkTmux() bool {
	result, err := s.rawExec("command -v tmux")
	if err != nil {
		return false
	}
	return strings.TrimSpace(result.Stdout) != ""
}

// 检测当前工作目录
func (s *ManagedSession) detectWorkDir() string {
	result, err := s.rawExec("pwd")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(result.Stdout)
}

// 原始 exec（不带状态管理，用于内部命令）
func (s *ManagedSession) rawExec(cmd string) (*ExecResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.alive || s.shellSession == nil {
		return nil, fmt.Errorf("会话已断开")
	}

	id := generateID()
	startMarker := "GSSH_S_" + id
	endMarker := "GSSH_E_" + id
	heredocEnd := "GSSH_EOF_" + id

	// 用 heredoc 安全传递命令，避免引号问题
	script := fmt.Sprintf("cat > /tmp/gssh_%s.cmd <<'%s'\n%s\n%s\necho %s; bash /tmp/gssh_%s.cmd; echo; echo %s$?\n",
		id, heredocEnd, cmd, heredocEnd, startMarker, id, endMarker)

	if _, err := s.stdin.Write([]byte(script)); err != nil {
		s.alive = false
		return nil, fmt.Errorf("发送命令失败: %w", err)
	}

	var output bytes.Buffer
	started := false
	exitCode := -1

	for {
		line, err := s.stdoutReader.ReadString('\n')
		if err != nil {
			s.alive = false
			return nil, fmt.Errorf("读取输出失败: %w", err)
		}
		line = stripANSI(strings.TrimRight(line, "\r\n"))

		if line == startMarker {
			started = true
			continue
		}
		if started {
			if strings.HasPrefix(line, endMarker) {
				exitStr := strings.TrimPrefix(line, endMarker)
				exitCode, _ = strconv.Atoi(strings.TrimSpace(exitStr))
				break
			}
			output.WriteString(line)
			output.WriteString("\n")
		}
	}

	// 去掉末尾多余的空行（由 echo 添加）
	result := output.String()
	if strings.HasSuffix(result, "\n\n") {
		result = result[:len(result)-1]
	}

	return &ExecResult{
		Stdout:   result,
		ExitCode: exitCode,
	}, nil
}

// Exec 在会话中执行命令（状态保持：cwd/env 跨调用保持）
func (s *ManagedSession) Exec(cmd string) (*ExecResult, error) {
	return s.rawExec(cmd)
}

// Run 启动长任务（nohup，断线不死）
func (s *ManagedSession) Run(cmd string) (*Task, error) {
	taskID := generateID()
	stateDir := fmt.Sprintf("/tmp/gssh/%s", s.ID)
	logFile := fmt.Sprintf("%s/%s.log", stateDir, taskID)
	exitFile := fmt.Sprintf("%s/%s.exit", stateDir, taskID)
	cmdFile := fmt.Sprintf("%s/%s_cmd.sh", stateDir, taskID)
	heredocEnd := "GSSH_RUN_EOF_" + taskID

	// 写入命令文件，然后用 nohup 后台执行
	script := fmt.Sprintf(`mkdir -p %s
cat > %s <<'%s'
%s
%s
nohup bash -c 'bash %s; echo $? > %s' > %s 2>&1 &
echo $!
`, stateDir, cmdFile, heredocEnd, cmd, heredocEnd, cmdFile, exitFile, logFile)

	session, err := s.sshClient.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	var stdout bytes.Buffer
	session.Stdout = &stdout
	if err := session.Run(script); err != nil {
		return nil, fmt.Errorf("启动任务失败: %w", err)
	}

	pid, _ := strconv.Atoi(strings.TrimSpace(stdout.String()))

	return &Task{
		ID:        taskID,
		SessionID: s.ID,
		Command:   cmd,
		PID:       pid,
		LogFile:   logFile,
		ExitFile:  exitFile,
		CreatedAt: time.Now().Unix(),
		Status:    "running",
	}, nil
}

// CheckTask 检查任务状态
func (s *ManagedSession) CheckTask(task *Task) error {
	session, err := s.sshClient.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	script := fmt.Sprintf(`
if ps -p %d > /dev/null 2>&1; then
    echo "running"
else
    echo "done"
    [ -f %s ] && cat %s || echo "-1"
fi
`, task.PID, task.ExitFile, task.ExitFile)

	var stdout bytes.Buffer
	session.Stdout = &stdout
	session.Run(script)

	output := strings.TrimSpace(stdout.String())
	lines := strings.Split(output, "\n")
	if len(lines) > 0 {
		switch strings.TrimSpace(lines[0]) {
		case "running":
			task.Status = "running"
		default:
			task.Status = "done"
			if len(lines) > 1 {
				task.ExitCode, _ = strconv.Atoi(strings.TrimSpace(lines[1]))
			}
		}
	}
	return nil
}

// StopTask 停止任务
func (s *ManagedSession) StopTask(task *Task) error {
	session, err := s.sshClient.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	// 先 SIGTERM，再 SIGKILL
	session.Run(fmt.Sprintf("kill %d 2>/dev/null; sleep 1; kill -9 %d 2>/dev/null; echo ok", task.PID, task.PID))
	task.Status = "stopped"
	return nil
}

// LogsTail 读取日志末尾 N 行
func (s *ManagedSession) LogsTail(logFile string, tail int) (string, error) {
	session, err := s.sshClient.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var stdout bytes.Buffer
	session.Stdout = &stdout
	cmd := fmt.Sprintf("tail -n %d %s 2>/dev/null || echo '(日志文件不存在或为空)'", tail, logFile)
	session.Run(cmd)
	return stdout.String(), nil
}

// LogsFollow 实时跟随日志，返回 reader
func (s *ManagedSession) LogsFollow(logFile string, tail int) (io.Reader, *ssh.Session, error) {
	session, err := s.sshClient.NewSession()
	if err != nil {
		return nil, nil, err
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		return nil, nil, err
	}

	cmd := fmt.Sprintf("tail -f -n %d %s 2>/dev/null", tail, logFile)
	if err := session.Start(cmd); err != nil {
		session.Close()
		return nil, nil, err
	}

	return stdout, session, nil
}

// Upload 上传文件
func (s *ManagedSession) Upload(localPath, remotePath string) error {
	sftpClient, err := sftp.NewClient(s.sshClient)
	if err != nil {
		return err
	}
	defer sftpClient.Close()

	localFile, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("打开本地文件失败: %w", err)
	}
	defer localFile.Close()

	// 确保远程目录存在
	remoteDir := remotePath
	if idx := strings.LastIndex(remotePath, "/"); idx > 0 {
		remoteDir = remotePath[:idx]
		sftpClient.MkdirAll(remoteDir)
	}

	remoteFile, err := sftpClient.Create(remotePath)
	if err != nil {
		return fmt.Errorf("创建远程文件失败: %w", err)
	}
	defer remoteFile.Close()

	_, err = io.Copy(remoteFile, localFile)
	return err
}

// UploadFromReader 从 reader 上传到远程
func (s *ManagedSession) UploadFromReader(reader io.Reader, remotePath string) error {
	sftpClient, err := sftp.NewClient(s.sshClient)
	if err != nil {
		return err
	}
	defer sftpClient.Close()

	remoteDir := remotePath
	if idx := strings.LastIndex(remotePath, "/"); idx > 0 {
		remoteDir = remotePath[:idx]
		sftpClient.MkdirAll(remoteDir)
	}

	remoteFile, err := sftpClient.Create(remotePath)
	if err != nil {
		return err
	}
	defer remoteFile.Close()

	_, err = io.Copy(remoteFile, reader)
	return err
}

// Download 下载文件到本地
func (s *ManagedSession) Download(remotePath, localPath string) error {
	sftpClient, err := sftp.NewClient(s.sshClient)
	if err != nil {
		return err
	}
	defer sftpClient.Close()

	remoteFile, err := sftpClient.Open(remotePath)
	if err != nil {
		return fmt.Errorf("打开远程文件失败: %w", err)
	}
	defer remoteFile.Close()

	localFile, err := os.Create(localPath)
	if err != nil {
		return fmt.Errorf("创建本地文件失败: %w", err)
	}
	defer localFile.Close()

	_, err = io.Copy(localFile, remoteFile)
	return err
}

// DownloadToWriter 下载远程文件到 writer
func (s *ManagedSession) DownloadToWriter(remotePath string, writer io.Writer) error {
	sftpClient, err := sftp.NewClient(s.sshClient)
	if err != nil {
		return err
	}
	defer sftpClient.Close()

	remoteFile, err := sftpClient.Open(remotePath)
	if err != nil {
		return err
	}
	defer remoteFile.Close()

	_, err = io.Copy(writer, remoteFile)
	return err
}

// close 关闭会话
func (s *ManagedSession) close() {
	s.alive = false
	if s.shellSession != nil {
		s.shellSession.Close()
	}
	if s.sshClient != nil {
		s.sshClient.Close()
	}
}

// ANSI 转义序列正则
var ansiEsc = "\x1b"

// 去除 ANSI 转义序列
func stripANSI(s string) string {
	var result strings.Builder
	result.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) {
			// 跳过 ANSI 转义序列
			i++
			if i < len(s) && s[i] == '[' {
				i++
				for i < len(s) && s[i] != 'm' && s[i] != 'H' && s[i] != 'J' && s[i] != 'K' {
					i++
				}
				if i < len(s) {
					i++ // 跳过终止符
				}
				continue
			}
		}
		result.WriteByte(s[i])
		i++
	}
	return result.String()
}
