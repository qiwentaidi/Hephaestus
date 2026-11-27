import { zh, type Locale } from './zh'

export type { Locale }

export type Language = 'zh' | 'en'

/**
 * 与首屏 SSR / hydration 绑定的默认语言：服务端渲染与第一次客户端渲染都用它，
 * 因此必须随主包静态引入，否则首屏文本会缺失或与 HTML 不一致。
 */
export const DEFAULT_LANGUAGE: Language = 'zh'

export const defaultLocale: Locale = zh

/**
 * 其余语言按需加载。语言包体积在数百 KB 量级，静态引入会把每一门语言都塞进
 * 所有路由的首屏 chunk；改成动态 import 后，只有真正切到该语言的会话才会下载它。
 * 新增语言时在下面补一个分支即可。
 */
export async function loadLocale(language: Language): Promise<Locale> {
  if (language === DEFAULT_LANGUAGE) {
    return defaultLocale
  }
  // 动态 import 让这门语言单独成 chunk，只有切到它时才会加载。
  const { en } = await import('./en')
  return en
}
