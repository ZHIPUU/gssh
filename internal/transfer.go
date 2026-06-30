package internal

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// progressReader 包装 io.Reader，读取时显示进度
type progressReader struct {
	reader    io.Reader
	total     int64
	read      int64
	lastPrint int64
	label     string
	quiet     bool
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)
	atomic.AddInt64(&pr.read, int64(n))
	if !pr.quiet {
		// 每 1% 或每 1MB 打印一次
		percent := pr.read * 100 / pr.total
		if pr.total > 0 && (percent >= pr.lastPrint+1 || pr.read-pr.lastPrint*pr.total/100 > 1024*1024) {
			pr.lastPrint = percent
			fmt.Fprintf(os.Stderr, "\r  %s: %d%% (%s / %s)",
				pr.label, percent, humanSize(pr.read), humanSize(pr.total))
		}
	}
	return n, err
}

// progressWriter 包装 io.Writer，写入时显示进度
type progressWriter struct {
	writer    io.Writer
	total     int64
	written   int64
	lastPrint int64
	label     string
	quiet     bool
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n, err := pw.writer.Write(p)
	atomic.AddInt64(&pw.written, int64(n))
	if !pw.quiet {
		percent := pw.written * 100 / pw.total
		if pw.total > 0 && (percent >= pw.lastPrint+1 || pw.written-pw.lastPrint*pw.total/100 > 1024*1024) {
			pw.lastPrint = percent
			fmt.Fprintf(os.Stderr, "\r  %s: %d%% (%s / %s)",
				pw.label, percent, humanSize(pw.written), humanSize(pw.total))
		}
	}
	return n, err
}

func humanSize(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%dB", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1fKB", float64(b)/1024)
	}
	if b < 1024*1024*1024 {
		return fmt.Sprintf("%.1fMB", float64(b)/(1024*1024))
	}
	return fmt.Sprintf("%.2fGB", float64(b)/(1024*1024*1024))
}

// getQuiet 从环境变量获取静默标志
func getQuiet() bool {
	return os.Getenv("GSSH_CP_QUIET") == "1"
}

// UploadWithProgress 上传单文件（带进度）
func (c *DirectClient) UploadWithProgress(sessionID, localPath, remotePath string) error {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return fmt.Errorf("会话不存在")
	}

	// 获取文件大小
	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	totalSize := info.Size()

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

	// 确保远程目录存在
	if idx := strings.LastIndex(remotePath, "/"); idx > 0 {
		sftpClient.MkdirAll(remotePath[:idx])
	}

	localFile, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer localFile.Close()

	remoteFile, err := sftpClient.Create(remotePath)
	if err != nil {
		return err
	}
	defer remoteFile.Close()

	quiet := getQuiet()
	pr := &progressReader{reader: localFile, total: totalSize, label: filepath.Base(localPath), quiet: quiet}
	_, err = io.Copy(remoteFile, pr)
	if !quiet {
		fmt.Fprintf(os.Stderr, "\r  %s: 100%% (%s) ✓\n", filepath.Base(localPath), humanSize(totalSize))
	}
	return err
}

// DownloadWithProgress 下载单文件（带进度）
func (c *DirectClient) DownloadWithProgress(sessionID, remotePath, localPath string) error {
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

	info, err := remoteFile.Stat()
	if err != nil {
		return err
	}
	totalSize := info.Size()

	// 确保本地目录存在
	if idx := strings.LastIndex(localPath, "/"); idx > 0 {
		os.MkdirAll(localPath[:idx], 0755)
	}
	if idx := strings.LastIndex(localPath, "\\"); idx > 0 {
		os.MkdirAll(localPath[:idx], 0755)
	}

	localFile, err := os.Create(localPath)
	if err != nil {
		return err
	}
	defer localFile.Close()

	quiet := getQuiet()
	pw := &progressWriter{writer: localFile, total: totalSize, label: filepath.Base(localPath), quiet: quiet}
	_, err = io.Copy(pw, remoteFile)
	if !quiet {
		fmt.Fprintf(os.Stderr, "\r  %s: 100%% (%s) ✓\n", filepath.Base(localPath), humanSize(totalSize))
	}
	return err
}

// UploadRecursive 递归上传文件夹（带进度）
func (c *DirectClient) UploadRecursive(sessionID, localPath, remotePath string) error {
	sess, ok := c.store.GetSession(sessionID)
	if !ok {
		return fmt.Errorf("会话不存在")
	}

	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}

	// 如果是单文件，走单文件上传
	if !info.IsDir() {
		return c.UploadWithProgress(sessionID, localPath, remotePath)
	}

	quiet := getQuiet()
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

	// 计算总文件数和总大小
	var totalFiles int
	var totalSize int64
	localBase := filepath.Dir(localPath)
	localName := filepath.Base(localPath)

	filepath.Walk(localPath, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			totalFiles++
			totalSize += info.Size()
		}
		return nil
	})

	if !quiet {
		fmt.Fprintf(os.Stderr, "递归上传: %d 个文件, 总计 %s\n", totalFiles, humanSize(totalSize))
	}

	// 远程目标目录
	remoteDir := remotePath
	if !strings.HasSuffix(remoteDir, "/") {
		remoteDir += "/"
	}
	remoteDir += localName
	sftpClient.MkdirAll(remoteDir)

	var uploadedFiles int
	var uploadedSize int64

	err = filepath.Walk(localPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// 计算相对路径
		relPath, _ := filepath.Rel(localBase, path)
		relPath = filepath.ToSlash(relPath) // Windows → Unix 路径

		if info.IsDir() {
			remoteSubDir := remotePath
			if !strings.HasSuffix(remoteSubDir, "/") {
				remoteSubDir += "/"
			}
			remoteSubDir += relPath
			return sftpClient.MkdirAll(remoteSubDir)
		}

		// 上传文件
		remoteFilePath := remotePath
		if !strings.HasSuffix(remoteFilePath, "/") {
			remoteFilePath += "/"
		}
		remoteFilePath += relPath

		// 确保父目录存在
		if idx := strings.LastIndex(remoteFilePath, "/"); idx > 0 {
			sftpClient.MkdirAll(remoteFilePath[:idx])
		}

		localFile, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("打开 %s 失败: %w", path, err)
		}
		defer localFile.Close()

		remoteFile, err := sftpClient.Create(remoteFilePath)
		if err != nil {
			return fmt.Errorf("创建远程 %s 失败: %w", remoteFilePath, err)
		}
		defer remoteFile.Close()

		_, err = io.Copy(remoteFile, localFile)
		if err == nil {
			uploadedFiles++
			uploadedSize += info.Size()
			if !quiet {
				percent := uploadedSize * 100 / totalSize
				fmt.Fprintf(os.Stderr, "\r  [%d/%d] %d%% (%s / %s) %s",
					uploadedFiles, totalFiles, percent,
					humanSize(uploadedSize), humanSize(totalSize),
					filepath.Base(path))
			}
		}
		return err
	})

	if !quiet && err == nil {
		fmt.Fprintf(os.Stderr, "\r  [%d/%d] 100%% (%s) ✓\n", uploadedFiles, totalFiles, humanSize(totalSize))
	}
	return err
}

// DownloadRecursive 递归下载文件夹（带进度）
func (c *DirectClient) DownloadRecursive(sessionID, remotePath, localPath string) error {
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

	// 检查远程路径是文件还是目录
	remoteInfo, err := sftpClient.Stat(remotePath)
	if err != nil {
		return fmt.Errorf("远程路径不存在: %w", err)
	}

	// 单文件
	if !remoteInfo.IsDir() {
		return c.DownloadWithProgress(sessionID, remotePath, localPath)
	}

	quiet := getQuiet()

	// 递归统计
	var totalFiles int
	var totalSize int64
	walker := sftpClient.Walk(remotePath)
	for walker.Step() {
		if !walker.Stat().IsDir() {
			totalFiles++
			totalSize += walker.Stat().Size()
		}
	}

	if !quiet {
		fmt.Fprintf(os.Stderr, "递归下载: %d 个文件, 总计 %s\n", totalFiles, humanSize(totalSize))
	}

	// 确保本地目录存在
	os.MkdirAll(localPath, 0755)

	var downloadedFiles int
	var downloadedSize int64

	walker = sftpClient.Walk(remotePath)
	for walker.Step() {
		if walker.Err() != nil {
			continue
		}
		path := walker.Path()
		info := walker.Stat()

		// 计算相对路径
		relPath := strings.TrimPrefix(path, remotePath)
		relPath = strings.TrimPrefix(relPath, "/")

		if info.IsDir() {
			localDir := filepath.Join(localPath, relPath)
			os.MkdirAll(localDir, 0755)
			continue
		}

		localFilePath := filepath.Join(localPath, relPath)
		// 确保父目录存在
		os.MkdirAll(filepath.Dir(localFilePath), 0755)

		remoteFile, err := sftpClient.Open(path)
		if err != nil {
			continue
		}
		localFile, err := os.Create(localFilePath)
		if err != nil {
			remoteFile.Close()
			continue
		}

		_, err = io.Copy(localFile, remoteFile)
		remoteFile.Close()
		localFile.Close()

		if err == nil {
			downloadedFiles++
			downloadedSize += info.Size()
			if !quiet {
				percent := downloadedSize * 100 / totalSize
				fmt.Fprintf(os.Stderr, "\r  [%d/%d] %d%% (%s / %s) %s",
					downloadedFiles, totalFiles, percent,
					humanSize(downloadedSize), humanSize(totalSize),
					filepath.Base(path))
			}
		}
	}

	if !quiet {
		fmt.Fprintf(os.Stderr, "\r  [%d/%d] 100%% (%s) ✓\n", downloadedFiles, totalFiles, humanSize(totalSize))
	}
	return nil
}

// 保留旧接口兼容
var _ = ssh.InsecureIgnoreHostKey
