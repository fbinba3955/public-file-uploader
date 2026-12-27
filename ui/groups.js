// 上传页选择新文件的归属，浏览页和收藏页按相同的分组筛选。
const groupSelect = document.querySelector('#group-select');
const groupNav = document.querySelector('#group-nav');
// 浏览页的空值代表全部，none 代表未分组。
let activeGroup = '';
const createGroup = document.querySelector('#new-group');
const renameGroup = document.querySelector('#rename-group');
const deleteGroup = document.querySelector('#delete-group');
let fileGroups = [];

// 归组和上传只提供可选目标，空值表示不分组。
function fillGroupOptions(select, selected) {
  select.replaceChildren(new Option('未分组', ''));
  for (const group of fileGroups) {
    select.add(new Option(group.name, group.id));
  }
  select.value = selected;
  if (select.selectedIndex < 0) select.selectedIndex = 0;
  select.title = select.selectedOptions[0].text;
}

// 上传时只允许修改自定义组。
function showGroupActions() {
  renameGroup.hidden = deleteGroup.hidden = !groupSelect.value;
  groupSelect.title = groupSelect.selectedOptions[0].text;
  // 窄屏下原生下拉框不会换行，显示完整的目标名称以区分安装包架构。
  document.querySelector('#target-name').textContent = groupSelect.title;
}

// 保留其他组的节点和焦点，窄屏切换时让当前组及其操作可见。
function highlightGroup() {
  for (const item of groupNav.children) {
    const button = item.firstElementChild;
    const selected = button.value === activeGroup;
    item.classList.toggle('is-active', selected);
    button.setAttribute('aria-pressed', String(selected));
    if (item.lastElementChild !== button) item.lastElementChild.hidden = !selected;
    if (selected) document.querySelector('#active-group').textContent = button.title;
  }
}

// 侧栏只显示接口提供的分组名称，当前页文件数不代表全组数量。
function renderGroupNav() {
  const items = [{ id: '', name: '全部分组' }, { id: 'none', name: '未分组' }, ...fileGroups];
  const rows = document.createDocumentFragment();
  for (const { id, name } of items) {
    const item = document.createElement('li');
    item.className = 'group-item';
    const button = iconButton(!id ? 'all' : id === 'none' ? 'none' : 'folder', name, 'group-item-btn');
    button.value = id;
    const label = document.createElement('span');
    label.className = 'group-item-name';
    label.textContent = name;
    button.append(label);
    button.addEventListener('click', () => {
      if (activeGroup === id) return;
      activeGroup = id;
      highlightGroup();
      if (groupNav.scrollWidth > groupNav.clientWidth) {
        item.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      }
      loadFiles();
    });
    item.append(button);
    if (id && id !== 'none') {
      const actions = document.createElement('div');
      actions.className = 'group-mini-actions';
      const rename = iconButton('edit', '重命名分组', 'group-mini-btn');
      const remove = iconButton('remove', '删除分组', 'group-mini-btn del');
      rename.addEventListener('click', () => editGroup('rename'));
      remove.addEventListener('click', () => editGroup('delete'));
      actions.append(rename, remove);
      item.append(actions);
    }
    rows.append(item);
  }
  groupNav.replaceChildren(rows);
  highlightGroup();
}

// 分组没有变化时不重建侧栏。当前组已被其他页面删除时，重置筛选并重新加载。
function syncGroupPicker(groups, selected = groupSelect ? groupSelect.value : activeGroup) {
  const changed = groups.length !== fileGroups.length ||
    groups.some((g, i) => g.id !== fileGroups[i].id || g.name !== fileGroups[i].name);
  fileGroups = groups;
  if (groupNav) {
    const previous = activeGroup;
    activeGroup = selected === 'none' || groups.some(g => g.id === selected) ? selected : '';
    if (changed || !groupNav.childElementCount) renderGroupNav();
    else if (activeGroup !== previous) highlightGroup();
    return activeGroup !== selected;
  }
  fillGroupOptions(groupSelect, selected);
  groupSelect.disabled = document.querySelector('#file').disabled;
  showGroupActions();
  return false;
}

// 新建和重命名共用编辑框，删除只解除文件归属。
function editGroup(action) {
  const group = fileGroups.find(item => item.id === (groupSelect ? groupSelect.value : activeGroup));
  const removing = action === 'delete';
  const creating = action === 'create';
  if (!creating && !group) return;
  const dialog = document.createElement('dialog');
  dialog.className = 'remark-editor';
  dialog.setAttribute('aria-labelledby', 'group-title');
  dialog.innerHTML = `
    <h2 id="group-title"></h2>
    <p class="remark-path"></p>
    <label for="group-name">分组名称</label>
    <input id="group-name" type="text" autocomplete="off" placeholder="请输入分组名称">
    <div class="remark-footer">
      <span role="status"></span>
      <button type="button" class="secondary btn">取消</button>
      <button type="button" class="btn btn-primary" data-save>保存</button>
    </div>
  `;
  const input = dialog.querySelector('input');
  const message = dialog.querySelector('[role="status"]');
  const cancel = dialog.querySelector('.secondary');
  const save = dialog.querySelector('[data-save]');
  dialog.querySelector('h2').textContent = removing ? '删除分组' : creating ? '新建分组' : '重命名分组';
  dialog.querySelector('p').textContent = removing
    ? '删除「' + group.name + '」后，组内文件将回到未分组。文件和直链均保留。'
    : '分组仅自己可见，不改变文件名和下载直链。';
  if (removing) {
    input.hidden = dialog.querySelector('label').hidden = true;
    save.textContent = '删除分组';
    save.className = 'btn btn-danger';
  } else {
    input.value = creating ? '' : group.name;
    input.addEventListener('keydown', event => {
      if (event.key === 'Enter' && !event.isComposing) save.click();
    });
  }
  cancel.addEventListener('click', () => dialog.close());
  dialog.addEventListener('cancel', event => {
    if (save.disabled) event.preventDefault();
  });
  dialog.addEventListener('close', () => dialog.remove());
  save.addEventListener('click', async () => {
    const name = input.value.trim();
    if (!removing && (!name || Array.from(name).length > 64)) {
      message.textContent = '请输入 1 至 64 个字符。';
      input.focus();
      return;
    }
    save.disabled = cancel.disabled = input.readOnly = true;
    try {
      const query = creating ? '' : '?' + new URLSearchParams({ id: group.id });
      const response = await fetch('/groups' + query, {
        method: removing ? 'DELETE' : 'POST',
        headers: { 'X-File-Upload': '1' },
        body: removing ? null : name
      });
      if (response.status === 401) return returnToLogin();
      if (!response.ok) {
        message.textContent = (await response.text()).trim() || '操作失败，请重试。';
        return;
      }
      const groups = await response.json();
      // 上传时选中新组。浏览时保留原筛选，便于给当前列表中的文件归组。
      const selected = removing ? '' : creating && groupSelect
        ? groups.find(item => item.name === name)?.id : undefined;
      syncGroupPicker(groups, selected);
      dialog.close();
      showToast(removing ? '已删除分组，文件和直链保持不变。' : '分组已保存。');
      await loadFiles(removing ? 1 : activePage);
    } catch {
      message.textContent = '无法确认操作结果，请刷新后重试。';
    } finally {
      save.disabled = cancel.disabled = input.readOnly = false;
    }
  });
  document.body.append(dialog);
  dialog.showModal();
  if (!removing) input.select();
}

// 每个文件只属于一个分组，直接切换或移回未分组。
function renderFileGroup(file) {
  const select = document.createElement('select');
  select.className = 'group-pill-select';
  select.setAttribute('aria-label', '设置分组 ' + file.path);
  fillGroupOptions(select, file.groupId || '');
  select.classList.toggle('has-group', !!file.groupId);
  select.addEventListener('change', async () => {
    const group = select.value;
    select.disabled = true;
    try {
      const response = await fetch('/file-group?' + new URLSearchParams({ path: file.path, group }), {
        method: 'POST', headers: { 'X-File-Upload': '1' }
      });
      if (response.status === 401) return returnToLogin();
      if (!response.ok) {
        showToast(response.status === 404 ? '文件或分组已不存在，请刷新列表。' : '调整分组失败，请重试。');
        return;
      }
      file.groupId = group;
      showToast(group ? '已移入「' + select.selectedOptions[0].text + '」。' : '已移回未分组。');
      if (activeGroup || !select.isConnected || fileList.hasAttribute('aria-busy')) {
        await loadFiles(activePage);
      }
    } catch {
      showToast('无法确认文件分组，请刷新后重试。');
    } finally {
      select.value = file.groupId || '';
      select.title = select.selectedOptions[0].text;
      select.classList.toggle('has-group', !!file.groupId);
      select.disabled = false;
    }
  });
  return select;
}

groupSelect?.addEventListener('change', showGroupActions);
createGroup.addEventListener('click', () => editGroup('create'));
renameGroup?.addEventListener('click', () => editGroup('rename'));
deleteGroup?.addEventListener('click', () => editGroup('delete'));
