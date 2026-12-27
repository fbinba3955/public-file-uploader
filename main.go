package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// 网页和样式随程序打包。
//
//go:embed ui/*
var assets embed.FS

const (
	listenAddr = "127.0.0.1:10091"
	publicRoot = "/srv/public-files"

	// 公开文件和系统共用一块磁盘，预留现有服务的运行空间。
	reservedSpace = 1 << 30
)

// 公网直链前缀由部署环境指定，未配置时仅指向本机下载端口。
var publicURL = publicFileURL()

// publicFileURL 保证文件名与下载地址之间只有一个斜杠。
func publicFileURL() string {
	base := strings.TrimSpace(os.Getenv("PUBLIC_FILE_URL"))
	if base == "" {
		return "http://127.0.0.1:10090/"
	}
	return strings.TrimRight(base, "/") + "/"
}

type uploader struct {
	// 同时仅写入一个上传文件，使磁盘空间检查基于当前上传大小。
	writing chan struct{}
}

// uploadResult 是网页用来展示和复制的公网地址。
type uploadResult struct {
	URL     string `json:"url"`
	GroupID string `json:"groupId,omitempty"`
	Warning string `json:"warning,omitempty"`
}

func main() {
	webFiles, err := fs.Sub(assets, "ui")
	if err != nil {
		log.Fatal(err)
	}
	accounts, err := newAccountService(webFiles)
	if err != nil {
		log.Fatal(err)
	}
	if err := initialGroups(); err != nil {
		log.Printf("初始化文件分组失败：%v", err)
	}
	app := &uploader{writing: make(chan struct{}, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", accounts.serveLogin)
	mux.HandleFunc("POST /login", accounts.login)
	mux.HandleFunc("POST /logout", accounts.logout)
	mux.HandleFunc("POST /upload", app.upload)
	mux.HandleFunc("GET /files", listFiles)
	mux.HandleFunc("POST /files", setFavorite)
	mux.HandleFunc("POST /remarks", setRemark)
	mux.HandleFunc("GET /groups", manageGroups)
	mux.HandleFunc("POST /groups", manageGroups)
	mux.HandleFunc("DELETE /groups", manageGroups)
	mux.HandleFunc("POST /file-group", setFileGroup)
	mux.HandleFunc("GET /preview", previewMedia)
	mux.HandleFunc("GET /thumbnail", thumbnailMedia)
	mux.HandleFunc("DELETE /files", deleteFile)
	mux.HandleFunc("GET /{$}", accounts.accountPage("index.html"))
	browse := accounts.accountPage("browse.html")
	mux.HandleFunc("GET /browse", browse)
	mux.HandleFunc("GET /browse.html", browse)
	mux.Handle("/", http.FileServerFS(webFiles))

	server := http.Server{
		Addr:              listenAddr,
		Handler:           browserOnly(accounts.requireAccount(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
	}
	log.Fatal(server.ListenAndServe())
}

// browserOnly 校验代理转发地址，并限制写操作来自当前页面。
func browserOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || (host != "127.0.0.1" && host != "localhost") {
			http.Error(w, "请通过上传页的 HTTPS 地址访问。", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; media-src 'self'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		writesFile := r.Method == http.MethodPost || r.Method == http.MethodDelete
		isAccountForm := r.URL.Path == "/login" || r.URL.Path == "/logout"
		if writesFile && (r.Header.Get("Origin") != "http://"+r.Host ||
			(!isAccountForm && r.Header.Get("X-File-Upload") != "1")) {
			http.Error(w, "请在上传页执行此操作。", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// upload 接收单个文件，写入完成后再公开最终路径。
func (app *uploader) upload(w http.ResponseWriter, r *http.Request) {
	account := requestAccount(r)
	space := account.uploadSpace()
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !validName(name) || (account == adminAccount && name == guestPrefix) {
		http.Error(w, "文件名不可用，请重命名后重试。", http.StatusBadRequest)
		return
	}
	if r.ContentLength < 0 {
		http.Error(w, "无法识别文件大小，请重新选择文件。", http.StatusLengthRequired)
		return
	}

	select {
	case app.writing <- struct{}{}:
		defer func() { <-app.writing }()
	default:
		http.Error(w, "已有文件正在上传，请稍后重试。", http.StatusConflict)
		return
	}

	var disk syscall.Statfs_t
	if err := syscall.Statfs(space.root, &disk); err != nil {
		log.Printf("读取可用空间失败：%v", err)
		http.Error(w, "暂时无法读取存储空间。", http.StatusInternalServerError)
		return
	}
	available := int64(disk.Bavail) * disk.Bsize
	if r.ContentLength > available-reservedSpace {
		http.Error(w, "服务器剩余空间不足。", http.StatusRequestEntityTooLarge)
		return
	}

	// 传输前核对组是否存在，避免选错分组后重复上传大文件。
	groupID := r.URL.Query().Get("group")
	if groupID != "" {
		groups, err := readGroups(account)
		if err != nil {
			fileServerError(w, "读取文件分组", err)
			return
		}
		if _, ok := groups[groupID]; !ok {
			http.Error(w, errUnknownGroup.Error(), http.StatusBadRequest)
			return
		}
	}
	linkName, err := saveUpload(space.root, name, r.Body)
	if err != nil {
		log.Printf("保存上传文件失败：%v", err)
		if errors.Is(err, syscall.ENOSPC) {
			http.Error(w, "服务器剩余空间不足。", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "上传未完成，请重试。", http.StatusInternalServerError)
		return
	}
	result := uploadResult{URL: space.url + url.PathEscape(linkName)}
	// 同名文件可能已自动改名。分组保存失败时仍返回已上传文件的直链。
	if groupID != "" {
		fileMetadataMu.Lock()
		info, groupErr := os.Stat(filepath.Join(space.root, linkName))
		if groupErr == nil {
			groupErr = assignGroup(account, linkName, groupID, info.ModTime().UnixNano())
		}
		fileMetadataMu.Unlock()
		if groupErr != nil {
			log.Printf("上传后分组失败，账号=%s，错误=%v", account, groupErr)
			result.Warning = "文件已上传，未能归组。请在最近上传中设置分组，无需重传。"
		} else {
			result.GroupID = groupID
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("返回文件直链失败：%v", err)
	}
}

// validName 限制上传内容写入公开目录的单个普通文件名。
func validName(name string) bool {
	if name == "" || len(name) > 240 || !utf8.ValidString(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, character := range name {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

// saveUpload 使用隐藏临时文件，并用硬链接原子发布，保留同名旧文件。
func saveUpload(rootPath, name string, body io.Reader) (string, error) {
	temp, err := os.CreateTemp(rootPath, ".upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	if _, err := io.Copy(temp, body); err != nil {
		temp.Close()
		return "", err
	}
	if err := temp.Chmod(0644); err != nil {
		temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}

	err = os.Link(temp.Name(), filepath.Join(rootPath, name))
	if errors.Is(err, fs.ErrExist) {
		suffix := strings.TrimPrefix(filepath.Base(temp.Name()), ".upload-")
		name = suffix + "-" + name
		err = os.Link(temp.Name(), filepath.Join(rootPath, name))
	}
	return name, err
}
