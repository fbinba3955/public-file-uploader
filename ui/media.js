const mediaDialog = document.createElement('dialog');
mediaDialog.className = 'media-preview';
mediaDialog.setAttribute('aria-labelledby', 'media-preview-title');
mediaDialog.innerHTML = `
  <div class="media-preview-header">
    <h2 id="media-preview-title"></h2>
    <button type="button" class="btn btn-sm" data-preview-close>关闭</button>
  </div>
  <p class="media-preview-status" role="status"></p>
  <div class="media-preview-content"></div>
  <a class="btn btn-sm" target="_blank" rel="noopener noreferrer">打开直链</a>
`;
document.body.append(mediaDialog);

const mediaTitle = mediaDialog.querySelector('h2');
const closeMediaButton = mediaDialog.querySelector('[data-preview-close]');
const mediaStatus = mediaDialog.querySelector('[role="status"]');
const mediaContent = mediaDialog.querySelector('.media-preview-content');
const mediaDirectLink = mediaDialog.querySelector('a');

// 预览在用户点击后加载，保持在已登录的 HTTPS 页面内。
function openMediaPreview(file) {
  const isVideo = file.preview === 'video';
  const query = new URLSearchParams({ path: file.path });
  // 浏览器无法解码原图时，只尝试一次服务端生成的 JPEG。
  let usingThumbnail = false;
  const element = document.createElement(isVideo ? 'video' : 'img');
  if (isVideo) {
    element.controls = true;
    element.playsInline = true;
    element.preload = 'metadata';
  } else {
    element.alt = file.path;
  }

  element.addEventListener(isVideo ? 'loadedmetadata' : 'load', () => {
    if (element === mediaContent.firstElementChild) {
      mediaStatus.textContent = usingThumbnail ? '原图无法显示，当前显示缩略图。' : '';
    }
  });
  element.addEventListener('error', () => {
    if (element === mediaContent.firstElementChild) {
      if (!isVideo && !usingThumbnail) {
        usingThumbnail = true;
        element.src = '/thumbnail?' + query;
        return;
      }
      element.hidden = true;
      mediaStatus.textContent = '浏览器无法预览此文件，可尝试打开直链。';
    }
  });

  mediaTitle.textContent = file.path;
  mediaDirectLink.href = file.url;
  mediaStatus.textContent = isVideo ? '正在加载视频…' : '正在加载图片…';
  mediaContent.replaceChildren(element);
  element.src = '/preview?' + query;
  mediaDialog.showModal();
  closeMediaButton.focus();

  if (isVideo) {
    element.play().catch(() => {
      // 自动播放被限制时，保留播放器内的播放按钮。
    });
  }
}

closeMediaButton.addEventListener('click', () => mediaDialog.close());

// 关闭弹窗时释放媒体，停止视频播放和未完成的读取。
mediaDialog.addEventListener('close', () => {
  const element = mediaContent.firstElementChild;
  mediaContent.replaceChildren();
  if (element instanceof HTMLVideoElement) {
    element.pause();
    element.removeAttribute('src');
    element.load();
  } else if (element) {
    element.removeAttribute('src');
  }
});

// 列表中按需加载小图，点击后打开完整的图片预览或视频播放。
function renderMediaThumbnail(file) {
  const isVideo = file.preview === 'video';
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'is-thumb';
  button.classList.toggle('is-video', isVideo);
  button.setAttribute('aria-label', (isVideo ? '播放 ' : '预览 ') + file.path);
  button.addEventListener('click', () => openMediaPreview(file));

  const placeholder = document.createElement('span');
  placeholder.className = 'thumbnail-placeholder';
  placeholder.innerHTML = categoryVisual(file.category).svg;
  placeholder.setAttribute('aria-hidden', 'true');

  const image = document.createElement('img');
  image.alt = '';
  image.loading = 'lazy';
  image.decoding = 'async';
  image.addEventListener('load', () => {
    image.classList.add('is-ready');
    placeholder.hidden = true;
  });
  button.append(placeholder, image);

  if (isVideo) {
    const play = document.createElement('span');
    play.className = 'thumb-play-dot';
    play.innerHTML = '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><polygon points="6 4 20 12 6 20"/></svg>';
    play.setAttribute('aria-hidden', 'true');
    button.append(play);
  }
  const query = new URLSearchParams({ path: file.path });
  if (!isVideo) {
    // 缩略图生成失败时按需加载原图，避免反复重试或把视频当作图片下载。
    image.addEventListener('error', () => {
      image.src = '/preview?' + query;
    }, { once: true });
  }
  image.src = '/thumbnail?' + query;
  return button;
}
