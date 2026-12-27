const fileList = document.querySelector('#files');
const fileCount = document.querySelector('#file-count');
const fileFeedback = document.querySelector('#file-feedback');
const fileSearch = document.querySelector('#file-search');
const categories = document.querySelector('#file-categories');
const refreshFiles = document.querySelector('#refresh-files');
const pagination = document.querySelector('#file-pagination');
const previousPage = document.querySelector('#previous-page');
const nextPage = document.querySelector('#next-page');
const pageLabel = document.querySelector('#file-page');

// 首页和浏览页分别从自身列表读取每页数量。
const pageSize = fileList.dataset.limit;
// 收藏页复用文件浏览页的搜索、分类和分页控件。
const onlyFavorites = !!pagination && new URLSearchParams(location.search).get('favorites') === '1';
if (onlyFavorites) {
  document.title = '收藏文件';
  document.querySelector('#browse-title').textContent = document.title;
  fileList.setAttribute('aria-label', '收藏文件列表');
}
let category = '';
let activePage = 1;
let totalPages = 1;
let currentRefresh = 0;
let searchTimer;

// 渲染服务器返回的当前页，首页仅显示本页文件数。
function renderFiles(result) {
  // 文件和分组由同一次请求返回。其他页面已删除当前组时重新加载全部分组。
  if (syncGroupPicker(result.groups)) {
    loadFiles();
    return;
  }
  const rows = document.createDocumentFragment();
  for (const file of result.items) {
    rows.append(renderFile(file));
  }
  fileList.replaceChildren(rows);

  if (result.total === 0) {
    fileCount.textContent = category || (pagination && groupSelect.value) || fileSearch?.value.trim()
      ? '没有符合条件的文件。'
      : onlyFavorites ? '还没有收藏文件。点击文件旁的 ☆ 即可收藏。' : '还没有上传文件。';
  } else {
    fileCount.textContent = (pagination ? result.total : result.items.length) + ' 个文件';
  }

  activePage = result.page;
  totalPages = result.pages;
  if (pagination) {
    pageLabel.textContent = '第 ' + activePage + ' / ' + totalPages + ' 页';
    pagination.hidden = totalPages <= 1;
  }
}

// 加载过程中停用翻页，避免连续翻页读取过期页码。
function updatePageControls(loading) {
  if (!pagination) {
    return;
  }
  previousPage.disabled = loading || activePage <= 1;
  nextPage.disabled = loading || activePage >= totalPages;
  refreshFiles.disabled = loading;
}

// 点击图片文件名打开站内预览，保留原有直链供右键和组合键使用。
function renderFile(file) {
  const row = document.createElement('li');
  const details = document.createElement('div');
  details.className = 'file-details';

  const name = document.createElement('a');
  name.className = 'file-name';
  name.href = file.url;
  name.target = '_blank';
  name.rel = 'noopener noreferrer';
  name.textContent = file.owner === 'guest' ? file.path.slice('_guest/'.length) : file.path;
  if (file.preview === 'image') {
    name.title = '预览图片';
    name.setAttribute('aria-haspopup', 'dialog');
    name.addEventListener('click', (event) => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      openMediaPreview(file);
    });
  }

  const meta = document.createElement('div');
  meta.className = 'file-meta';
  const metadata = [file.category, formatFileSize(file.size)];
  if (file.owner) {
    metadata.push(file.owner);
  }
  meta.textContent = metadata.join(' · ');

  const editRemark = document.createElement('button');
  editRemark.type = 'button';
  editRemark.className = 'remark-button';
  const remark = document.createElement('div');
  remark.className = 'file-remark';
  updateRemark(file, editRemark, remark);
  editRemark.addEventListener('click', () => openRemarkEditor(file, editRemark, remark));
  meta.append(editRemark);

  const actions = document.createElement('div');
  actions.className = 'file-actions';
  if (file.preview) {
    row.append(renderMediaThumbnail(file));
  }

  const favorite = document.createElement('button');
  favorite.type = 'button';
  favorite.className = 'secondary favorite-button';
  updateFavoriteButton(file, favorite);
  favorite.addEventListener('click', () => toggleFavorite(file, favorite));

  const copy = document.createElement('button');
  copy.type = 'button';
  copy.className = 'secondary';
  copy.textContent = '复制直链';
  copy.addEventListener('click', () => copyFileLink(file));

  const remove = document.createElement('button');
  remove.type = 'button';
  remove.className = 'danger';
  remove.textContent = '删除';
  remove.setAttribute('aria-label', '删除 ' + file.path);
  remove.addEventListener('click', () => removeFile(file, remove));

  details.append(name, meta, renderFileGroup(file), remark);
  actions.append(favorite, copy, remove);
  row.append(details, actions);
  return row;
}

// 备注只作为纯文本展示，未填写时不占用卡片高度。
function updateRemark(file, button, remark) {
  button.textContent = file.remark ? '编辑备注' : '添加备注';
  button.setAttribute('aria-label', button.textContent + ' ' + file.path);
  remark.textContent = file.remark || '';
  remark.hidden = !file.remark;
}

// 各列表使用同一个编辑流程，保存失败时保留用户的输入。
function openRemarkEditor(file, button, remark) {
  const dialog = document.createElement('dialog');
  dialog.className = 'remark-editor';
  dialog.setAttribute('aria-labelledby', 'remark-title');
  dialog.innerHTML = `
    <h2 id="remark-title">文件备注</h2>
    <p class="remark-path"></p>
    <label for="remark-input">备注内容</label>
    <textarea id="remark-input" rows="5" autofocus placeholder="输入备注，留空保存可清除备注"></textarea>
    <div class="remark-footer">
      <span role="status"></span>
      <button type="button" class="secondary">取消</button>
      <button type="button" data-save>保存</button>
    </div>
  `;
  dialog.querySelector('.remark-path').textContent = file.path;
  const input = dialog.querySelector('textarea');
  const status = dialog.querySelector('[role="status"]');
  const cancel = dialog.querySelector('.secondary');
  const save = dialog.querySelector('[data-save]');
  input.value = file.remark || '';
  cancel.addEventListener('click', () => dialog.close());
  dialog.addEventListener('cancel', (event) => {
    if (save.disabled) event.preventDefault();
  });
  dialog.addEventListener('close', () => dialog.remove());
  save.addEventListener('click', async () => {
    const text = input.value.trim();
    if (Array.from(text).length > 1000) {
      status.textContent = '备注不能超过 1000 个字符。';
      input.focus();
      return;
    }
    save.disabled = cancel.disabled = input.readOnly = true;
    status.textContent = '正在保存…';
    try {
      const response = await fetch('/remarks?' + new URLSearchParams({ path: file.path }), {
        method: 'POST',
        headers: { 'X-File-Upload': '1' },
        body: text
      });
      if (response.status === 401) {
        returnToLogin();
        return;
      }
      if (!response.ok) {
        status.textContent = response.status === 404 ? '文件已不存在。' : '保存失败，请重试。';
        return;
      }
      file.remark = text;
      updateRemark(file, button, remark);
      dialog.close();
      fileFeedback.textContent = text ? '备注已保存。' : '备注已清除。';
      // 备注变化可能使当前搜索结果减少，重新计算总数并补齐本页。
      if (fileSearch?.value.trim() || !button.isConnected || fileList.hasAttribute('aria-busy')) {
        await loadFiles(activePage);
      }
    } catch {
      status.textContent = '无法确认保存结果，请重试。';
    } finally {
      save.disabled = cancel.disabled = input.readOnly = false;
    }
  });
  document.body.append(dialog);
  dialog.showModal();
}

// 星标显示当前状态，悬停和读屏提示下一步操作。
function updateFavoriteButton(file, button) {
  button.textContent = file.favorite ? '★' : '☆';
  button.title = file.favorite ? '取消收藏' : '加入收藏';
  button.setAttribute('aria-pressed', String(!!file.favorite));
  button.setAttribute('aria-label', button.title + ' ' + file.path);
}

// 普通列表只更新当前星标，收藏页取消后重新读取本页以补足分页。
async function toggleFavorite(file, button) {
  const favorite = !file.favorite;
  const query = new URLSearchParams({ path: file.path, favorite: favorite ? '1' : '0' });
  button.disabled = true;
  fileFeedback.textContent = '';
  try {
    const response = await fetch('/files?' + query, {
      method: 'POST',
      headers: { 'X-File-Upload': '1' }
    });
    if (response.status === 401) {
      returnToLogin();
      return;
    }
    if (!response.ok) {
      fileFeedback.textContent = response.status === 404 ? '文件已不存在。' : '更新收藏失败，请重试。';
      return;
    }
    file.favorite = favorite;
    updateFavoriteButton(file, button);
    fileFeedback.textContent = favorite ? '已加入收藏。' : '已取消收藏。';
    if (onlyFavorites || !button.isConnected || fileList.hasAttribute('aria-busy')) {
      await loadFiles(activePage);
    }
  } catch {
    fileFeedback.textContent = '无法确认收藏结果，请刷新列表。';
  } finally {
    button.disabled = false;
  }
}

// 登录过期时保留收藏页入口。
function returnToLogin() {
  const next = onlyFavorites ? '/browse?favorites=1' : window.location.pathname;
  window.location.replace('/login?next=' + encodeURIComponent(next));
}

// 文件大小用常用单位显示，便于管理。
function formatFileSize(size) {
  if (size >= 1024 ** 3) return (size / 1024 ** 3).toFixed(1) + ' GB';
  if (size >= 1024 ** 2) return (size / 1024 ** 2).toFixed(1) + ' MB';
  if (size >= 1024) return (size / 1024).toFixed(1) + ' KB';
  return size + ' B';
}

// 请求当前筛选条件下的指定页，忽略较早请求的结果。
async function loadFiles(page = 1) {
  clearTimeout(searchTimer);
  const request = ++currentRefresh;
  const query = new URLSearchParams({ limit: pageSize, page });
  if (onlyFavorites) {
    query.set('favorites', '1');
  }
  if (pagination && groupSelect.value) {
    query.set('group', groupSelect.value);
  }
  if (category) {
    query.set('category', category);
  }
  if (fileSearch?.value.trim()) {
    query.set('q', fileSearch.value.trim());
  }
  updatePageControls(true);
  fileList.setAttribute('aria-busy', 'true');
  fileCount.textContent = '正在读取文件…';
  try {
    const response = await fetch('/files?' + query);
    if (response.status === 401) {
      returnToLogin();
      return;
    }
    if (!response.ok) {
      throw new Error('文件列表加载失败。');
    }
    const result = await response.json();
    if (request === currentRefresh) {
      renderFiles(result);
    }
  } catch {
    if (request === currentRefresh) {
      fileCount.textContent = pagination ? '无法读取文件，请刷新列表。' : '无法读取文件，请刷新页面。';
    }
  } finally {
    if (request === currentRefresh) {
      fileList.removeAttribute('aria-busy');
      updatePageControls(false);
    }
  }
}

// 复制已有文件的直链，剪贴板不可用时显示可手动复制的地址。
async function copyFileLink(file) {
  try {
    await navigator.clipboard.writeText(file.url);
    fileFeedback.textContent = '已复制直链。';
  } catch {
    window.prompt('请复制以下直链', file.url);
  }
}

// 每次删除都需要确认，并在服务器成功删除后更新列表。
async function removeFile(file, button) {
  if (!window.confirm('删除「' + file.path + '」？删除后直链会失效，此操作无法撤销。')) {
    return;
  }
  button.disabled = true;
  fileFeedback.textContent = '正在删除…';
  try {
    const query = new URLSearchParams({ path: file.path });
    const response = await fetch('/files?' + query, {
      method: 'DELETE',
      headers: { 'X-File-Upload': '1' }
    });
    if (!response.ok && response.status !== 404) {
      fileFeedback.textContent = '删除失败，请刷新列表后重试。';
      return;
    }
    const deletedRow = button.closest('li');
    if (deletedRow.contains(document.activeElement)) {
      (fileSearch ?? document.querySelector('.library-header a')).focus();
    }
    deletedRow.remove();
    fileFeedback.textContent = response.ok ? '文件已删除。' : '文件已不存在。';
    await loadFiles(activePage);
  } catch {
    fileFeedback.textContent = '无法确认删除结果，请刷新列表。';
  } finally {
    button.disabled = false;
  }
}

// 搜索和类型切换从第一页开始，刷新保留当前页。
fileSearch?.addEventListener('input', () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => loadFiles(), 220);
});

categories?.addEventListener('click', (event) => {
  const button = event.target.closest('button[data-category]');
  if (!button || button.dataset.category === category) {
    return;
  }
  categories.querySelector('[aria-pressed="true"]').setAttribute('aria-pressed', 'false');
  button.setAttribute('aria-pressed', 'true');
  category = button.dataset.category;
  loadFiles();
});

previousPage?.addEventListener('click', () => loadFiles(activePage - 1));
nextPage?.addEventListener('click', () => loadFiles(activePage + 1));
refreshFiles?.addEventListener('click', () => loadFiles(activePage));
document.addEventListener('file-uploaded', () => loadFiles());
// 从浏览器缓存返回列表时，同步其他页面刚刚修改的收藏状态。
window.addEventListener('pageshow', (event) => {
  if (event.persisted) loadFiles(activePage);
});
loadFiles();
