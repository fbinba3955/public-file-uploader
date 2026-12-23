package main

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// mediaContentType 使用扩展名识别媒体，补充系统 MIME 表可能缺失的格式。
func mediaContentType(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".apng":
		return "image/apng"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".svg":
		return "image/svg+xml"
	case ".avif":
		return "image/avif"
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".ico":
		return "image/x-icon"
	case ".mkv":
		return "video/x-matroska"
	case ".ts", ".m2ts", ".mts":
		return "video/mp2t"
	case ".flv":
		return "video/x-flv"
	case ".rm", ".rmvb":
		return "video/vnd.rn-realvideo"
	}
	return mime.TypeByExtension(ext)
}

// mediaPreviewKind 统一文件列表和预览接口对图片、视频的识别。
func mediaPreviewKind(contentType string) string {
	if strings.HasPrefix(contentType, "image/") {
		return "image"
	}
	if strings.HasPrefix(contentType, "video/") {
		return "video"
	}
	return ""
}

// previewMedia 在已登录的 HTTPS 页面内提供媒体读取和视频 Range 请求。
func previewMedia(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	contentType := mediaContentType(path)
	if !visibleFilePath(path) || mediaPreviewKind(contentType) == "" {
		http.NotFound(w, r)
		return
	}
	space, relative := requestAccount(r).fileLocation(path)
	file, info, err := openRegularMedia(space.root, relative)
	if err != nil {
		previewFileError(w, r, err)
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", contentType)
	// 即使单独打开可执行脚本的图片格式，也按隔离文档处理。
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
	w.Header().Set("X-Accel-Buffering", "no")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// openRegularMedia 打开公开目录里的普通文件，拒绝目录和符号链接。
func openRegularMedia(rootPath, path string) (*os.File, fs.FileInfo, error) {
	directory, err := openPublicFileDirectory(rootPath, path)
	if err != nil {
		return nil, nil, err
	}
	defer directory.Close()

	handle, err := directory.Open(".")
	if err != nil {
		return nil, nil, err
	}
	defer handle.Close()

	name := filepath.Base(path)
	fd, err := syscall.Openat(int(handle.Fd()), name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, fs.ErrInvalid
	}
	return file, info, nil
}

// previewFileError 将无法提供的文件统一显示为不可预览。
func previewFileError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) ||
		errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ELOOP) {
		http.NotFound(w, r)
		return
	}
	fileServerError(w, "打开预览", err)
}
