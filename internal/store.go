package internal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Store 管理本地状态和加密凭据
type Store struct {
	mu       sync.Mutex
	dataDir  string
	state    *State
	masterKey []byte
}

// 获取默认数据目录 ~/.gssh
func DefaultDataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gssh")
}

func NewStore(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	s := &Store{
		dataDir: dataDir,
		state: &State{
			Credentials: make(map[string]Credential),
			Sessions:    make(map[string]*Session),
			Tasks:       make(map[string]*Task),
		},
	}

	// 加载或生成主密钥
	if err := s.loadOrCreateMasterKey(); err != nil {
		return nil, err
	}

	// 加载状态
	if err := s.loadState(); err != nil {
		return nil, err
	}

	return s, nil
}

// 加载或生成主密钥（用于加密凭据）
func (s *Store) loadOrCreateMasterKey() error {
	keyPath := filepath.Join(s.dataDir, "master.key")
	key, err := os.ReadFile(keyPath)
	if err == nil && len(key) == 32 {
		s.masterKey = key
		return nil
	}

	// 生成新密钥
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("生成主密钥失败: %w", err)
	}
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		return fmt.Errorf("写入主密钥失败: %w", err)
	}
	s.masterKey = key
	return nil
}

// 加载状态文件
func (s *Store) loadState() error {
	statePath := filepath.Join(s.dataDir, "state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 首次运行，无状态文件
		}
		return fmt.Errorf("读取状态文件失败: %w", err)
	}
	return json.Unmarshal(data, s.state)
}

// 保存状态文件
func (s *Store) saveState() error {
	statePath := filepath.Join(s.dataDir, "state.json")
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath, data, 0600)
}

// 加密凭据文件路径
func (s *Store) secretsPath() string {
	return filepath.Join(s.dataDir, "secrets.enc")
}

// AES-256-GCM 加密
func (s *Store) encrypt(plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// AES-256-GCM 解密
func (s *Store) decrypt(ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("密文太短")
	}
	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	return gcm.Open(nil, nonce, ciphertext, nil)
}

// 保存凭据（加密）
func (s *Store) SaveCredential(cred Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 读取现有凭据
	creds := s.loadCredentials()
	creds[cred.Name] = cred

	data, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	encrypted, err := s.encrypt(data)
	if err != nil {
		return err
	}
	// 在状态中记录 name（不含密码）
	s.state.Credentials[cred.Name] = Credential{Name: cred.Name, Host: cred.Host, Port: cred.Port, Username: cred.Username}
	if err := s.saveState(); err != nil {
		return err
	}
	return os.WriteFile(s.secretsPath(), encrypted, 0600)
}

// 获取凭据（解密）
func (s *Store) GetCredential(name string) (*Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	creds := s.loadCredentials()
	cred, ok := creds[name]
	if !ok {
		return nil, fmt.Errorf("服务器 '%s' 不存在", name)
	}
	return &cred, nil
}

// 列出凭据名（不含密码）
func (s *Store) ListCredentials() []Credential {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]Credential, 0, len(s.state.Credentials))
	for _, c := range s.state.Credentials {
		result = append(result, c)
	}
	return result
}

// 删除凭据
func (s *Store) DeleteCredential(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	creds := s.loadCredentials()
	delete(creds, name)
	delete(s.state.Credentials, name)

	data, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	encrypted, err := s.encrypt(data)
	if err != nil {
		return err
	}
	if err := s.saveState(); err != nil {
		return err
	}
	return os.WriteFile(s.secretsPath(), encrypted, 0600)
}

// 内部：从加密文件加载所有凭据
func (s *Store) loadCredentials() map[string]Credential {
	creds := make(map[string]Credential)
	data, err := os.ReadFile(s.secretsPath())
	if err != nil {
		return creds
	}
	decrypted, err := s.decrypt(data)
	if err != nil {
		return creds
	}
	json.Unmarshal(decrypted, &creds)
	return creds
}

// 会话管理
func (s *Store) SaveSession(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Sessions[sess.ID] = sess
	s.saveState()
}

func (s *Store) GetSession(id string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.state.Sessions[id]
	return sess, ok
}

func (s *Store) DeleteSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state.Sessions, id)
	s.saveState()
}

func (s *Store) ListSessions() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*Session, 0, len(s.state.Sessions))
	for _, sess := range s.state.Sessions {
		result = append(result, sess)
	}
	return result
}

// 任务管理
func (s *Store) SaveTask(task *Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Tasks[task.ID] = task
	s.saveState()
}

func (s *Store) GetTask(id string) (*Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.state.Tasks[id]
	return task, ok
}

func (s *Store) DeleteTask(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state.Tasks, id)
	s.saveState()
}

func (s *Store) ListTasks() []*Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*Task, 0, len(s.state.Tasks))
	for _, task := range s.state.Tasks {
		result = append(result, task)
	}
	return result
}

// 写入 daemon 端口
func (s *Store) SaveDaemonPort(port int) error {
	return os.WriteFile(filepath.Join(s.dataDir, "daemon.port"), []byte(fmt.Sprintf("%d", port)), 0600)
}

// 读取 daemon 端口
func (s *Store) GetDaemonPort() (int, error) {
	data, err := os.ReadFile(filepath.Join(s.dataDir, "daemon.port"))
	if err != nil {
		return 0, err
	}
	var port int
	fmt.Sscanf(string(data), "%d", &port)
	return port, nil
}
