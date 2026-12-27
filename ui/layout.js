// 隐私浏览或禁用存储时，仍可切换当前页面的主题和布局。
function readPreference(key) {
  try { return localStorage.getItem(key); } catch { return null; }
}

// 保存界面偏好，不涉及账号和文件数据。
function savePreference(key, value) {
  try { localStorage.setItem(key, value); } catch { /* 存储不可用时只在本页生效。 */ }
}

// 在解析正文前应用主题，防止从深色页面跳转时短暂闪白。
const root = document.documentElement;
root.dataset.theme = readPreference('mount-theme') === 'dark' ? 'dark' : 'light';

document.addEventListener('DOMContentLoaded', () => {
  const theme = document.querySelector('#theme-toggle');
  // 按钮名称描述下一步操作，图标通过主题选择器同步。
  function updateThemeLabel() {
    theme.title = root.dataset.theme === 'dark' ? '切换至浅色主题' : '切换至深色主题';
    theme.setAttribute('aria-label', theme.title);
  }
  updateThemeLabel();
  theme.addEventListener('click', () => {
    root.dataset.theme = root.dataset.theme === 'dark' ? 'light' : 'dark';
    savePreference('mount-theme', root.dataset.theme);
    updateThemeLabel();
  });
  const target = onlyFavorites ? '/browse?favorites=1' : pagination ? '/browse' : '/';
  document.querySelector('.nav-pill[href="' + target + '"]').setAttribute('aria-current', 'page');
  if (!pagination) return;

  // 两种布局复用同一份文件节点，保留当前分页、输入和缩略图加载状态。
  const listButton = document.querySelector('#mode-list');
  const gridButton = document.querySelector('#mode-grid');
  function setGrid(grid) {
    fileList.classList.toggle('file-grid', grid);
    listButton.setAttribute('aria-pressed', String(!grid));
    gridButton.setAttribute('aria-pressed', String(grid));
  }
  setGrid(readPreference('mount-view') === 'grid');
  for (const button of [listButton, gridButton]) {
    button.addEventListener('click', () => {
      setGrid(button === gridButton);
      savePreference('mount-view', button === gridButton ? 'grid' : 'list');
    });
  }
});

// 图标全部来自本地固定 SVG，文件名、组名和备注始终使用纯文本。
const icons = {
  all: '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/></svg>',
  none: '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><path d="M8 12h8"/></svg>',
  folder: '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>',
  edit: '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20h9"/><path d="M16.376 3.622a1 1 0 0 1 3.002 3.002L7.368 18.635a2 2 0 0 1-.855.506l-2.872.838a.5.5 0 0 1-.62-.62l.838-2.872a2 2 0 0 1 .506-.854z"/></svg>',
  remove: '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/></svg>',
  copy: '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>',
  star: '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>',
};

// 为列表与侧栏创建带有读屏名称的操作按钮。
function iconButton(icon, label, className) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = className;
  button.title = label;
  button.setAttribute('aria-label', label);
  button.innerHTML = icons[icon];
  return button;
}

// 使用服务端返回的文件分类决定图标和颜色。
function categoryVisual(cat) {
  const map = {
    '安装包': { cls: 'type-pkg', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m7.5 4.27 9 5.15"/><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/></svg>' },
    '图片': { cls: 'type-img', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/></svg>' },
    '视频': { cls: 'type-vid', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect width="18" height="14" x="3" y="5" rx="2"/><polygon points="10 9 16 12 10 15 10 9"/></svg>' },
    '压缩包': { cls: 'type-zip', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M4 22h14a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v4"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 12v6"/><path d="M8 14h4"/></svg>' },
    '文档': { cls: 'type-doc', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 13H8"/><path d="M16 17H8"/><path d="M16 13h-2"/></svg>' },
    '音频': { cls: 'type-aud', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>' }
  };
  return Object.hasOwn(map, cat) ? map[cat] : { cls: 'type-oth', svg: '<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></svg>' };
}
