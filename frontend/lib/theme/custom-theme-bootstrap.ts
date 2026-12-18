export const CUSTOM_THEME_CSS_STORAGE_KEY = 'hephaestus:appearance:custom-theme-css'

/**
 * Runs before hydration/paint so a cached custom theme does not flash the
 * default theme on reload. Keep this dependency-free: it is inlined into the
 * document body.
 */
export const CUSTOM_THEME_BOOTSTRAP_SCRIPT = [
  '(function(){try{',
  `var css=window.localStorage.getItem(${JSON.stringify(CUSTOM_THEME_CSS_STORAGE_KEY)});`,
  'if(!css){return;}',
  "var style=document.getElementById('hephaestus-custom-theme');",
  "if(!style){style=document.createElement('style');style.id='hephaestus-custom-theme';document.head.appendChild(style);}",
  'style.textContent=css;',
  "var raw=window.localStorage.getItem('hephaestus:appearance:custom-theme');",
  'if(raw){try{',
  'var cached=JSON.parse(raw);',
  'var background=cached&&cached.definition&&cached.definition.background;',
  "if(background&&(background.preset==='qinglan-mountain'||(background.preset==='custom'&&background.image))){",
  'document.documentElement.dataset.themeBackground=background.preset;',
  "document.documentElement.dataset.themeBackgroundIntensity=background.intensity==='quiet'?'quiet':'hero';",
  '}}catch(error){}}',
  '}catch(error){}})();',
].join('')
