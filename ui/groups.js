// 上传页选择新文件的归属，浏览页和收藏页按相同的分组筛选。
const groupSelect = document.querySelector('#group-select');
const groupFilter = !!document.querySelector('#file-pagination');
const createGroup = document.querySelector('#new-group');
const renameGroup = document.querySelector('#rename-group');
const deleteGroup = document.querySelector('#delete-group');
let fileGroups = [];

// 所有名称都按纯文本放入选项，空值在筛选时表示全部，在归组时表示解除归属。
function fillGroupOptions(select, selected, filter = false) {
  select.replaceChildren(new Option(filter ? '全部分组' : '未分组', ''));
  if (filter) select.add(new Option('未分组', 'none'));
  for (const group of fileGroups) {
    select.add(new Option(group.name, group.id));
  }
  select.value = selected;
  if (select.selectedIndex < 0) select.selectedIndex = 0;
}

// 仅实际创建的分组允许重命名和删除。
function showGroupActions() {
  const editable = fileGroups.some(group => group.id === groupSelect.value);
  renameGroup.hidden = deleteGroup.hidden = !editable;
}

// 刷新列表后保留已有选择，返回是否需要重置已失效的筛选条件。
function syncGroupPicker(groups, selected = groupSelect.value) {
  fileGroups = groups;
  fillGroupOptions(groupSelect, selected, groupFilter);
  groupSelect.disabled = !!document.querySelector('#submit:disabled');
  showGroupActions();
  return groupFilter && selected !== groupSelect.value;
}

// 新建和重命名共用编辑框，删除只解除文件归属。
function editGroup(action) {
  const group = fileGroups.find(item => item.id === groupSelect.value);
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
      <button type="button" class="secondary">取消</button>
      <button type="button" data-save>保存</button>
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
    save.className = 'danger';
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
      const selected = removing ? '' : creating && !groupFilter
        ? groups.find(item => item.name === name)?.id : groupSelect.value;
      syncGroupPicker(groups, selected);
      dialog.close();
      fileFeedback.textContent = removing ? '已删除分组，文件和直链保持不变。' : '分组已保存。';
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
  select.className = 'file-group';
  select.setAttribute('aria-label', '设置分组 ' + file.path);
  fillGroupOptions(select, file.groupId || '');
  select.title = select.selectedOptions[0].text;
  select.addEventListener('change', async () => {
    const group = select.value;
    select.disabled = true;
    fileFeedback.textContent = '';
    try {
      const response = await fetch('/file-group?' + new URLSearchParams({ path: file.path, group }), {
        method: 'POST', headers: { 'X-File-Upload': '1' }
      });
      if (response.status === 401) return returnToLogin();
      if (!response.ok) {
        fileFeedback.textContent = response.status === 404 ? '文件或分组已不存在，请刷新列表。' : '调整分组失败，请重试。';
        return;
      }
      file.groupId = group;
      fileFeedback.textContent = group ? '已移入「' + select.selectedOptions[0].text + '」。' : '已移回未分组。';
      if ((groupFilter && groupSelect.value) || !select.isConnected || fileList.hasAttribute('aria-busy')) {
        await loadFiles(activePage);
      }
    } catch {
      fileFeedback.textContent = '无法确认文件分组，请刷新后重试。';
    } finally {
      select.value = file.groupId || '';
      select.title = select.selectedOptions[0].text;
      select.disabled = false;
    }
  });
  return select;
}

groupSelect.addEventListener('change', () => {
  showGroupActions();
  if (groupFilter) loadFiles();
});
createGroup.addEventListener('click', () => editGroup('create'));
renameGroup.addEventListener('click', () => editGroup('rename'));
deleteGroup.addEventListener('click', () => editGroup('delete'));
