package internal

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// DirectClient 直连模式：CLI 直接发起 SSH 连接，不经过 daemon
// 适用于沙箱环境或无需 daemon 的场景
type DirectClient struct {
	store *Store
}

func NewDirectClient(store *Store) *DirectClient {
	return &DirectClient{store: store}
}

// 建立 SSH 连接
func (c *DirectClient) connect(serverName string) (*ssh.Client, error) {
	cred, err := c.store.GetCredential(serverName)
	if err != nil {
		return nil, err
	}

	config := &ssh.ClientConfig{
		User:            cred.Username,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         30 * time.Second,
	}

	if cred.Password != "" {
		config.Auth = []ssh.AuthMethod{ssh.Password(cred.Password)}
	} else if cred.KeyPath != "" {
		key, err := loadPrivateKey(cred.KeyPath, cred.Passphrase)
		if err != nil {
			return nil, err
		}
		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	}

	addr := fmt.Sprintf("%s:%d", cred.Host, cred.Port)
	return ssh.Dial("tcp", addr, config)
}

// AuthAdd 添加凭据
func (c *DirectClient) AuthAdd(cred Credential) error {
	return c.store.SaveCredential(cred)
}

// AuthLs 列出凭据
func (c *DirectClient) AuthLs() ([]Credential, error) {
	return c.store.ListCredentials(), nil
}

// AuthRm 删除凭据
func (c *DirectClient) AuthRm(name string) error {
	return c.store.DeleteCredential(name)
}

// SessionCreate 创建会话（直连模式下只记录元数据）
func (c *DirectClient) SessionCreate(server, name string) (*Session, error) {
	cred, err := c.store.GetCredential(server)
	if err != nil {
		return nil, err
	}

	// 测试连接
	client, err := c.connect(server)
	if err != nil {
		return nil, err
	}

	// 获取初始工作目录和 tmux 检测
	workDir := ""
	hasTmux := false
	if session, err := client.NewSession(); err == nil {
		if output, err := session.CombinedOutput("pwd"); err == nil {
			workDir = strings.TrimSpace(string(output))
		}
		session.Close()
	}
	if session, err := client.NewSession(); err == nil {
		if output, err := session.CombinedOutput("command -v tmux"); err == nil {
			hasTmux = strings.TrimSpace(string(output)) != ""
		}
		session.Close()
	}
	client.Close()

	id := generateID()
	sess := &Session{
		ID:        id,
		Server:    server,
		Name:      name,
		Host:      fmt.Sprintf("%s:%d", cred.Host, cred.Port),
		CreatedAt: time.Now().Unix(),
		Status:    "active",
		HasTmux:   hasTmux,
		WorkDir:   workDir,
	}
	c.store.SaveSession(sess)

	// 在远程创建状态目录
	c.remoteExec(server, fmt.Sprintf("mkdir -p /tmp/gssh/%s", id))

	return sess, nil
}

// SessionLs 列出会话
func (c *DirectClient) SessionLs() ([]*Session, error) {
	return c.store.ListSessions(), nil
}

// SessionInspect 查看会话详情
func (c *DirectClient) SessionInspect(id string) (map[string]interface{}, error) {
	sess, ok := c.store.GetSession(id)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", id)
	}

	info := map[string]interface{}{
		"id":      sess.ID,
		"server":  sess.Server,
		"workDir": sess.WorkDir,
		"hasTmux": sess.HasTmux,
		"alive":   true,
	}

	// 尝试获取 GPU 信息
	if result, err := c.Exec(id, "nvidia-smi --query-gpu=name,memory.used,memory.total,utilization.gpu --format=csv,noheader 2>/dev/null || echo '无GPU'"); err == nil {
		info["gpu"] = strings.TrimSpace(result.Stdout)
	}

	return info, nil
}

// SessionStop 关闭会话
func (c *DirectClient) SessionStop(id string) error {
	c.store.DeleteSession(id)
	return nil
}

// remoteExec 在远程执行命令（内部使用）
func (c *DirectClient) remoteExec(serverName, cmd string) (*ExecResult, error) {
	client, err := c.connect(serverName)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	err = session.Run(cmd)

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*ssh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return nil, err
		}
	}

	return &ExecResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: exitCode,
	}, nil
}

// Exec 在会话中执行命令（状态保持：通过远程状态文件）
func (c *DirectClient) Exec(sessionID, cmd string) (*ExecResult, error) {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", sessionID)
	}

	stateDir := fmt.Sprintf("/tmp/gssh/%s", sessionID)
	// 用 base64 编码用户命令，避免引号/特殊字符冲突
	cmdB64 := base64.StdEncoding.EncodeToString([]byte(cmd))

	// 脚本：解码命令 → source 状态 → eval 执行（当前 shell，cd 生效）→ 保存新状态
	// 用 eval 在当前 shell 执行，确保 cd 等状态变更生效
	script := fmt.Sprintf(`bash --login -c '
STATE_DIR=%s
STATE_FILE=%s/state.sh
mkdir -p "$STATE_DIR"
[ -f "$STATE_FILE" ] && source "$STATE_FILE" 2>/dev/null
eval "$(echo "%s" | base64 -d)"
__EXIT=$?
pwd > "$STATE_DIR/pwd"
{
  echo "cd \"$(pwd)\""
  [ -n "$CONDA_DEFAULT_ENV" ] && echo "conda activate $CONDA_DEFAULT_ENV"
  [ -n "$VIRTUAL_ENV" ] && echo "source $VIRTUAL_ENV/bin/activate"
} > "$STATE_FILE"
exit $__EXIT
'`, stateDir, stateDir, cmdB64)

	result, err := c.remoteExec(sess.Server, script)
	if err != nil {
		return nil, err
	}

	// 更新本地记录的工作目录
	if pwdResult, err := c.remoteExec(sess.Server, fmt.Sprintf("cat %s/pwd 2>/dev/null", stateDir)); err == nil {
		sess.WorkDir = strings.TrimSpace(pwdResult.Stdout)
		c.store.SaveSession(sess)
	}

	return result, nil
}

// Run 启动长任务
func (c *DirectClient) Run(sessionID, cmd string) (*Task, error) {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", sessionID)
	}

	taskID := generateID()
	stateDir := fmt.Sprintf("/tmp/gssh/%s", sessionID)
	logFile := fmt.Sprintf("%s/%s.log", stateDir, taskID)
	exitFile := fmt.Sprintf("%s/%s.exit", stateDir, taskID)
	cmdFile := fmt.Sprintf("%s/%s_cmd.sh", stateDir, taskID)

	// 用 base64 编码命令，避免 heredoc 冲突
	cmdB64 := base64.StdEncoding.EncodeToString([]byte(cmd))

	// 解码命令到文件 → source 状态 → nohup 后台用 login bash 执行（确保 PATH 完整）
	// 使用 setsid 创建新进程组，便于后续 kill 整个进程树
	script := fmt.Sprintf(`mkdir -p %s
echo '%s' | base64 -d > %s
source %s/state.sh 2>/dev/null
setsid bash --login -c 'source %s/state.sh 2>/dev/null; bash %s; echo $? > %s' > %s 2>&1 &
echo $!
`, stateDir, cmdB64, cmdFile, stateDir, stateDir, cmdFile, exitFile, logFile)

	result, err := c.remoteExec(sess.Server, script)
	if err != nil {
		return nil, err
	}

	pid, _ := strconv.Atoi(strings.TrimSpace(result.Stdout))

	task := &Task{
		ID:        taskID,
		SessionID: sessionID,
		Server:    sess.Server,
		Command:   cmd,
		PID:       pid,
		LogFile:   logFile,
		ExitFile:  exitFile,
		CreatedAt: time.Now().Unix(),
		Status:    "running",
	}
	c.store.SaveTask(task)
	return task, nil
}

// TaskLs 列出任务
func (c *DirectClient) TaskLs() ([]*Task, error) {
	tasks := c.store.ListTasks()
	// 检查每个运行中任务的状态
	for _, task := range tasks {
		if task.Status == "running" {
			// 优先从 session 获取 server，session 删除后用 task.Server
			serverName := task.Server
			if sess, ok := c.store.GetSession(task.SessionID); ok {
				serverName = sess.Server
			}
			if serverName == "" {
				continue
			}
			result, err := c.remoteExec(serverName, fmt.Sprintf(`
if ps -p %d > /dev/null 2>&1; then
    echo "running"
else
    echo "done"
    [ -f %s ] && cat %s || echo "-1"
fi
`, task.PID, task.ExitFile, task.ExitFile))
			if err == nil {
				lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
				if len(lines) > 0 {
					if strings.TrimSpace(lines[0]) == "running" {
						task.Status = "running"
					} else {
						task.Status = "done"
						if len(lines) > 1 {
							task.ExitCode, _ = strconv.Atoi(strings.TrimSpace(lines[1]))
						}
					}
					c.store.SaveTask(task)
				}
			}
		}
	}
	return c.store.ListTasks(), nil
}

// TaskStop 停止任务（杀整个进程组，包括子进程如 python）
func (c *DirectClient) TaskStop(id string) error {
	task, ok := c.store.GetTask(id)
	if !ok {
		return fmt.Errorf("任务不存在")
	}
	// 优先从 session 获取 server，session 删除后用 task.Server
	serverName := task.Server
	sess, ok := c.store.GetSession(task.SessionID)
	if ok {
		serverName = sess.Server
	}
	if serverName == "" {
		return fmt.Errorf("无法确定服务器")
	}

	// setsid 启动的进程，PID == PGID，用 kill -- -PID 杀整个进程组
	c.remoteExec(serverName, fmt.Sprintf(
		"kill -- -%d 2>/dev/null; kill %d 2>/dev/null; sleep 2; kill -9 -- -%d 2>/dev/null; kill -9 %d 2>/dev/null; echo killed",
		task.PID, task.PID, task.PID, task.PID))

	task.Status = "stopped"
	c.store.SaveTask(task)
	return nil
}

// LogsTail 读取日志末尾
func (c *DirectClient) LogsTail(sessionID, taskID string, tail int) (string, error) {
	serverName, logFile := c.resolveLogTarget(sessionID, taskID)
	if serverName == "" {
		return "", fmt.Errorf("无法确定日志目标")
	}

	result, err := c.remoteExec(serverName, fmt.Sprintf("tail -n %d %s 2>/dev/null || echo '(日志文件不存在或为空)'", tail, logFile))
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// LogsFollow 实时跟随日志（直连模式，输出到 os.Stdout）
func (c *DirectClient) LogsFollow(sessionID, taskID string, tail int) error {
	return c.LogsFollowTo(sessionID, taskID, tail, os.Stdout)
}

// LogsFollowMax 实时跟随日志，maxLines > 0 时收到 N 行后自动退出
func (c *DirectClient) LogsFollowMax(sessionID, taskID string, tail, maxLines int) error {
	if maxLines <= 0 {
		return c.LogsFollowTo(sessionID, taskID, tail, os.Stdout)
	}
	// 使用行限制 writer
	w := &maxLinesWriter{w: os.Stdout, max: maxLines}
	return c.LogsFollowTo(sessionID, taskID, tail, w)
}

// maxLinesWriter 写入 max 行后停止
type maxLinesWriter struct {
	w       io.Writer
	max     int
	count   int
	done    bool
}

func (m *maxLinesWriter) Write(p []byte) (int, error) {
	if m.done {
		return 0, io.EOF
	}
	// 统计换行符
	written := 0
	for _, b := range p {
		if b == '\n' {
			m.count++
			if m.count >= m.max {
				// 写到这一行结束就停止
				m.w.Write(p[:written+1])
				m.done = true
				return written + 1, io.EOF
			}
		}
		written++
	}
	return m.w.Write(p)
}

// LogsFollowTo 实时跟随日志，输出到指定 writer（daemon 模式传入 ResponseWriter）
func (c *DirectClient) LogsFollowTo(sessionID, taskID string, tail int, w io.Writer) error {
	serverName, logFile := c.resolveLogTarget(sessionID, taskID)
	if serverName == "" {
		return fmt.Errorf("无法确定日志目标")
	}

	client, err := c.connect(serverName)
	if err != nil {
		return err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	stdout, err := session.StdoutPipe()
	if err != nil {
		return err
	}

	cmd := fmt.Sprintf("tail -f -n %d %s 2>/dev/null", tail, logFile)
	if err := session.Start(cmd); err != nil {
		return err
	}

	_, err = io.Copy(w, stdout)
	session.Close()
	return err
}

// ExecStreamToWriter 流式执行命令，实时输出到指定 writer（供 daemon 调用）
func (c *DirectClient) ExecStreamToWriter(sessionID, cmd string, w io.Writer) (*ExecResult, error) {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", sessionID)
	}

	stateDir := fmt.Sprintf("/tmp/gssh/%s", sessionID)
	cmdB64 := base64.StdEncoding.EncodeToString([]byte(cmd))

	script := fmt.Sprintf(`bash --login -c '
STATE_DIR=%s
STATE_FILE=%s/state.sh
mkdir -p "$STATE_DIR"
[ -f "$STATE_FILE" ] && source "$STATE_FILE" 2>/dev/null
eval "$(echo "%s" | base64 -d)"
__EXIT=$?
pwd > "$STATE_DIR/pwd"
{
  echo "cd \"$(pwd)\""
  [ -n "$CONDA_DEFAULT_ENV" ] && echo "conda activate $CONDA_DEFAULT_ENV"
  [ -n "$VIRTUAL_ENV" ] && echo "source $VIRTUAL_ENV/bin/activate"
} > "$STATE_FILE"
exit $__EXIT
'`, stateDir, stateDir, cmdB64)

	client, err := c.connect(sess.Server)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := session.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := session.Start(script); err != nil {
		return nil, err
	}

	// 两个 goroutine 实时转发 stdout 和 stderr
	// stderr 也写到同一个 writer（用前缀区分）
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(w, stdoutPipe)
		done <- struct{}{}
	}()
	go func() {
		io.Copy(w, stderrPipe)
		done <- struct{}{}
	}()

	err = session.Wait()
	<-done
	<-done

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*ssh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return nil, err
		}
	}

	// 更新工作目录
	if pwdResult, err := c.remoteExec(sess.Server, fmt.Sprintf("cat %s/pwd 2>/dev/null", stateDir)); err == nil {
		sess.WorkDir = strings.TrimSpace(pwdResult.Stdout)
		c.store.SaveSession(sess)
	}

	return &ExecResult{ExitCode: exitCode}, nil
}

// ExecStream 流式执行命令，实时输出到 os.Stdout（匹配 Backend 接口）
func (c *DirectClient) ExecStream(sessionID, cmd string) error {
	_, err := c.ExecStreamToWriter(sessionID, cmd, os.Stdout)
	return err
}

// resolveLogTarget 根据传入的 ID 解析出 server 和 logFile
func (c *DirectClient) resolveLogTarget(sessionID, taskID string) (string, string) {
	if taskID != "" {
		task, ok := c.store.GetTask(taskID)
		if !ok {
			return "", ""
		}
		// 优先从 session 获取 server
		sess, ok := c.store.GetSession(task.SessionID)
		if ok {
			return sess.Server, task.LogFile
		}
		// session 已删除，用 task.Server 回退
		if task.Server != "" {
			return task.Server, task.LogFile
		}
		return "", ""
	}
	if sessionID != "" {
		sess, ok := c.store.GetSession(sessionID)
		if !ok {
			return "", ""
		}
		return sess.Server, fmt.Sprintf("/tmp/gssh/%s/*.log", sessionID)
	}
	return "", ""
}

// Upload 上传文件（带进度）
func (c *DirectClient) Upload(sessionID, localPath, remotePath string) error {
	return c.UploadWithProgress(sessionID, localPath, remotePath)
}

// Download 下载文件（带进度）
func (c *DirectClient) Download(sessionID, remotePath, localPath string) error {
	return c.DownloadWithProgress(sessionID, remotePath, localPath)
}

// Health 健康检查（直连模式总是返回 nil）
func (c *DirectClient) Health() error {
	return nil
}

// UploadFromReader 从 reader 上传到远程
func (c *DirectClient) UploadFromReader(sessionID string, reader io.Reader, remotePath string) error {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return fmt.Errorf("会话不存在")
	}

	client, err := c.connect(sess.Server)
	if err != nil {
		return err
	}
	defer client.Close()

	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return err
	}
	defer sftpClient.Close()

	if idx := strings.LastIndex(remotePath, "/"); idx > 0 {
		sftpClient.MkdirAll(remotePath[:idx])
	}

	remoteFile, err := sftpClient.Create(remotePath)
	if err != nil {
		return err
	}
	defer remoteFile.Close()

	_, err = io.Copy(remoteFile, reader)
	return err
}

// DownloadToWriter 下载远程文件到 writer
func (c *DirectClient) DownloadToWriter(sessionID, remotePath string, writer io.Writer) error {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return fmt.Errorf("会话不存在")
	}

	client, err := c.connect(sess.Server)
	if err != nil {
		return err
	}
	defer client.Close()

	sftpClient, err := sftp.NewClient(client)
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
