# Public File Uploader

用 Go 搭建的文件上传和直链分享服务。登录后可以上传、分组、搜索、预览、收藏和删除文件。网页随程序一起编译，无需安装 Node.js 或数据库。

**拿到直链的人都能下载对应文件。** 管理页和公开下载站应使用不同的域名，只有适合公开分享的文件才应上传。

## 功能

- 上传完成后复制直链。同名文件自动另存，旧链接保持有效。
- 首页展示最近上传，支持浏览全部文件和收藏文件。搜索会匹配文件名、路径和备注，也可以同时按类型筛选。
- 在文件信息旁点击「添加备注」或「编辑备注」，留空保存可清除备注。备注最多 1000 个字符，按账号保存在各自空间的隐藏文件 `.remarks.json` 中。
- 点击 ☆ 收藏单个文件，点击 ★ 取消。收藏按账号保存在各自空间的隐藏文件 `.favorites.json` 中，依照文件路径和修改时间识别。
- 在全部文件和收藏文件中选择「图片」可单独浏览图片。点击图片文件名或缩略图即可站内预览，视频仍可点击缩略图播放。可选用 FFmpeg 生成缩略图。
- `admin` 可管理两个空间，`guest` 只能管理访客空间。访客文件的公开路径以 `/_guest/` 开头。

## 文件分组

在上传页或浏览页点击「新建分组」。选中已有分组后可重命名或删除。上传页会自动选中新建的组，浏览页保留原筛选，方便给列表里的文件归组。

- 最近上传、全部文件、收藏文件都可以通过文件下方的下拉框换组。每个文件在当前账号下最多属于一个分组，选「未分组」即可移出。
- 浏览页可按全部、未分组或指定分组筛选，搜索、类型、收藏和分页同时生效。
- 分组按账号保存到各自空间的隐藏文件 `.groups.json`，管理员给访客文件归组不影响访客。删除组只解除归属，换组或重命名不移动文件，原直链保持有效。
- 可选环境变量 `PUBLIC_FILE_GROUPS` 为管理员首次启动时的预置组名，用英文逗号分隔，例如 `Environment="PUBLIC_FILE_GROUPS=应用安装包,文档"`。已有分组文件时不再初始化，删除的组不会在重启后重新出现。

### 分组接口

沿用上传页的登录、Origin 和写请求头要求。组名为 1 至 64 个字符，同一账号内不能重名。使用返回的稳定 ID 关联文件，重命名不改变 ID。

| 请求 | 说明 |
| --- | --- |
| `GET /groups` | 列出当前账号的分组，返回包含 `id`、`name` 的数组 |
| `POST /groups`、`POST /groups?id=分组ID` | 新建、重命名，正文为 UTF-8 纯文本组名 |
| `DELETE /groups?id=分组ID` | 解散分组，保留文件 |
| `POST /file-group?path=文件路径&group=分组ID` | 归组或换组，`group=` 解除归属 |
| `GET /files?group=分组ID` | 传 `none` 查看未分组，省略时不筛选。已归组的文件带 `groupId`，分页结果另含 `groups` |
| `POST /upload?name=文件名&group=分组ID` | 按原协议上传，分组可省略。成功归组后返回 `url` 和 `groupId` |

若文件传输期间分组被删除，已上传文件仍返回 HTTP 201 和直链，响应中的 `warning` 提醒手动归组，避免重复上传。

## 在 Linux 上部署

以下示例使用 Ubuntu、systemd 和 Nginx。用自己的域名替换 `manage.example.com` 和 `files.example.com`，并提前配置好对应的 TLS 证书。示例服务运行用户和组均为 `ubuntu`，如需更换，请同步调整目录权限和服务文件。

### 1. 编译并安装

使用 Go 1.24 或更高版本。在项目根目录执行以下命令。其他架构请调整 `GOARCH`。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o public-file-uploader .
sudo install -d /opt/public-file-uploader
sudo install -m 0755 public-file-uploader /opt/public-file-uploader/
sudo install -d -o ubuntu -g ubuntu -m 0755 /srv/public-files /srv/public-files-guest
```

如需缩略图，将支持 `fd:` 输入的 FFmpeg 可执行文件安装到 `/opt/public-file-uploader/ffmpeg`。上传时服务会为系统预留 1 GiB 磁盘空间。

### 2. 首次创建账号

以下命令在终端中分别提示输入两个账号的密码。凭据文件只保存随机盐和 PBKDF2-SHA256 摘要，已有文件不会被覆盖。

```sh
sudo python3 - <<'PY'
import base64, getpass, grp, hashlib, json, os

# 每个账号独立生成盐，迭代次数与 accounts.go 一致。
accounts = {}
for name in ('admin', 'guest'):
    password = getpass.getpass(name + ' 密码: ').encode()
    if not 1 <= len(password) <= 1024:
        raise SystemExit('密码长度须为 1 至 1024 字节')
    salt = os.urandom(16)
    digest = hashlib.pbkdf2_hmac('sha256', password, salt, 600000)
    accounts[name] = {'salt': base64.b64encode(salt).decode(),
                      'hash': base64.b64encode(digest).decode()}

os.umask(0o077)
with open('/etc/public-file-uploader-accounts.json', 'x') as out:
    json.dump(accounts, out)
    os.fchown(out.fileno(), 0, grp.getgrnam('ubuntu').gr_gid)
    os.fchmod(out.fileno(), 0o640)
PY
```

### 3. 配置并启动服务

`PUBLIC_FILE_URL` 指定用户复制到的公开下载地址。未设置时默认使用 `http://127.0.0.1:10090/`。以下补充配置同时允许服务写入访客目录。

```sh
sudo install -m 0644 public-file-uploader.service /etc/systemd/system/
sudo install -d /etc/systemd/system/public-file-uploader.service.d
sudo tee /etc/systemd/system/public-file-uploader.service.d/site.conf >/dev/null <<'CONF'
[Service]
Environment=PUBLIC_FILE_URL=https://files.example.com/
ReadWritePaths=/srv/public-files-guest
CONF
sudo systemctl daemon-reload
sudo systemctl enable --now public-file-uploader
```

### 4. 配置 Nginx

将以下示例放入 Nginx 的 `http` 配置范围中。管理端仅允许指定来源的写请求。下载端禁止访问隐藏文件、符号链接和目录列表。

```nginx
map $http_origin $upload_origin {
    default "";
    "https://manage.example.com" "http://127.0.0.1:10091";
}

server {
    listen 443 ssl;
    server_name manage.example.com;
    ssl_certificate /etc/letsencrypt/live/manage.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/manage.example.com/privkey.pem;

    location / {
        client_max_body_size 0;
        proxy_http_version 1.1;
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_set_header Host 127.0.0.1:10091;
        proxy_set_header Origin $upload_origin;
        proxy_pass http://127.0.0.1:10091;
    }
}

server {
    listen 443 ssl;
    server_name files.example.com;
    ssl_certificate /etc/letsencrypt/live/files.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/files.example.com/privkey.pem;

    root /srv/public-files;
    autoindex off;
    disable_symlinks on;
    location ~ (^|/)\. { return 404; }
    location ~ /$ { return 404; }
    location /_guest/ {
        alias /srv/public-files-guest/;
        limit_except GET { deny all; }
    }
    location / {
        limit_except GET { deny all; }
    }
}
```

执行 `sudo nginx -t && sudo systemctl reload nginx`，然后打开 `https://manage.example.com/` 登录。更新 Go 代码或网页资源时，需要重新编译并替换程序，再重启服务。重启会清空登录会话，文件和收藏保留在磁盘上。

## 许可证

[MIT](LICENSE)
