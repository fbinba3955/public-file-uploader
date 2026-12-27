package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// fileGroup 的键为稳定的分组 ID，改名不影响筛选和上传中的任务。
// Files 使用账号看到的完整路径和文件修改时间，避免同名新文件继承旧分组。
type fileGroup struct {
	Name  string           `json:"name"`
	Files map[string]int64 `json:"files"`
}

type fileGroups map[string]fileGroup

// 只向页面发送分组名称和 ID，成员信息随各自的文件返回。
type groupOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// groupFile 与收藏、备注一样按登录账号独立存储。
func groupFile(account accountName) string {
	return filepath.Join(account.uploadSpace().root, ".groups.json")
}

// initialGroups 仅在管理员首次使用时读取部署配置，删除分组后重启不会重建。
func initialGroups() error {
	names := strings.TrimSpace(os.Getenv("PUBLIC_FILE_GROUPS"))
	if names == "" {
		return nil
	}
	path := groupFile(adminAccount)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	groups := fileGroups{}
	for _, name := range strings.Split(names, ",") {
		name = strings.TrimSpace(name)
		if !groups.validName(name, "") {
			return errors.New("初始分组名称重复或无效")
		}
		groups[rand.Text()] = fileGroup{Name: name}
	}
	return saveFileRecords(path, groups)
}

// readGroups 复用原子保存的账号元数据，未创建过分组时返回空表。
func readGroups(account accountName) (fileGroups, error) {
	return readFileRecords[fileGroup](groupFile(account))
}

// validName 排除内置筛选项、控制字符与同账号的重名分组。
func (groups fileGroups) validName(name, except string) bool {
	if name == "" || name == "全部分组" || name == "未分组" {
		return false
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for id, group := range groups {
		if id != except && strings.EqualFold(name, group.Name) {
			return false
		}
	}
	return true
}

// options 为上传和浏览页提供顺序稳定的下拉列表。
func (groups fileGroups) options() []groupOption {
	items := make([]groupOption, 0, len(groups))
	for id, group := range groups {
		items = append(items, groupOption{ID: id, Name: group.Name})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// filter 先匹配文件身份再筛选，未分组项也参与搜索、收藏及分页。
func (groups fileGroups) filter(files []listedFile, selected string) []listedFile {
	membership := make(map[string]string)
	for id, group := range groups {
		for path := range group.Files {
			membership[path] = id
		}
	}
	filtered := files[:0]
	for _, file := range files {
		id := membership[file.Path]
		if modified, ok := groups[id].Files[file.Path]; ok && file.Modified.UnixNano() == modified {
			file.GroupID = id
		}
		if selected == "" || selected == file.GroupID || (selected == "none" && file.GroupID == "") {
			filtered = append(filtered, file)
		}
	}
	return filtered
}

// manageGroups 支持列出、新建、改名与解散分组，不操作公开文件。
func manageGroups(w http.ResponseWriter, r *http.Request) {
	account := requestAccount(r)
	id := r.URL.Query().Get("id")
	var name string
	if r.Method == http.MethodPost {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
		if err != nil {
			http.Error(w, "分组名称不能超过 64 个字符。", http.StatusBadRequest)
			return
		}
		name = strings.TrimSpace(string(body))
	}
	// 读取依赖原子替换，仅修改操作需要与文件归组、删除串行。
	writing := r.Method == http.MethodPost || r.Method == http.MethodDelete
	if writing {
		fileMetadataMu.Lock()
		defer fileMetadataMu.Unlock()
	}
	groups, err := readGroups(account)
	if err != nil {
		fileServerError(w, "读取文件分组", err)
		return
	}
	if writing {
		group, exists := groups[id]
		if (id != "" || r.Method == http.MethodDelete) && !exists {
			http.Error(w, "分组不存在，请刷新后重试。", http.StatusNotFound)
			return
		}
		if r.Method == http.MethodDelete {
			delete(groups, id)
		} else {
			if !groups.validName(name, id) {
				http.Error(w, "请输入 1 至 64 个字符的分组名称，不能重名或使用内置名称。", http.StatusBadRequest)
				return
			}
			if id == "" {
				id = rand.Text()
			}
			group.Name = name
			groups[id] = group
		}
		if err := saveFileRecords(groupFile(account), groups); err != nil {
			fileServerError(w, "保存文件分组", err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(groups.options())
}

var errUnknownGroup = errors.New("分组不存在，请刷新后重试")

// assignGroup 在一次保存中移除旧归属并设置新归属。空 ID 仅解除归属。调用方持有 fileMetadataMu。
func assignGroup(account accountName, path, id string, modified int64) error {
	groups, err := readGroups(account)
	if err != nil {
		return err
	}
	target, exists := groups[id]
	if id != "" && !exists {
		return errUnknownGroup
	}
	changed := false
	for _, group := range groups {
		if _, ok := group.Files[path]; ok {
			delete(group.Files, path)
			changed = true
		}
	}
	if id != "" {
		if target.Files == nil {
			target.Files = make(map[string]int64)
		}
		target.Files[path] = modified
		groups[id] = target
		changed = true
	}
	if !changed {
		return nil
	}
	return saveFileRecords(groupFile(account), groups)
}

// setFileGroup 校验可见路径和实际文件，管理员可单独整理访客文件。
func setFileGroup(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	path := query.Get("path")
	if !visibleFilePath(path) || !query.Has("group") {
		http.Error(w, "文件路径或分组无效。", http.StatusBadRequest)
		return
	}
	account := requestAccount(r)
	space, relative := account.fileLocation(path)
	fileMetadataMu.Lock()
	defer fileMetadataMu.Unlock()
	file, info, err := openRegularMedia(space.root, relative)
	if err != nil {
		previewFileError(w, r, err)
		return
	}
	file.Close()
	if err := assignGroup(account, path, query.Get("group"), info.ModTime().UnixNano()); err != nil {
		if errors.Is(err, errUnknownGroup) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		fileServerError(w, "修改文件分组", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
