package main

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// fileRemark 用修改时间识别文件，避免同路径替换后的新文件沿用旧备注。
type fileRemark struct {
	Modified int64  `json:"modified"`
	Text     string `json:"text"`
}

// remarkFile 备注保存在登录账号自己的空间，管理员给访客文件写的备注仅自己可见。
func remarkFile(account accountName) string {
	return filepath.Join(account.uploadSpace().root, ".remarks.json")
}

// writeRemark 写入单个文件的备注，清空备注或删除文件时移除记录。调用方持有 fileMetadataMu。
func writeRemark(account accountName, path string, remark fileRemark) error {
	filename := remarkFile(account)
	remarks, err := readFileRecords[fileRemark](filename)
	if err != nil {
		return err
	}
	if remarks[path] == remark {
		return nil
	}
	if remark.Text == "" {
		delete(remarks, path)
	} else {
		remarks[path] = remark
	}
	return saveFileRecords(filename, remarks)
}

// setRemark 从请求体读取纯文本备注，不把备注内容写入请求地址。
func setRemark(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if !visibleFilePath(path) {
		http.Error(w, "文件路径无效。", http.StatusBadRequest)
		return
	}
	// 每个 Unicode 字符最多占用四个 UTF-8 字节。
	const maxRemarkLength = 1000
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRemarkLength*utf8.UTFMax))
	if err != nil || !utf8.Valid(body) || utf8.RuneCount(body) > maxRemarkLength {
		http.Error(w, "请输入不超过 1000 个字符的备注。", http.StatusBadRequest)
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
	remark := fileRemark{Text: strings.TrimSpace(string(body))}
	if remark.Text != "" {
		remark.Modified = info.ModTime().UnixNano()
	}
	if err := writeRemark(account, path, remark); err != nil {
		fileServerError(w, "保存备注", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
