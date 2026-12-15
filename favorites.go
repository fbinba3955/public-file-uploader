package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// 同一时间只允许一个请求修改收藏，避免多个页面同时操作时覆盖彼此的改动。
var favoritesMu sync.Mutex

// favoriteFile 使用账号自己的隐藏文件保存收藏，不参与公开文件列表。
func favoriteFile(account accountName) string {
	return filepath.Join(account.uploadSpace().root, ".favorites.json")
}

// readFavorites 以账号可见的完整路径为键，记录修改时间以区分同路径的新文件。
func readFavorites(account accountName) (map[string]int64, error) {
	favorites := make(map[string]int64)
	data, err := os.ReadFile(favoriteFile(account))
	if errors.Is(err, fs.ErrNotExist) {
		return favorites, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &favorites); err != nil {
		return nil, err
	}
	if favorites == nil {
		return nil, fs.ErrInvalid
	}
	return favorites, nil
}

// saveFavorites 通过仅服务用户可读写的临时文件原子替换，读取列表时不会拿到半份数据。
func saveFavorites(account accountName, favorites map[string]int64) error {
	temp, err := os.CreateTemp(account.uploadSpace().root, ".favorites-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := json.NewEncoder(temp).Encode(favorites); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), favoriteFile(account))
}

// removeFavorite 删除文件和取消收藏共用此逻辑，调用方持有 favoritesMu。
func removeFavorite(account accountName, path string) error {
	favorites, err := readFavorites(account)
	if err != nil {
		return err
	}
	if _, exists := favorites[path]; !exists {
		return nil
	}
	delete(favorites, path)
	return saveFavorites(account, favorites)
}

// setFavorite 按当前账号设置单个文件的收藏状态，重复请求不会反转状态。
func setFavorite(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	path, favorite := query.Get("path"), query.Get("favorite")
	if !visibleFilePath(path) || (favorite != "1" && favorite != "0") {
		http.Error(w, "文件路径或收藏状态无效。", http.StatusBadRequest)
		return
	}
	account := requestAccount(r)
	favoritesMu.Lock()
	defer favoritesMu.Unlock()
	if favorite == "0" {
		if err := removeFavorite(account, path); err != nil {
			fileServerError(w, "取消收藏", err)
			return
		}
	} else {
		space, relative := account.fileLocation(path)
		file, info, err := openRegularMedia(space.root, relative)
		if err != nil {
			previewFileError(w, r, err)
			return
		}
		file.Close()
		favorites, err := readFavorites(account)
		if err != nil {
			fileServerError(w, "读取收藏", err)
			return
		}
		favorites[path] = info.ModTime().UnixNano()
		if err := saveFavorites(account, favorites); err != nil {
			fileServerError(w, "保存收藏", err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
