package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	thumbnailFFmpeg = "/opt/public-file-uploader/ffmpeg"
	// 只保留最近生成的小图，限制服务的内存占用。
	thumbnailCacheLimit = 128
	thumbnailMaxBytes   = 256 << 10
	thumbnailTimeout    = 12 * time.Second
)

// thumbnailVersion 将同一路径下替换前后的文件区分开。
type thumbnailVersion struct {
	path     string
	device   uint64
	inode    uint64
	changed  syscall.Timespec
	size     int64
	modified int64
}

var thumbnailState = struct {
	mu     sync.Mutex
	values map[thumbnailVersion][]byte
	order  []thumbnailVersion
	// 小服务器每次只解码一个文件，缓存命中不占用解码位。
	render chan struct{}
}{
	values: make(map[thumbnailVersion][]byte),
	render: make(chan struct{}, 1),
}

// thumbnailMedia 为已登录的 Grid 页面返回静态 JPEG 小图。
func thumbnailMedia(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if !visibleFilePath(path) || mediaPreviewKind(mediaContentType(path)) == "" {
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

	key := thumbnailVersion{path: space.root + "/" + relative, size: info.Size(), modified: info.ModTime().UnixNano()}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		key.device, key.inode, key.changed = stat.Dev, stat.Ino, stat.Ctim
	}
	data := loadThumbnail(r.Context(), key, file)
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// loadThumbnail 复用同版本结果并按需解码，排队时可以取消请求。
func loadThumbnail(parent context.Context, key thumbnailVersion, file *os.File) []byte {
	if data, exists := cachedThumbnail(key); exists {
		return data
	}
	ctx, cancel := context.WithTimeout(parent, thumbnailTimeout)
	defer cancel()
	select {
	case thumbnailState.render <- struct{}{}:
		defer func() { <-thumbnailState.render }()
	case <-ctx.Done():
		return nil
	}

	if data, exists := cachedThumbnail(key); exists {
		return data
	}
	data := generateThumbnail(ctx, file)
	if ctx.Err() == nil {
		saveThumbnail(key, data)
	}
	return data
}

// cachedThumbnail 查询缓存，空结果也可避免重复处理无法解码的文件。
func cachedThumbnail(key thumbnailVersion) ([]byte, bool) {
	thumbnailState.mu.Lock()
	defer thumbnailState.mu.Unlock()
	data, exists := thumbnailState.values[key]
	return data, exists
}

// saveThumbnail 达到容量时淘汰最早生成的记录。
func saveThumbnail(key thumbnailVersion, data []byte) {
	thumbnailState.mu.Lock()
	defer thumbnailState.mu.Unlock()
	if len(thumbnailState.order) == thumbnailCacheLimit {
		delete(thumbnailState.values, thumbnailState.order[0])
		thumbnailState.order = thumbnailState.order[1:]
	}
	thumbnailState.values[key] = data
	thumbnailState.order = append(thumbnailState.order, key)
}

// generateThumbnail 只读取已打开的文件句柄，缩小首帧并输出 JPEG。
func generateThumbnail(ctx context.Context, file *os.File) []byte {
	const mediaFormats = "apng,asf,avi,bmp_pipe,flv,gif,gif_pipe,ico,jpeg_pipe,matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,mpeg,mpegts,ogg,png_pipe,rm,tiff_pipe,webp_pipe"
	command := exec.CommandContext(ctx, thumbnailFFmpeg,
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-max_alloc", "67108864", "-filter_threads", "1", "-threads", "1",
		"-max_pixels", "40000000", "-protocol_whitelist", "fd,pipe",
		"-format_whitelist", mediaFormats, "-i", "fd:",
		"-map", "0:v:0", "-an", "-sn", "-dn", "-frames:v", "1",
		"-vf", "scale=320:200:force_original_aspect_ratio=decrease:force_divisible_by=2",
		"-c:v", "mjpeg", "-threads", "1", "-q:v", "5", "-f", "image2pipe", "pipe:1",
	)
	command.Stdin = file
	data, err := command.Output()
	if err != nil || len(data) < 3 || len(data) > thumbnailMaxBytes ||
		data[0] != 0xff || data[1] != 0xd8 || data[2] != 0xff {
		return nil
	}
	return data
}
