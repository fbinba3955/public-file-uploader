const form = document.querySelector('#upload-form');
const picker = document.querySelector('#file');
const submit = document.querySelector('#submit');
const progress = document.querySelector('#progress');
const status = document.querySelector('#status');
const result = document.querySelector('#result');
const link = document.querySelector('#public-link');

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
  progress.hidden = false;
  progress.removeAttribute('value');
  status.textContent = '正在上传…';

  request.upload.addEventListener('progress', (event) => {
    if (event.lengthComputable) {
      progress.value = event.loaded / event.total * 100;
    }
  });

  request.addEventListener('load', () => {
    if (request.status === 401) {
      status.textContent = '登录已过期，请重新登录后上传。';
      return;
    }
    if (request.status !== 201) {
      status.textContent = request.responseText.trim() || '上传失败，请重试。';
      return;
    }
    try {
      const uploaded = JSON.parse(request.responseText);
      link.value = uploaded.url;
      result.hidden = false;
      status.textContent = uploaded.warning || '上传完成。';
    } catch {
      status.textContent = '未能读取直链。';
    }
    document.dispatchEvent(new Event('file-uploaded'));
  });
  request.addEventListener('error', () => {
    status.textContent = '连接已中断，请检查网络后重试。';
  });
  request.addEventListener('loadend', () => {
    submit.disabled = false;
    picker.disabled = false;
    group.disabled = false;
    document.querySelectorAll('.group-picker button').forEach(button => { button.disabled = false; });
    progress.hidden = true;
  });
  request.send(file);
});

// 首选剪贴板 API，浏览器禁用权限时选中链接供手动复制。
document.querySelector('#copy').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(link.value);
    status.textContent = '已复制直链。';
  } catch {
    link.select();
    status.textContent = '已选中直链，请按系统的复制快捷键。';
  }
});
