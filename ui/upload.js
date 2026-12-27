const form = document.querySelector('#upload-form');
const picker = document.querySelector('#file');
const submit = document.querySelector('#submit');
const progress = document.querySelector('#progress');
const uploadStatus = document.querySelector('#status');
const result = document.querySelector('#result');
const link = document.querySelector('#public-link');

const dropzone = document.querySelector('#dropzone');
const progressWrap = document.querySelector('#progress-wrap');
const percentage = document.querySelector('#progress-pct');

// 点击与拖放共用原生文件输入框，始终只发送一个文件。
function showSelection() {
  const file = picker.files[0];
  result.hidden = true;
  uploadStatus.textContent = '';
  document.querySelector('#dropzone-empty').hidden = !!file;
  document.querySelector('#dropzone-picked').hidden = !file;
  if (!file) return;
  const name = document.querySelector('#picked-name');
  name.textContent = name.title = file.name;
  document.querySelector('#picked-meta').textContent = formatFileSize(file.size) + ' · 已就绪';
}

picker.addEventListener('change', showSelection);
dropzone.addEventListener('dragover', event => {
  event.preventDefault();
  if (!picker.disabled) dropzone.classList.add('is-drag');
});
dropzone.addEventListener('dragleave', () => dropzone.classList.remove('is-drag'));
dropzone.addEventListener('drop', event => {
  event.preventDefault();
  dropzone.classList.remove('is-drag');
  if (picker.disabled) return;
  const files = event.dataTransfer.files;
  if (files.length !== 1 || event.dataTransfer.items[0]?.webkitGetAsEntry?.()?.isDirectory) {
    showToast('请一次拖入一个文件。');
    return;
  }
  picker.files = files;
  showSelection();
});

// 文件直接作为请求体发送，以便大文件无需在浏览器中提前读入内存。
form.addEventListener('submit', (event) => {
  event.preventDefault();
  const file = picker.files[0];
  if (!file || submit.disabled) {
    return;
  }

  const request = new XMLHttpRequest();
  // 只传稳定 ID，选中未分组时仍按原接口上传。
  const query = new URLSearchParams({ name: file.name });
  const group = document.querySelector('#group-select');
  if (group.value) query.set('group', group.value);
  request.open('POST', '/upload?' + query);
  request.setRequestHeader('X-File-Upload', '1');

  submit.disabled = true;
  picker.disabled = true;
  group.disabled = true;
  document.querySelectorAll('.group-picker button').forEach(button => { button.disabled = true; });
  result.hidden = true;
  progressWrap.hidden = false;
  percentage.textContent = '0%';
  progress.removeAttribute('value');
  uploadStatus.textContent = '';

  request.upload.addEventListener('progress', (event) => {
    if (event.lengthComputable && event.total) {
      progress.value = event.loaded / event.total * 100;
      percentage.textContent = Math.floor(progress.value) + '%';
    }
  });

  request.addEventListener('load', () => {
    if (request.status === 401) {
      uploadStatus.textContent = '登录已过期，请重新登录后上传。';
      return;
    }
    if (request.status !== 201) {
      uploadStatus.textContent = request.responseText.trim() || '上传失败，请重试。';
      return;
    }
    try {
      const uploaded = JSON.parse(request.responseText);
      link.value = uploaded.url;
      result.hidden = false;
      uploadStatus.textContent = uploaded.warning || '';
      showToast(uploaded.warning || '上传完成。');
    } catch {
      uploadStatus.textContent = '未能读取直链。';
    }
    document.dispatchEvent(new Event('file-uploaded'));
  });
  request.addEventListener('error', () => {
    uploadStatus.textContent = '连接已中断，请检查网络后重试。';
  });
  request.addEventListener('loadend', () => {
    submit.disabled = false;
    picker.disabled = false;
    group.disabled = false;
    document.querySelectorAll('.group-picker button').forEach(button => { button.disabled = false; });
    progressWrap.hidden = true;
  });
  request.send(file);
});

// 首选剪贴板 API，浏览器禁用权限时选中链接供手动复制。
document.querySelector('#copy').addEventListener('click', async event => {
  const button = event.currentTarget;
  try {
    await navigator.clipboard.writeText(link.value);
    markCopied(button);
  } catch {
    link.select();
    showToast('已选中直链，请按系统的复制快捷键。');
  }
});
