package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// listedFile 是管理页用于展示、复制直链和定位文件的数据。
type listedFile struct {
	Path     string    `json:"path"`
	Category string    `json:"category"`
	URL      string    `json:"url"`
	Size     int64     `json:"size"`
	Preview  string    `json:"preview,omitempty"`
	Owner    string    `json:"owner,omitempty"`
	Favorite bool      `json:"favorite,omitempty"`
	Remark   string    `json:"remark,omitempty"`
	GroupID  string    `json:"groupId,omitempty"`
	Modified time.Time `json:"-"`
}

// filePage 返回筛选后的分页结果，页码从 1 开始。
type filePage struct {
	Items  []listedFile  `json:"items"`
	Groups []groupOption `json:"groups"`
	Page   int           `json:"page"`
	Pages  int           `json:"pages"`
	Total  int           `json:"total"`
}

// listFiles 枚举公开目录及其子目录中的普通文件。
func listFiles(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, page := 0, 1
	if query.Has("limit") {
		var err error
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			http.Error(w, "每页文件数无效。", http.StatusBadRequest)
			return
		}
		if query.Has("page") {
			page, err = strconv.Atoi(query.Get("page"))
			if err != nil || page < 1 {
				http.Error(w, "页码无效。", http.StatusBadRequest)
				return
			}
		}
	}
	category := query.Get("category")
	search := strings.ToLower(strings.TrimSpace(query.Get("q")))

	account := requestAccount(r)
	// 每次请求只读取一次登录账号的备注，按列表中显示的完整路径匹配。
	remarks, err := readFileRecords[fileRemark](remarkFile(account))
	if err != nil {
		log.Printf("读取备注失败：%v", err)
	}
	files, err := listSpaceFiles(account.uploadSpace(), "", category, search, limit > 0, remarks)
	if err != nil {
		fileServerError(w, "读取文件列表", err)
		return
	}
	if account == adminAccount {
		others, err := listSpaceFiles(guestSpace, guestPrefix+"/", category, search, limit > 0, remarks)
		if err != nil {
			fileServerError(w, "读取文件列表", err)
			return
		}
		files = append(files, others...)
	}

	// 分组与文件类型、搜索、收藏共同筛选，返回的总数和页数仅包含匹配项。
	groups, err := readGroups(account)
	if err != nil {
		fileServerError(w, "读取文件分组", err)
		return
	}
	files = groups.filter(files, query.Get("group"))

	// 在分页前筛选收藏，保证搜索、分类、总数和页码都基于收藏结果。
	onlyFavorites := query.Get("favorites") == "1"
	if limit > 0 || onlyFavorites {
		favorites, err := readFavorites(account)
		if err != nil {
			if onlyFavorites {
				fileServerError(w, "读取收藏", err)
				return
			}
			log.Printf("读取收藏失败：%v", err)
		}
		filtered := files[:0]
		for _, file := range files {
			modified, exists := favorites[file.Path]
			file.Favorite = exists && modified == file.Modified.UnixNano()
			if !onlyFavorites || file.Favorite {
				filtered = append(filtered, file)
			}
		}
		files = filtered
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].Modified.Equal(files[j].Modified) {
			return files[i].Path < files[j].Path
		}
		return files[i].Modified.After(files[j].Modified)
	})
	// 未指定每页数量时保留原有的数组响应，供其他自动化调用。
	var result any = files
	if limit > 0 {
		pages := max(1, (len(files)+limit-1)/limit)
		page = min(page, pages)
		start := (page - 1) * limit
		result = filePage{
			Items:  files[start:min(start+limit, len(files))],
			Groups: groups.options(),
			Page:   page, Pages: pages, Total: len(files),
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("返回文件列表失败：%v", err)
	}
}

// listSpaceFiles 枚举一个账号空间，并为管理员标记 guest 的文件。
func listSpaceFiles(space fileSpace, prefix, category, search string, includePreview bool, remarks map[string]fileRemark) ([]listedFile, error) {
	root, err := os.OpenRoot(space.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	var owner string
	if prefix != "" {
		owner = string(guestAccount)
	}
	files := make([]listedFile, 0)
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// 遍历过程中经 SFTP 移走的文件直接从本次结果略过。
			if errors.Is(walkErr, fs.ErrNotExist) && path != "." {
				return nil
			}
			return walkErr
		}
		if path == "." {
			return nil
		}
		top, _, _ := strings.Cut(path, "/")
		if !visibleFilePath(path) || (space == adminSpace && top == guestPrefix) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		fullPath := prefix + path
		remark := remarks[fullPath]
		// 路径和备注都不匹配时，跳过读取文件属性。
		pathMatches := search == "" || strings.Contains(strings.ToLower(fullPath), search)
		if !pathMatches && !strings.Contains(strings.ToLower(remark.Text), search) {
			return nil
		}
		fileType := fileCategory(path)
		if category != "" && fileType != category {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if remark.Modified != info.ModTime().UnixNano() {
			if !pathMatches {
				return nil
			}
			remark.Text = ""
		}
		escaped := (&url.URL{Path: "/" + path}).EscapedPath()
		var preview string
		if includePreview {
			preview = mediaPreviewKind(mediaContentType(path))
		}
		files = append(files, listedFile{
			Path:     fullPath,
			Remark:   remark.Text,
			Owner:    owner,
			Category: fileType,
			URL:      space.url + escaped[1:],
			Size:     info.Size(),
			Preview:  preview,
			Modified: info.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// visibleFilePath 与直链服务的隐藏文件规则保持一致。
func visibleFilePath(path string) bool {
	if path == "." || !fs.ValidPath(path) {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

// fileCategory 按扩展名归类常见格式，图片分类与预览使用相同的媒体类型。
func fileCategory(path string) string {
	extension := strings.ToLower(filepath.Ext(path))
	switch extension {
	case ".pdf", ".doc", ".docx", ".docm", ".xls", ".xlsx", ".xlsm", ".ppt", ".pptx", ".pptm",
		".odt", ".ods", ".odp", ".pages", ".numbers", ".key", ".wps", ".et", ".dps",
		".txt", ".md", ".markdown", ".rtf", ".csv", ".tsv", ".epub", ".mobi", ".azw3":
		return "文档"
	case ".mp3", ".m4a", ".m4b", ".aac", ".wav", ".flac", ".ogg", ".opus", ".wma", ".aiff", ".alac", ".ape", ".dsf":
		return "音频"
	case ".mp4", ".m4v", ".mkv", ".webm", ".mov", ".avi", ".wmv", ".flv", ".ts", ".m2ts", ".mts", ".rm", ".rmvb", ".3gp", ".mpg", ".mpeg":
		return "视频"
	case ".zip", ".7z", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2", ".xz", ".txz", ".zst", ".tzst", ".lz", ".lzma":
		return "压缩包"
	case ".apk", ".apks", ".xapk", ".apkm", ".aab", ".ipa", ".hap", ".hsp", ".dmg", ".pkg", ".mpkg",
		".exe", ".msi", ".msix", ".msixbundle", ".appx", ".appxbundle", ".deb", ".rpm", ".appimage", ".flatpak":
		return "安装包"
	}
	mediaType := mediaContentType(path)
	if strings.HasPrefix(mediaType, "image/") {
		return "图片"
	}
	if strings.HasPrefix(mediaType, "audio/") {
		return "音频"
	}
	if strings.HasPrefix(mediaType, "video/") {
		return "视频"
	}
	return "其他"
}

// deleteFile 只删除公开目录中的普通文件，目录和符号链接不参与管理。
func deleteFile(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if !visibleFilePath(path) {
		http.Error(w, "文件路径无效。", http.StatusBadRequest)
		return
	}
	space, relative := requestAccount(r).fileLocation(path)
	// 删除期间禁止更新该文件的收藏、备注和分组。
	fileMetadataMu.Lock()
	defer fileMetadataMu.Unlock()
	if err := unlinkPublicFile(space.root, relative); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.Error(w, "文件不存在或已被删除。", http.StatusNotFound)
			return
		}
		if errors.Is(err, fs.ErrInvalid) || errors.Is(err, syscall.EISDIR) {
			http.Error(w, "只能删除文件列表中的普通文件。", http.StatusBadRequest)
			return
		}
		fileServerError(w, "删除文件", err)
		return
	}
	// 管理员和访客使用不同的可见路径，分别清理两个账号的记录。
	if space == guestSpace {
		clearFileRecords(guestAccount, relative)
		path = guestPrefix + "/" + relative
	}
	clearFileRecords(adminAccount, path)
	w.WriteHeader(http.StatusNoContent)
}

// clearFileRecords 清理已删除文件的关联数据，清理失败不改变文件删除结果。
func clearFileRecords(account accountName, path string) {
	if err := assignGroup(account, path, "", 0); err != nil {
		log.Printf("清理分组失败，账号=%s，错误=%v", account, err)
	}
	if err := removeFavorite(account, path); err != nil {
		log.Printf("清理收藏失败，账号=%s，错误=%v", account, err)
	}
	if err := writeRemark(account, path, fileRemark{}); err != nil {
		log.Printf("清理备注失败，账号=%s，错误=%v", account, err)
	}
}

// unlinkPublicFile 固定真实父目录，再用文件删除操作移除目录项。
func unlinkPublicFile(rootPath, path string) error {
	root, err := openPublicFileDirectory(rootPath, path)
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	return syscall.Unlinkat(int(directory.Fd()), name)
}

// openPublicFileDirectory 打开文件所在目录，逐级拒绝符号链接。
func openPublicFileDirectory(rootPath, path string) (*os.Root, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(path)
	if parent == "." {
		return root, nil
	}
	for _, part := range strings.Split(parent, "/") {
		next, err := openPublicSubdirectory(root, part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

// openPublicSubdirectory 校验句柄对应的目录，避免打开时名称被换成链接。
func openPublicSubdirectory(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fs.ErrInvalid
	}
	next, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := next.Stat(".")
	if err == nil && os.SameFile(info, actual) {
		return next, nil
	}
	next.Close()
	if err != nil {
		return nil, err
	}
	return nil, fs.ErrInvalid
}

// fileServerError 将具体错误保留在服务日志中。
func fileServerError(w http.ResponseWriter, action string, err error) {
	log.Printf("%s失败：%v", action, err)
	http.Error(w, action+"失败，请稍后重试。", http.StatusInternalServerError)
}
