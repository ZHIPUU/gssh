package internal

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

// Daemon HTTP 守护进程
type Daemon struct {
	store  *Store
	direct *DirectClient
	server *http.Server
	port   int
}

func NewDaemon(store *Store) *Daemon {
	return &Daemon{
		store:  store,
		direct: NewDirectClient(store),
	}
}

// Start 启动 daemon，自动选择可用端口
func (d *Daemon) Start(preferredPort int) error {
	mux := http.NewServeMux()
	d.registerRoutes(mux)

	bindAddr := os.Getenv("GSSH_BIND")
	if bindAddr == "" {
		bindAddr = "127.0.0.1"
	}

	port := preferredPort
	for port < preferredPort+100 {
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", bindAddr, port))
		if err == nil {
			d.port = port
			d.store.SaveDaemonPort(port)
			log.Printf("gssh daemon 监听 %s:%d", bindAddr, port)

			d.server = &http.Server{Handler: mux}
			go func() {
				if err := d.server.Serve(ln); err != nil && err != http.ErrServerClosed {
					log.Printf("daemon 错误: %v", err)
				}
			}()
			return nil
		}
		port++
	}
	return fmt.Errorf("无法找到可用端口 (尝试 %d-%d)", preferredPort, preferredPort+99)
}

func (d *Daemon) Stop() {
	if d.server != nil {
		d.server.Close()
	}
}

func (d *Daemon) Port() int {
	return d.port
}

func (d *Daemon) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/health", d.handleHealth)

	mux.HandleFunc("/api/auth/add", d.handleAuthAdd)
	mux.HandleFunc("/api/auth/ls", d.handleAuthLs)
	mux.HandleFunc("/api/auth/rm", d.handleAuthRm)

	mux.HandleFunc("/api/session/create", d.handleSessionCreate)
	mux.HandleFunc("/api/session/ls", d.handleSessionLs)
	mux.HandleFunc("/api/session/inspect", d.handleSessionInspect)
	mux.HandleFunc("/api/session/stop", d.handleSessionStop)

	mux.HandleFunc("/api/exec", d.handleExec)
	mux.HandleFunc("/api/exec/stream", d.handleExecStream)
	mux.HandleFunc("/api/run", d.handleRun)

	mux.HandleFunc("/api/task/ls", d.handleTaskLs)
	mux.HandleFunc("/api/task/stop", d.handleTaskStop)

	mux.HandleFunc("/api/logs", d.handleLogs)

	mux.HandleFunc("/api/cp/upload", d.handleUpload)
	mux.HandleFunc("/api/cp/download", d.handleDownload)
}

// ========== Handlers ==========

func (d *Daemon) handleHealth(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, 200, APIResponse{Success: true, Data: map[string]interface{}{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	}})
}

func (d *Daemon) handleAuthAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var cred Credential
	if err := json.NewDecoder(r.Body).Decode(&cred); err != nil {
		jsonError(w, 400, "请求体解析失败: "+err.Error())
		return
	}
	if cred.Name == "" || cred.Host == "" || cred.Username == "" {
		jsonError(w, 400, "name, host, username 必填")
		return
	}
	if cred.Port == 0 {
		cred.Port = 22
	}
	if err := d.direct.AuthAdd(cred); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: map[string]string{
		"name": cred.Name, "host": cred.Host,
	}})
}

func (d *Daemon) handleAuthLs(w http.ResponseWriter, r *http.Request) {
	creds, err := d.direct.AuthLs()
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: creds})
}

func (d *Daemon) handleAuthRm(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if req.Name == "" {
		jsonError(w, 400, "name 必填")
		return
	}
	if err := d.direct.AuthRm(req.Name); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true})
}

func (d *Daemon) handleSessionCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req CreateSessionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, 400, "请求体解析失败")
		return
	}
	if req.Server == "" {
		jsonError(w, 400, "server 必填")
		return
	}
	sess, err := d.direct.SessionCreate(req.Server, req.Name)
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: sess})
}

func (d *Daemon) handleSessionLs(w http.ResponseWriter, r *http.Request) {
	sessions, err := d.direct.SessionLs()
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: sessions})
}

func (d *Daemon) handleSessionInspect(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		jsonError(w, 400, "id 必填")
		return
	}
	info, err := d.direct.SessionInspect(id)
	if err != nil {
		jsonError(w, 404, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: info})
}

func (d *Daemon) handleSessionStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := d.direct.SessionStop(req.ID); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true})
}

func (d *Daemon) handleExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Cmd       string `json:"cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, 400, "请求体解析失败")
		return
	}
	result, err := d.direct.Exec(req.SessionID, req.Cmd)
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: result})
}

// handleExecStream 流式执行命令，实时输出 stdout/stderr
func (d *Daemon) handleExecStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Cmd       string `json:"cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, 400, "请求体解析失败")
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(200)
	fw := &flushWriter{w: w}
	ctx := r.Context()

	resultCh := make(chan *ExecResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, err := d.direct.ExecStreamToWriter(req.SessionID, req.Cmd, fw)
		if err != nil {
			errCh <- err
			return
		}
		resultCh <- result
	}()

	select {
	case <-ctx.Done():
		// 客户端断开
	case result := <-resultCh:
		// 命令完成，输出退出码标记
		fmt.Fprintf(fw, "\n[gssh_exit:%d]\n", result.ExitCode)
	case err := <-errCh:
		fmt.Fprintf(fw, "\n[gssh_error:%s]\n", err.Error())
	}
}

func (d *Daemon) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Cmd       string `json:"cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, 400, "请求体解析失败")
		return
	}
	task, err := d.direct.Run(req.SessionID, req.Cmd)
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: task})
}

func (d *Daemon) handleTaskLs(w http.ResponseWriter, r *http.Request) {
	tasks, err := d.direct.TaskLs()
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: tasks})
}

func (d *Daemon) handleTaskStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := d.direct.TaskStop(req.ID); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true})
}

func (d *Daemon) handleLogs(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	taskID := r.URL.Query().Get("task")
	tailStr := r.URL.Query().Get("tail")
	follow := r.URL.Query().Get("follow") == "true"

	tail := 100
	if tailStr != "" {
		if n, err := strconv.Atoi(tailStr); err == nil {
			tail = n
		}
	}

	if follow {
		// 流式输出：SSH tail -f → HTTP chunked + Flush
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(200)
		fw := &flushWriter{w: w}
		ctx := r.Context()
		done := make(chan error, 1)
		go func() {
			done <- d.direct.LogsFollowTo(sessionID, taskID, tail, fw)
		}()
		select {
		case <-ctx.Done():
			// 客户端断开（Ctrl+C）
		case <-done:
			// tail -f 结束或出错
		}
	} else {
		output, err := d.direct.LogsTail(sessionID, taskID, tail)
		if err != nil {
			jsonError(w, 500, err.Error())
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(output))
	}
}

// flushWriter 包装 http.ResponseWriter，每次 Write 后自动 Flush
type flushWriter struct {
	w http.ResponseWriter
}

func (fw *flushWriter) Write(p []byte) (int, error) {
	n, err := fw.w.Write(p)
	if flusher, ok := fw.w.(http.Flusher); ok {
		flusher.Flush()
	}
	return n, err
}

func (d *Daemon) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jsonError(w, 405, "仅支持 POST")
		return
	}
	sessionID := r.FormValue("session")
	remotePath := r.FormValue("remote_path")
	if sessionID == "" || remotePath == "" {
		jsonError(w, 400, "session 和 remote_path 必填")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		jsonError(w, 400, "缺少文件: "+err.Error())
		return
	}
	defer file.Close()

	// 用 DirectClient 的流式上传
	if err := d.direct.UploadFromReader(sessionID, file, remotePath); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	jsonResponse(w, 200, APIResponse{Success: true, Data: map[string]string{
		"remote_path": remotePath,
	}})
}

func (d *Daemon) handleDownload(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	remotePath := r.URL.Query().Get("remote_path")
	if sessionID == "" || remotePath == "" {
		jsonError(w, 400, "session 和 remote_path 必填")
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", pathBase(remotePath)))

	if err := d.direct.DownloadToWriter(sessionID, remotePath, w); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
}

// ========== 辅助 ==========

func jsonResponse(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	jsonResponse(w, code, APIResponse{Success: false, Error: msg})
}
