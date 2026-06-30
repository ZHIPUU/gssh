package internal

import (
	"bytes"
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client CLI → daemon 的 HTTP 客户端
type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(port int) *Client {
	return &Client{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		http: &http.Client{
			Timeout: 0, // 不超时（支持流式日志）
		},
	}
}

// 从 store 读取端口创建 client
func NewClientFromStore(store *Store) (*Client, error) {
	port, err := store.GetDaemonPort()
	if err != nil {
		return nil, fmt.Errorf("daemon 未启动，请先运行 'gssh daemon start'")
	}
	return NewClient(port), nil
}

// 检查 daemon 是否在线
func (c *Client) Health() error {
	resp, err := c.http.Get(c.baseURL + "/api/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("daemon 返回 %d", resp.StatusCode)
	}
	return nil
}

// Auth: 添加服务器
func (c *Client) AuthAdd(cred Credential) error {
	body, _ := json.Marshal(cred)
	resp, err := c.http.Post(c.baseURL+"/api/auth/add", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseResponse(resp)
}

// Auth: 列出服务器
func (c *Client) AuthLs() ([]Credential, error) {
	resp, err := c.http.Get(c.baseURL + "/api/auth/ls")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var creds []Credential
	json.Unmarshal(data, &creds)
	return creds, nil
}

// Auth: 删除服务器
func (c *Client) AuthRm(name string) error {
	body, _ := json.Marshal(map[string]string{"name": name})
	resp, err := c.http.Post(c.baseURL+"/api/auth/rm", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseResponse(resp)
}

// Session: 创建
func (c *Client) SessionCreate(server, name string) (*Session, error) {
	body, _ := json.Marshal(CreateSessionReq{Server: server, Name: name})
	resp, err := c.http.Post(c.baseURL+"/api/session/create", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var sess Session
	json.Unmarshal(data, &sess)
	return &sess, nil
}

// Session: 列表
func (c *Client) SessionLs() ([]*Session, error) {
	resp, err := c.http.Get(c.baseURL + "/api/session/ls")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var sessions []*Session
	json.Unmarshal(data, &sessions)
	return sessions, nil
}

// Session: 详情
func (c *Client) SessionInspect(id string) (map[string]interface{}, error) {
	resp, err := c.http.Get(c.baseURL + "/api/session/inspect?id=" + id)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var info map[string]interface{}
	json.Unmarshal(data, &info)
	return info, nil
}

// Session: 停止
func (c *Client) SessionStop(id string) error {
	body, _ := json.Marshal(map[string]string{"id": id})
	resp, err := c.http.Post(c.baseURL+"/api/session/stop", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseResponse(resp)
}

// Exec: 执行命令
func (c *Client) Exec(sessionID, cmd string) (*ExecResult, error) {
	body, _ := json.Marshal(map[string]string{"session_id": sessionID, "cmd": cmd})
	resp, err := c.http.Post(c.baseURL+"/api/exec", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var result ExecResult
	json.Unmarshal(data, &result)
	return &result, nil
}

// Run: 启动长任务
func (c *Client) Run(sessionID, cmd string) (*Task, error) {
	body, _ := json.Marshal(map[string]string{"session_id": sessionID, "cmd": cmd})
	resp, err := c.http.Post(c.baseURL+"/api/run", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var task Task
	json.Unmarshal(data, &task)
	return &task, nil
}

// Task: 列表
func (c *Client) TaskLs() ([]*Task, error) {
	resp, err := c.http.Get(c.baseURL + "/api/task/ls")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if !apiResp.Success {
		return nil, fmt.Errorf(apiResp.Error)
	}

	data, _ := json.Marshal(apiResp.Data)
	var tasks []*Task
	json.Unmarshal(data, &tasks)
	return tasks, nil
}

// Task: 停止
func (c *Client) TaskStop(id string) error {
	body, _ := json.Marshal(map[string]string{"id": id})
	resp, err := c.http.Post(c.baseURL+"/api/task/stop", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseResponse(resp)
}

// Logs: 读取日志（静态）
func (c *Client) LogsTail(sessionID, taskID string, tail int) (string, error) {
	url := fmt.Sprintf("%s/api/logs?tail=%d", c.baseURL, tail)
	if sessionID != "" {
		url += "&session=" + sessionID
	}
	if taskID != "" {
		url += "&task=" + taskID
	}

	resp, err := c.http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	return string(body), nil
}

// Logs: 实时跟随
func (c *Client) LogsFollow(sessionID, taskID string, tail int) error {
	return c.LogsFollowMax(sessionID, taskID, tail, 0)
}

// LogsFollowMax 实时跟随日志，maxLines > 0 时收到 N 行后自动退出
func (c *Client) LogsFollowMax(sessionID, taskID string, tail, maxLines int) error {
	url := fmt.Sprintf("%s/api/logs?tail=%d&follow=true", c.baseURL, tail)
	if sessionID != "" {
		url += "&session=" + sessionID
	}
	if taskID != "" {
		url += "&task=" + taskID
	}

	resp, err := c.http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if maxLines > 0 {
		// 逐行读取，达到 maxLines 后退出
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
		count := 0
		for scanner.Scan() {
			line := scanner.Text() + "\n"
			os.Stdout.Write([]byte(line))
			count++
			if count >= maxLines {
				return nil
			}
		}
		return scanner.Err()
	}

	// 不限制行数，流式输出
	_, err = io.Copy(os.Stdout, resp.Body)
	return err
}

// ExecStream 流式执行命令，实时输出到 stdout
func (c *Client) ExecStream(sessionID, cmd string) error {
	body, _ := json.Marshal(map[string]string{"session_id": sessionID, "cmd": cmd})
	resp, err := c.http.Post(c.baseURL+"/api/exec/stream", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	_, err = io.Copy(os.Stdout, resp.Body)
	return err
}

// Upload: 上传文件
func (c *Client) Upload(sessionID, localPath, remotePath string) error {
	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer file.Close()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	_ = writer.WriteField("session", sessionID)
	_ = writer.WriteField("remote_path", remotePath)

	part, err := writer.CreateFormFile("file", pathBase(localPath))
	if err != nil {
		return err
	}
	io.Copy(part, file)
	writer.Close()

	resp, err := c.http.Post(c.baseURL+"/api/cp/upload", writer.FormDataContentType(), body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseResponse(resp)
}

// Download: 下载文件
func (c *Client) Download(sessionID, remotePath, localPath string) error {
	url := fmt.Sprintf("%s/api/cp/download?session=%s&remote_path=%s", c.baseURL, sessionID, remotePath)

	resp, err := c.http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(localPath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}

// UploadRecursive 递归上传（daemon 模式：逐文件上传 + 进度）
func (c *Client) UploadRecursive(sessionID, localPath, remotePath string) error {
	// 检查本地路径
	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		// 单文件直接上传
		return c.Upload(sessionID, localPath, remotePath)
	}

	// 遍历文件夹，逐文件上传
	fmt.Fprintf(os.Stderr, "递归上传文件夹: %s\n", localPath)
	var fileCount int
	baseDir := filepath.Dir(localPath)

	err = filepath.Walk(localPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		// 计算远程路径
		relPath, _ := filepath.Rel(baseDir, path)
		relPath = filepath.ToSlash(relPath)
		remoteFile := remotePath
		if !strings.HasSuffix(remoteFile, "/") {
			remoteFile += "/"
		}
		remoteFile += relPath

		fileCount++
		fmt.Fprintf(os.Stderr, "  [%d] 上传 %s → %s\n", fileCount, filepath.Base(path), remoteFile)
		return c.Upload(sessionID, path, remoteFile)
	})

	if err == nil {
		fmt.Fprintf(os.Stderr, "✓ 递归上传完成: %d 个文件\n", fileCount)
	}
	return err
}

// DownloadRecursive 递归下载（daemon 模式：通过 exec 列出文件，逐个下载）
func (c *Client) DownloadRecursive(sessionID, remotePath, localPath string) error {
	// 先检查远程路径是文件还是目录
	result, err := c.Exec(sessionID, fmt.Sprintf("if [ -d %s ]; then echo DIR; elif [ -f %s ]; then echo FILE; else echo NOTFOUND; fi", remotePath, remotePath))
	if err != nil {
		return err
	}
	remoteType := strings.TrimSpace(result.Stdout)

	if remoteType == "FILE" {
		return c.Download(sessionID, remotePath, localPath)
	}
	if remoteType != "DIR" {
		return fmt.Errorf("远程路径不存在: %s", remotePath)
	}

	fmt.Fprintf(os.Stderr, "递归下载文件夹: %s\n", remotePath)

	// 用 find 列出所有文件
	result, err = c.Exec(sessionID, fmt.Sprintf("find %s -type f", remotePath))
	if err != nil {
		return err
	}

	files := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	os.MkdirAll(localPath, 0755)

	var fileCount int
	for _, remoteFile := range files {
		remoteFile = strings.TrimSpace(remoteFile)
		if remoteFile == "" {
			continue
		}

		// 计算本地路径
		relPath := strings.TrimPrefix(remoteFile, remotePath)
		relPath = strings.TrimPrefix(relPath, "/")
		localFile := filepath.Join(localPath, relPath)

		// 确保本地目录存在
		os.MkdirAll(filepath.Dir(localFile), 0755)

		fileCount++
		fmt.Fprintf(os.Stderr, "  [%d] 下载 %s\n", fileCount, filepath.Base(remoteFile))
		if err := c.Download(sessionID, remoteFile, localFile); err != nil {
			fmt.Fprintf(os.Stderr, "    失败: %v\n", err)
		}
	}

	fmt.Fprintf(os.Stderr, "✓ 递归下载完成: %d 个文件\n", fileCount)
	return nil
}


// parseResponse 解析标准 API 响应
func parseResponse(resp *http.Response) error {
	var apiResp APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	if !apiResp.Success {
		return fmt.Errorf(apiResp.Error)
	}
	return nil
}

func pathBase(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}

// 等待 daemon 就绪
func WaitForDaemon(port int, timeout time.Duration) error {
	client := NewClient(port)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := client.Health(); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("等待 daemon 超时")
}
