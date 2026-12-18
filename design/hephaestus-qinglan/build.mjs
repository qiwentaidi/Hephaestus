import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '../..');
const requireFrontend = createRequire(path.join(repo, 'frontend/package.json'));
const React = requireFrontend('react');
const { renderToStaticMarkup } = requireFrontend('react-dom/server');
const Lucide = requireFrontend('lucide-react');

function icon(name, size = 16, strokeWidth = 1.8) {
  const Component = Lucide[name];
  if (!Component) throw new Error(`Unknown Lucide icon: ${name}`);
  return renderToStaticMarkup(React.createElement(Component, { size, strokeWidth, 'aria-hidden': true }));
}

const noiseSvg = [
  '<svg xmlns="http://www.w3.org/2000/svg" width="210" height="210" viewBox="0 0 210 210">',
  '<filter id="n"><feTurbulence type="fractalNoise" baseFrequency=".78" numOctaves="3" stitchTiles="stitch"/>',
  '<feColorMatrix type="saturate" values="0"/></filter>',
  '<rect width="210" height="210" filter="url(#n)" opacity=".22"/></svg>',
].join('');
const noiseUrl = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(noiseSvg);

function landscape(theme) {
  const dark = theme === 'dark';
  const paper = dark ? '#111713' : '#f1ecdf';
  const farA = dark ? '#638c7f' : '#55776c';
  const farB = dark ? '#36564a' : '#7b9589';
  const midA = dark ? '#50766a' : '#45675c';
  const midB = dark ? '#263f36' : '#82998e';
  const nearA = dark ? '#395a4e' : '#557064';
  const nearB = dark ? '#17261f' : '#99a798';
  const sun = dark ? '#eadbb8' : '#c7a36a';
  const bird = dark ? '#b5c7b7' : '#557267';
  const farOpacity = dark ? '0.6' : '0.72';
  const midOpacity = dark ? '0.62' : '0.72';
  const nearOpacity = dark ? '0.66' : '0.64';

  return [
    '<svg xmlns="http://www.w3.org/2000/svg" width="1184" height="900" viewBox="0 0 1184 900" fill="none">',
    '<defs>',
    `<radialGradient id="sun" cx="50%" cy="50%" r="50%"><stop offset="0" stop-color="${sun}" stop-opacity="${dark ? '.18' : '.20'}"/><stop offset=".42" stop-color="${sun}" stop-opacity="${dark ? '.09' : '.09'}"/><stop offset="1" stop-color="${sun}" stop-opacity="0"/></radialGradient>`,
    `<linearGradient id="far" x1="0" y1="0" x2="0" y2="900" gradientUnits="userSpaceOnUse"><stop stop-color="${farA}" stop-opacity="${dark ? '.34' : '.31'}"/><stop offset=".52" stop-color="${farB}" stop-opacity="${dark ? '.18' : '.15'}"/><stop offset="1" stop-color="${farB}" stop-opacity="0"/></linearGradient>`,
    `<linearGradient id="mid" x1="0" y1="580" x2="0" y2="900" gradientUnits="userSpaceOnUse"><stop stop-color="${midA}" stop-opacity="${dark ? '.42' : '.26'}"/><stop offset=".58" stop-color="${midB}" stop-opacity="${dark ? '.18' : '.11'}"/><stop offset="1" stop-color="${midB}" stop-opacity="0"/></linearGradient>`,
    `<linearGradient id="near" x1="0" y1="700" x2="0" y2="900" gradientUnits="userSpaceOnUse"><stop stop-color="${nearA}" stop-opacity="${dark ? '.38' : '.24'}"/><stop offset="1" stop-color="${nearB}" stop-opacity="0"/></linearGradient>`,
    '<filter id="soft" x="-10%" y="-20%" width="120%" height="140%"><feGaussianBlur stdDeviation="1.4"/></filter>',
    '<filter id="haze" x="-25%" y="-100%" width="150%" height="300%"><feGaussianBlur stdDeviation="22"/></filter>',
    '</defs>',
    `<circle cx="881" cy="255" r="170" fill="url(#sun)"/>`,
    `<circle cx="881" cy="255" r="58" fill="${sun}" fill-opacity="${dark ? '.10' : '.085'}"/>`,
    `<path d="M -60 840 C 16 800 66 737 125 729 C 185 720 234 674 300 651 C 354 632 384 610 425 603 C 468 595 494 559 539 557 C 593 555 607 590 653 575 C 700 559 735 509 774 481 C 807 457 823 406 852 382 C 878 360 889 324 906 305 C 919 291 926 265 936 271 C 949 279 955 310 968 333 C 987 367 1024 384 1055 399 C 1082 412 1104 408 1139 428 C 1163 442 1185 446 1236 435 L 1236 920 L -60 920 Z" fill="url(#far)" opacity="${farOpacity}" filter="url(#soft)"/>`,
    `<path d="M -80 900 L -80 806 C 2 790 61 749 122 747 C 184 745 222 706 278 692 C 337 677 377 693 423 667 C 470 641 505 603 560 599 C 610 595 649 625 695 609 C 739 594 773 568 822 574 C 873 580 904 617 950 613 C 993 609 1017 592 1057 603 C 1097 614 1149 611 1220 585 L 1220 920 L -80 920 Z" fill="url(#mid)" opacity="${midOpacity}" filter="url(#soft)"/>`,
    `<path d="M -90 900 L -90 851 C 11 836 80 800 151 803 C 215 806 254 779 315 772 C 377 764 424 789 482 774 C 532 761 578 735 633 746 C 690 758 723 800 773 795 C 826 790 870 754 929 760 C 982 766 1019 789 1071 782 C 1120 775 1161 755 1220 759 L 1220 910 L -90 910 Z" fill="url(#near)" opacity="${nearOpacity}"/>`,
    `<g filter="url(#haze)" opacity=".58"><ellipse cx="454" cy="681" rx="320" ry="36" fill="${paper}"/><ellipse cx="884" cy="772" rx="340" ry="44" fill="${paper}"/></g>`,
    `<g stroke="${bird}" stroke-opacity="${dark ? '.37' : '.34'}" stroke-width="1.45" stroke-linecap="round">`,
    '<path d="M764 276 q10 -9 19 -2 q8 -7 17 -2"/>',
    '<path d="M804 248 q7 -6 13 -1 q6 -5 13 -1"/>',
    '<path d="M839 286 q5 -5 11 -1 q5 -4 11 -1"/>',
    '</g>',
    '</svg>',
  ].join('');
}

const navItems = [
  { label: '仪表板', icon: 'LayoutDashboard', key: 'dashboard' },
  { label: 'AI渗透工作台', icon: 'BrainCircuit', key: 'ai', children: ['对话', '任务管理', 'Agent', '调用拦截'] },
  { label: '攻击面评估', icon: 'Crosshair' },
  { label: '资产管理', icon: 'Boxes', hasChildren: true },
  { label: '漏洞中心', icon: 'Bug' },
  { label: '请求转发', icon: 'Repeat' },
  { label: '空间引擎', icon: 'Radar', hasChildren: true },
  { label: '报告管理', icon: 'FolderSearch' },
  { label: '模板管理', icon: 'FileCode2', hasChildren: true },
  { label: '更多功能', icon: 'MoreHorizontal' },
];

function sidebar(theme, active = 'dashboard') {
  const items = navItems.map((item) => {
    const isActive = item.key === active;
    const expanded = active === 'workbench' && item.key === 'ai';
    const chevron = (item.children || item.hasChildren)
      ? `<span class="chev">${icon(expanded ? 'ChevronDown' : 'ChevronRight', 13, 1.9)}</span>`
      : '';
    const top = `<div class="nav-item${isActive ? ' active' : ''}">${icon(item.icon, 16, 1.85)}<span class="nav-label">${item.label}</span>${chevron}</div>`;
    const children = expanded && item.children
      ? item.children.map((label, i) => `<div class="nav-sub${i === 0 ? ' active' : ''}"><span class="sub-mark"></span>${label}</div>`).join('')
      : '';
    return top + children;
  }).join('\n');

  return [
    '<aside class="sidebar">',
    '<div class="brand-row">',
    '<div class="brand-tile"><img src="../assets/brand-mark.png" alt=""></div>',
    '<span class="brand-name">Hephaestus</span>',
    '<span class="seal" aria-hidden="true">岚</span>',
    '</div>',
    `<nav class="sidebar-nav">${items}</nav>`,
    `<div class="sidebar-art" aria-hidden="true"><img src="../assets/landscape-${theme}.svg" alt=""></div>`,
    '<div class="sidebar-footer">',
    '<div class="avatar">OP</div>',
    '<div class="account-copy"><b>operator</b><span>本地工作区</span></div>',
    `<span class="footer-more">${icon('MoreHorizontal', 16, 1.9)}</span>`,
    '</div>',
    '</aside>',
  ].join('\n');
}

function statTile(iconName, value, label, tone) {
  return `<div class="stat-tile tone-${tone}"><span class="tile-icon">${icon(iconName, 15, 1.9)}</span><div class="stat-copy"><b class="num">${value}</b><span>${label}</span></div></div>`;
}

function tinyTile(value, label, tone, useIcon = false) {
  return `<div class="tiny-tile tone-${tone}"><b class="num">${value}</b><span>${label}</span></div>`;
}

function lineChart(theme) {
  const id = `area-${theme}`;
  const values = [13, 19, 17, 24, 21, 30, 26, 36, 31, 40, 35, 46, 42, 48];
  const xs = values.map((_, i) => 30 + (i * 594) / (values.length - 1));
  const ys = values.map((v) => 153 - (v / 50) * 133);
  let line = `M ${xs[0].toFixed(1)} ${ys[0].toFixed(1)}`;
  for (let i = 1; i < xs.length; i++) {
    const mid = (xs[i - 1] + xs[i]) / 2;
    line += ` C ${mid.toFixed(1)} ${ys[i - 1].toFixed(1)}, ${mid.toFixed(1)} ${ys[i].toFixed(1)}, ${xs[i].toFixed(1)} ${ys[i].toFixed(1)}`;
  }
  const area = `${line} L ${xs[xs.length - 1].toFixed(1)} 165 L ${xs[0].toFixed(1)} 165 Z`;
  const grid = [33, 67, 101, 135, 165].map((y) => `<line x1="30" x2="628" y1="${y}" y2="${y}" stroke="var(--chart-grid)" stroke-width="1"/>`).join('');
  const yLabels = ['50', '40', '30', '20', '10', '0'].map((v, i) => {
    const y = 8 + i * 29;
    return `<text x="0" y="${y}" fill="var(--subtle-foreground)" font-size="9.5">${v}</text>`;
  }).join('');
  const xLabels = ['12/01', '12/05', '12/09', '12/13', '12/17', '12/21', '12/25'].map((v) => `<span>${v}</span>`).join('');
  return {
    svg: [
      `<svg class="chart-svg" viewBox="0 0 640 170" preserveAspectRatio="none" aria-hidden="true">`,
      `<defs><linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1"><stop stop-color="var(--primary)" stop-opacity=".24"/><stop offset="1" stop-color="var(--primary)" stop-opacity="0"/></linearGradient></defs>`,
      yLabels,
      grid,
      `<path d="${area}" fill="url(#${id})"/>`,
      `<path d="${line}" stroke="var(--primary)" stroke-width="2" stroke-linecap="round" fill="none"/>`,
      `<circle cx="${xs[xs.length - 1].toFixed(1)}" cy="${ys[ys.length - 1].toFixed(1)}" r="4.2" fill="var(--card-strong)" stroke="var(--primary)" stroke-width="2.2"/>`,
      '</svg>',
      `<div class="chart-label-row">${xLabels}</div>`,
    ].join(''),
  };
}

function dashboard(theme) {
  const chart = lineChart(theme);
  return [
    '<div class="main">',
    `<img class="main-art" src="../assets/landscape-${theme}.svg" alt="">`,
    '<div class="main-texture"></div>',
    '<div class="dashboard">',
    '  <div class="row-top">',
    '    <article class="card stat-card">',
    '      <div class="card-head"><div class="head-group"><span class="icon-well tone-blue">' + icon('Server', 15, 1.85) + '</span><h2>资产统计</h2></div></div>',
    `      <div class="stat-grid four">${statTile('Monitor', '1,284', 'IP 地址', 'blue')}${statTile('Plug', '3,672', '开放端口', 'green')}${statTile('Globe', '248', '子域名', 'purple')}${statTile('Fingerprint', '36', '网站', 'amber')}</div>`,
    '    </article>',
    '    <article class="card stat-card">',
    `      <div class="card-head"><div class="head-group"><span class="icon-well tone-green">${icon('Scan', 15, 1.85)}</span><h2>扫描任务</h2></div><span class="total-number num">18</span></div>`,
    `      <div class="stat-grid four">${statTile('CheckCircle2', '12', '已完成', 'green')}${statTile('Activity', '2', '运行中', 'blue')}${statTile('XCircle', '1', '失败', 'red')}${statTile('Ban', '3', '已取消', 'slate')}</div>`,
    '    </article>',
    '  </div>',
    '  <article class="card vuln-card row-vulns">',
    `    <div class="card-head"><div class="head-group"><span class="icon-well tone-red">${icon('Bug', 15, 1.85)}</span><h2>漏洞统计</h2></div><span class="total-number num">62</span></div>`,
    '    <div class="vuln-groups">',
    `      <div><div class="group-title">${icon('ShieldAlert', 12, 1.8)}<span>风险等级</span></div><div class="stat-grid five">${tinyTile('2', '严重', 'red')}${tinyTile('7', '高危', 'orange')}${tinyTile('14', '中危', 'amber')}${tinyTile('23', '低危', 'blue')}${tinyTile('16', '信息', 'slate')}</div></div>`,
    `      <div><div class="group-title">${icon('ListChecks', 12, 1.8)}<span>处置状态</span></div><div class="stat-grid five">${tinyTile('9', '待处理', 'amber')}${tinyTile('12', '处理中', 'blue')}${tinyTile('18', '已修复', 'green')}${tinyTile('5', '误报', 'slate')}${tinyTile('2', '已忽略', 'slate')}</div></div>`,
    '    </div>',
    '  </article>',
    '  <div class="row-recent">',
    '    <article class="card recent-card">',
    `      <h3>${icon('Bug', 15, 1.85)}<span>最近发现漏洞</span><span class="recent-count">近 7 天 · 4 条</span></h3>`,
    '      <div class="list">',
    `        <div class="vuln-row"><span class="severity-dot tone-red"></span><div class="row-copy"><span class="row-title">管理后台存在未授权访问</span><span class="row-meta">api.example.test<span class="meta-dot"></span>2 分钟前<span class="meta-dot"></span>高危资产</span></div><span class="sev-badge tone-red">严重</span></div>`,
    `        <div class="vuln-row"><span class="severity-dot tone-orange"></span><div class="row-copy"><span class="row-title">TLS 服务允许弱加密套件</span><span class="row-meta">portal.example.test<span class="meta-dot"></span>18 分钟前<span class="meta-dot"></span>公网入口</span></div><span class="sev-badge tone-orange">高危</span></div>`,
    `        <div class="vuln-row"><span class="severity-dot tone-amber"></span><div class="row-copy"><span class="row-title">调试接口泄露运行配置</span><span class="row-meta">10.24.8.12:8080<span class="meta-dot"></span>42 分钟前<span class="meta-dot"></span>内网服务</span></div><span class="sev-badge tone-amber">中危</span></div>`,
    `        <div class="vuln-row"><span class="severity-dot tone-blue"></span><div class="row-copy"><span class="row-title">静态目录可被枚举</span><span class="row-meta">static.example.test<span class="meta-dot"></span>1 小时前<span class="meta-dot"></span>站点服务</span></div><span class="sev-badge tone-blue">低危</span></div>`,
    '      </div>',
    '    </article>',
    '    <article class="card recent-card">',
    `      <h3>${icon('Activity', 15, 1.85)}<span>最近扫描活动</span><span class="recent-count">4 项</span></h3>`,
    '      <div class="list">',
    `        <div class="task-row"><span class="task-chip tone-blue">${icon('BrainCircuit', 14, 1.85)}</span><div class="row-copy"><span class="row-title">官网授权评估</span><span class="row-meta">AI 渗透工作台<span class="meta-dot"></span>运行中</span></div><span class="task-time">刚刚</span></div>`,
    `        <div class="task-row"><span class="task-chip tone-green">${icon('Crosshair', 14, 1.85)}</span><div class="row-copy"><span class="row-title">alpha-api 攻击面评估</span><span class="row-meta">攻击面评估<span class="meta-dot"></span>已完成</span></div><span class="task-time">12 分钟前</span></div>`,
    `        <div class="task-row"><span class="task-chip tone-purple">${icon('Boxes', 14, 1.85)}</span><div class="row-copy"><span class="row-title">内网资产增量同步</span><span class="row-meta">资产收集<span class="meta-dot"></span>已完成</span></div><span class="task-time">35 分钟前</span></div>`,
    `        <div class="task-row"><span class="task-chip tone-red">${icon('XCircle', 14, 1.85)}</span><div class="row-copy"><span class="row-title">季度资产巡检</span><span class="row-meta">组合任务<span class="meta-dot"></span>失败</span></div><span class="task-time">1 小时前</span></div>`,
    '      </div>',
    '    </article>',
    '  </div>',
    '  <div class="row-trend">',
    '    <article class="card trend-card">',
    `      <div class="trend-head"><h3>${icon('TrendingUp', 15, 1.85)}<span>漏洞发现趋势</span></h3><span class="period-pill">近 30 天${icon('ChevronDown', 11, 1.9)}</span></div>`,
    `      <div class="chart-box">${chart.svg}</div>`,
    '    </article>',
    '    <article class="card trend-card">',
    `      <div class="trend-head"><h3>${icon('ChartNoAxesColumnIncreasing', 15, 1.85)}<span>任务类型分布</span></h3></div>`,
    '      <div class="donut-layout">',
    '        <div class="donut-wrap"><div class="donut"></div><div class="donut-center"><b class="num">18</b><span>项任务</span></div></div>',
    '        <div class="donut-legend">',
    `          <div class="legend-row" style="--legend: var(--primary)"><i></i><span>攻击面评估</span><b class="num">9</b></div>`,
    `          <div class="legend-row" style="--legend: var(--tone-blue)"><i></i><span>AI 渗透</span><b class="num">5</b></div>`,
    `          <div class="legend-row" style="--legend: var(--tone-amber)"><i></i><span>资产收集</span><b class="num">3</b></div>`,
    `          <div class="legend-row" style="--legend: var(--tone-purple)"><i></i><span>漏洞复测</span><b class="num">1</b></div>`,
    '        </div>',
    '      </div>',
    '    </article>',
    '  </div>',
    '</div>',
    '</div>',
  ].join('\n');
}

function workbench(theme) {
  return [
    '<div class="workbench">',
    '  <section class="project-pane">',
    '    <div class="project-inner">',
    `      <button class="new-chat">${icon('MessageSquarePlus', 16, 1.9)}<span>新建对话</span></button>`,
    `      <div class="pane-section-head"><span>项目</span><span class="pane-head-actions">${icon('Search', 14, 1.8)}${icon('Plus', 14, 1.8)}</span></div>`,
    '      <div class="project-list">',
    '        <div class="project-block">',
    `          <div class="project-row">${icon('FolderOpen', 15, 1.8)}<span>云岭科技 · 授权评估</span><span class="project-count">2</span></div>`,
    '          <div class="project-sessions">',
    `            <div class="session-row active">${icon('MessageSquare', 13, 1.8)}<span>管理后台安全梳理</span><span class="session-time">今天</span></div>`,
    `            <div class="session-row">${icon('MessageSquare', 13, 1.8)}<span>公网 API 复测</span><span class="session-time">昨天</span></div>`,
    '          </div>',
    '        </div>',
    '        <div class="project-block muted">',
    `          <div class="project-row">${icon('Folder', 15, 1.8)}<span>内网资产梳理</span><span class="project-count">1</span></div>`,
    '        </div>',
    '        <div class="project-block muted">',
    `          <div class="project-row">${icon('Folder', 15, 1.8)}<span>移动端授权测试</span><span class="project-count">1</span></div>`,
    '        </div>',
    '      </div>',
    '    </div>',
    '  </section>',
    '  <section class="workbench-main">',
    `    <img class="main-art" src="../assets/landscape-${theme}.svg" alt="">`,
    '    <div class="main-texture"></div>',
    '    <header class="wb-header">',
    `      <div class="wb-header-left"><span class="wb-icon-btn">${icon('PanelLeftClose', 16, 1.8)}</span><span class="wb-header-title">对话</span></div>`,
    `      <div class="wb-header-right"><span class="wb-header-pill">${icon('Coins', 13, 1.8)}<span>项目用量</span></span><span class="wb-header-rule"></span><span class="wb-header-pill">${icon('MessageSquarePlus', 14, 1.8)}<span>侧边提问</span></span></div>`,
    '    </header>',
    '    <div class="wb-body">',
    '      <div class="wb-hero">',
    `        <div class="hero-emblem">${icon('Sparkles', 23, 1.65)}</div>`,
    '        <h1 class="hero-title">开始渗透测试对话</h1>',
    '        <div class="hero-rule"><i></i></div>',
    '        <p class="hero-desc">输入授权目标和测试要求，Agent 会规划、执行并核对证据。</p>',
    '      </div>',
    '      <div class="composer-dock">',
    '        <div class="composer-wrap">',
    `          <div class="project-strip">${icon('Folder', 14, 1.8)}<b>云岭科技 · 授权评估</b><span class="chev">${icon('ChevronDown', 12, 1.9)}</span><span class="strip-usage">当前项目</span></div>`,
    '          <div class="composer-shell">',
    '            <div class="composer-placeholder">输入授权目标和测试要求…</div>',
    '            <div class="composer-footer">',
    `              <span class="composer-icon-btn">${icon('Plus', 16, 1.9)}</span>`,
    `              <span class="composer-icon-btn">${icon('SlidersHorizontal', 14, 1.8)}</span>`,
    '              <span class="composer-spacer"></span>',
    `              <span class="model-pill">${icon('BrainCircuit', 14, 1.8)}<span>选择模型</span>${icon('ChevronDown', 11, 1.9)}</span>`,
    `              <span class="composer-send">${icon('ArrowUp', 16, 2.05)}</span>`,
    '            </div>',
    '          </div>',
    '          <div class="composer-caption"><span>请仅测试已获得授权的目标</span><i></i><span>Enter 发送</span></div>',
    '        </div>',
    '      </div>',
    '    </div>',
    '  </section>',
    '</div>',
  ].join('\n');
}

function screenDocument(theme, screen) {
  const body = screen === 'dashboard'
    ? `${sidebar(theme, 'dashboard')}${dashboard(theme)}`
    : `${sidebar(theme, 'workbench')}${workbench(theme)}`;
  const modeName = theme === 'light' ? '宣纸' : '松烟';
  const screenName = screen === 'dashboard' ? ' · 仪表板' : ' · AI 工作台';
  const title = `青岚 · ${modeName}${screenName}`;
  return [
    '<!doctype html>',
    '<html lang="zh-CN">',
    '<head>',
    '<meta charset="utf-8">',
    '<meta name="viewport" content="width=1440, initial-scale=1">',
    `<title>${title}</title>`,
    '<link rel="stylesheet" href="../styles.css">',
    `<style>body { --noise-url: url("${noiseUrl}"); }</style>`,
    '</head>',
    `<body class="theme-${theme} screen-${screen}">`,
    '<div class="app">',
    body,
    '</div>',
    '</body>',
    '</html>',
  ].join('\n');
}

async function main() {
  await fs.mkdir(path.join(here, 'assets'), { recursive: true });
  await fs.mkdir(path.join(here, 'screens'), { recursive: true });
  await fs.mkdir(path.join(here, 'screenshots'), { recursive: true });
  await fs.writeFile(path.join(here, 'assets', 'landscape-light.svg'), landscape('light'));
  await fs.writeFile(path.join(here, 'assets', 'landscape-dark.svg'), landscape('dark'));

  for (const theme of ['light', 'dark']) {
    for (const screen of ['dashboard', 'workbench']) {
      const filename = `${theme}-${screen}.html`;
      await fs.writeFile(path.join(here, 'screens', filename), screenDocument(theme, screen));
      console.log(`wrote screens/${filename}`);
    }
  }
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
