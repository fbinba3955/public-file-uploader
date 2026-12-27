package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	accountsFile    = "/etc/public-file-uploader-accounts.json"
	sessionCookie   = "__Host-file-mount-session"
	sessionLifetime = 12 * time.Hour
	passwordRounds  = 600000
	guestPrefix     = "_guest"
)

// fileSpace 表示一个账号的本地目录及公网直链前缀。
type fileSpace struct {
	root string
	url  string
}

var (
	adminSpace = fileSpace{root: publicRoot, url: publicURL}
	guestSpace = fileSpace{root: "/srv/public-files-guest", url: publicURL + guestPrefix + "/"}
)

type accountName string

const (
	adminAccount accountName = "admin"
	guestAccount accountName = "guest"
)

type accountContextKey struct{}

// uploadSpace 确定新上传文件的归属。
func (name accountName) uploadSpace() fileSpace {
	if name == guestAccount {
		return guestSpace
	}
	return adminSpace
}

// fileLocation 只允许管理员用保留前缀访问 guest 的文件。
func (name accountName) fileLocation(path string) (fileSpace, string) {
	if name == adminAccount {
		if relative, ok := strings.CutPrefix(path, guestPrefix+"/"); ok {
			return guestSpace, relative
		}
	}
	return name.uploadSpace(), path
}

// requestAccount 从已经过认证的请求中读取账号。
func requestAccount(r *http.Request) accountName {
	return r.Context().Value(accountContextKey{}).(accountName)
}

type passwordRecord struct {
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

type mountSession struct {
	account accountName
	expires time.Time
}

type accountService struct {
	credentials map[accountName]passwordRecord
	pages       *template.Template

	// 会话令牌只保存在进程内，退出时立即失效。
	mu            sync.Mutex
	sessions      map[string]mountSession
	passwordSlots chan struct{}
}

// newAccountService 加载私有凭据和页面模板。
func newAccountService(webFiles fs.FS) (*accountService, error) {
	raw, err := os.ReadFile(accountsFile)
	if err != nil {
		return nil, err
	}
	var credentials map[accountName]passwordRecord
	if err := json.Unmarshal(raw, &credentials); err != nil {
		return nil, err
	}
	for _, name := range []accountName{adminAccount, guestAccount} {
		record := credentials[name]
		if len(record.Salt) != 16 || len(record.Hash) != sha256.Size {
			return nil, errors.New("挂载服务账号凭据无效")
		}
	}
	pages, err := template.ParseFS(webFiles, "login.html", "index.html", "browse.html")
	if err != nil {
		return nil, err
	}
	return &accountService{
		credentials:   credentials,
		pages:         pages,
		sessions:      make(map[string]mountSession),
		passwordSlots: make(chan struct{}, 2),
	}, nil
}

// verifyPassword 验证带盐摘要，限制并行验密的资源占用。
func (a *accountService) verifyPassword(ctx context.Context, name accountName, password string) bool {
	if len(password) == 0 || len(password) > 1024 {
		return false
	}
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	case <-ctx.Done():
		return false
	}

	record, exists := a.credentials[name]
	if !exists {
		record = a.credentials[adminAccount]
	}
	derived, err := pbkdf2.Key(sha256.New, password, record.Salt, passwordRounds, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(derived, record.Hash) == 1 && exists
}

// sessionAccount 验证浏览器会话，并清理已经过期的令牌。
func (a *accountService) sessionAccount(r *http.Request) accountName {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[cookie.Value]
	if !ok {
		return ""
	}
	if !time.Now().Before(session.expires) {
		delete(a.sessions, cookie.Value)
		return ""
	}
	return session.account
}

// mountNext 只允许登录后返回本服务的页面。
func mountNext(path string) string {
	switch path {
	case "/browse", "/browse.html":
		return "/browse"
	case "/browse?favorites=1":
		return path
	default:
		return "/"
	}
}

// serveLogin 渲染登录表单，已登录用户直接回到目标页面。
func (a *accountService) serveLogin(w http.ResponseWriter, r *http.Request) {
	next := mountNext(r.URL.Query().Get("next"))
	if a.sessionAccount(r) != "" {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	a.renderLogin(w, next, "", http.StatusOK)
}

// accountPage 使用已认证的账号渲染文件页面。
func (a *accountService) accountPage(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = a.pages.ExecuteTemplate(w, name, requestAccount(r))
	}
}

// renderLogin 返回带状态提示的独立登录页面。
func (a *accountService) renderLogin(w http.ResponseWriter, next, message string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = a.pages.ExecuteTemplate(w, "login.html", struct{ Next, Message string }{next, message})
}

// login 创建独立会话，并通过 HTTPS Cookie 返回令牌。
func (a *accountService) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		a.renderLogin(w, "/", "登录请求无效，请重试。", http.StatusBadRequest)
		return
	}
	next := mountNext(r.PostForm.Get("next"))
	name := accountName(r.PostForm.Get("username"))
	if !a.verifyPassword(r.Context(), name, r.PostForm.Get("password")) {
		a.renderLogin(w, next, "用户名或密码不正确。", http.StatusUnauthorized)
		return
	}

	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		http.Error(w, "暂时无法登录，请稍后重试。", http.StatusServiceUnavailable)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	now := time.Now()
	expiry := now.Add(sessionLifetime)
	a.mu.Lock()
	if old, err := r.Cookie(sessionCookie); err == nil {
		delete(a.sessions, old.Value)
	}
	for key, session := range a.sessions {
		if !now.Before(session.expires) {
			delete(a.sessions, key)
		}
	}
	if len(a.sessions) >= 512 {
		a.mu.Unlock()
		a.renderLogin(w, next, "当前登录会话过多，请稍后重试。", http.StatusServiceUnavailable)
		return
	}
	a.sessions[token] = mountSession{account: name, expires: expiry}
	a.mu.Unlock()

	setMountCookie(w, token, int(sessionLifetime.Seconds()))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// setMountCookie 保证登录和退出使用同一组 Cookie 属性。
func setMountCookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age,
	})
}

// logout 使当前会话立即失效，再返回登录页。
func (a *accountService) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	setMountCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// requireAccount 为网页使用会话，同时兼容现有非浏览器 Basic API。
func (a *accountService) requireAccount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/login" || path == "/logout" || path == "/upload.css" {
			next.ServeHTTP(w, r)
			return
		}
		name := a.sessionAccount(r)
		switch path {
		case "/files", "/remarks", "/groups", "/file-group", "/upload", "/preview", "/thumbnail":
			// 新登录页优先使用会话，避免浏览器缓存的旧 Basic 账号覆盖 guest 会话。
			legacyClient := r.Header.Get("Sec-Fetch-Mode") == ""
			if name == "" && legacyClient {
				user, password, ok := r.BasicAuth()
				if ok && a.verifyPassword(r.Context(), accountName(user), password) {
					name = accountName(user)
				}
			}
			if name == "" {
				if legacyClient {
					w.Header().Set("WWW-Authenticate", `Basic realm="File Upload"`)
				}
				http.Error(w, "请登录后再操作。", http.StatusUnauthorized)
				return
			}
		default:
			if name == "" {
				target := "/login"
				if nextPage := mountNext(path); nextPage == "/browse" {
					if r.URL.Query().Get("favorites") == "1" {
						nextPage += "?favorites=1"
					}
					target += "?next=" + url.QueryEscape(nextPage)
				}
				http.Redirect(w, r, target, http.StatusSeeOther)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountContextKey{}, name)))
	})
}
