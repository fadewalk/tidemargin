import { defineConfig } from 'vitepress'

const repo = 'https://github.com/fadewalk/tidemargin'
const site = 'https://fadewalk.github.io/tidemargin/'

const zhTheme = {
  logo: '/logo.svg',
  siteTitle: 'TideMargin',
  search: { provider: 'local' },
  editLink: {
    pattern: `${repo}/edit/main/docs/:path`,
    text: '在 GitHub 编辑此页'
  },
  label: '简体中文',
  selectText: '选择语言',
  nav: [
    { text: '指南', link: '/getting-started', activeMatch: '^/(getting-started|deployment|security)' },
    { text: '架构', link: '/architecture', activeMatch: '^/(architecture|data-model|data-sources)' },
    { text: 'API', link: '/api' },
    { text: '路线图', link: '/roadmap' },
    { text: 'English', link: '/en/' },
    { text: 'GitHub', link: repo }
  ],
  sidebar: [
    {
      text: '开始',
      items: [
        { text: '概览', link: '/' },
        { text: '快速开始', link: '/getting-started' },
        { text: '部署', link: '/deployment' }
      ]
    },
    {
      text: '理解',
      items: [
        { text: '产品定位', link: '/positioning' },
        { text: '架构', link: '/architecture' },
        { text: '数据模型', link: '/data-model' },
        { text: '数据源', link: '/data-sources' }
      ]
    },
    {
      text: '使用',
      items: [
        { text: 'CMDB 接入', link: '/cmdb-integration' },
        { text: 'API', link: '/api' },
        { text: '身份与权限', link: '/security' }
      ]
    },
    {
      text: '项目',
      items: [
        { text: '路线图', link: '/roadmap' },
        { text: '更新日志', link: `${repo}/blob/main/CHANGELOG.md` }
      ]
    }
  ],
  outline: { level: [2, 3], label: '本页目录' },
  docFooter: { prev: '上一页', next: '下一页' },
  lastUpdated: { text: '最后更新' },
  sidebarMenuLabel: '菜单',
  returnToTopLabel: '回到顶部',
  darkModeSwitchLabel: '外观',
  lightModeSwitchTitle: '切换到浅色',
  darkModeSwitchTitle: '切换到深色',
  footer: {
    message: '以 Apache-2.0 许可证开源。',
    copyright: 'Copyright © 2026 TideMargin contributors'
  }
}

const enTheme = {
  logo: '/logo.svg',
  siteTitle: 'TideMargin',
  search: { provider: 'local' },
  editLink: {
    pattern: `${repo}/edit/main/docs/:path`,
    text: 'Edit this page on GitHub'
  },
  label: 'English',
  selectText: 'Languages',
  nav: [
    { text: 'Guide', link: '/en/getting-started', activeMatch: '^/en/(getting-started|deployment|security)' },
    { text: 'Architecture', link: '/en/architecture', activeMatch: '^/en/(architecture|data-model|data-sources)' },
    { text: 'API', link: '/en/api' },
    { text: 'Roadmap', link: '/en/roadmap' },
    { text: '简体中文', link: '/' },
    { text: 'GitHub', link: repo }
  ],
  sidebar: [
    {
      text: 'Start',
      items: [
        { text: 'Overview', link: '/en/' },
        { text: 'Getting started', link: '/en/getting-started' },
        { text: 'Deployment', link: '/en/deployment' }
      ]
    },
    {
      text: 'Understand',
      items: [
        { text: 'Architecture', link: '/en/architecture' },
        { text: 'Data sources', link: '/en/data-sources' }
      ]
    },
    {
      text: 'Operate',
      items: [
        { text: 'CMDB integration', link: '/en/cmdb-integration' },
        { text: 'API', link: '/en/api' },
        { text: 'Identity and access', link: '/en/security' }
      ]
    },
    {
      text: 'Project',
      items: [
        { text: 'Roadmap', link: '/en/roadmap' },
        { text: 'Changelog', link: `${repo}/blob/main/CHANGELOG.md` }
      ]
    }
  ],
  outline: { level: [2, 3], label: 'On this page' },
  docFooter: { prev: 'Previous', next: 'Next' },
  lastUpdated: { text: 'Last updated' },
  sidebarMenuLabel: 'Menu',
  returnToTopLabel: 'Return to top',
  darkModeSwitchLabel: 'Appearance',
  lightModeSwitchTitle: 'Switch to light',
  darkModeSwitchTitle: 'Switch to dark',
  footer: {
    message: 'Open source under the Apache-2.0 license.',
    copyright: 'Copyright © 2026 TideMargin contributors'
  }
}

export default defineConfig({
  title: 'TideMargin',
  titleTemplate: ':title — TideMargin',
  base: '/tidemargin/',
  lastUpdated: true,
  sitemap: { hostname: site },
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/tidemargin/logo.svg' }],
    ['meta', { name: 'theme-color', content: '#f5f3ed' }],
    ['script', {}, "try{if(!localStorage.getItem('vitepress-theme-appearance'))localStorage.setItem('vitepress-theme-appearance','light')}catch(e){}"],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:site_name', content: 'TideMargin' }],
    ['meta', { property: 'og:title', content: 'TideMargin — 容量评审，不是容量大盘' }],
    ['meta', { property: 'og:description', content: '统一水位、余量天数、证据链与审批闭环。' }],
    ['meta', { property: 'og:image', content: `${site}architecture-light.svg` }],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }]
  ],
  locales: {
    root: { label: '简体中文', lang: 'zh-CN', themeConfig: zhTheme },
    en: { label: 'English', lang: 'en-US', link: '/en/', themeConfig: enTheme }
  },
  themeConfig: zhTheme
})
