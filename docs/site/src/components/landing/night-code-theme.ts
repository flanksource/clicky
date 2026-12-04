// Shiki theme for code on the landing page, built from the night tokens so every
// token colour is a contrast-checked pair on night-card (#151b33):
// text 16.23, muted 6.62, subtle 4.88, purple 6.24, green 9.75, orange 7.50
// (measured with the flanksource-website skill's scripts/contrast.mjs).
export const nightCodeTheme = {
  name: 'clicky-night',
  type: 'dark' as const,
  colors: {
    'editor.background': '#151b33',
    'editor.foreground': '#94a3b8',
  },
  tokenColors: [
    { scope: ['comment', 'punctuation.definition.comment'], settings: { foreground: '#7c8aa5', fontStyle: 'italic' } },
    { scope: ['keyword', 'storage.modifier', 'keyword.operator'], settings: { foreground: '#a78bfa' } },
    { scope: ['string', 'string.quoted', 'punctuation.definition.string'], settings: { foreground: '#4ade80' } },
    { scope: ['entity.name.function', 'support.function', 'variable.function', 'meta.function-call'], settings: { foreground: '#f8fafc' } },
    { scope: ['entity.name.type', 'support.type', 'storage.type', 'entity.name.package'], settings: { foreground: '#fb923c' } },
    { scope: ['constant.numeric', 'constant.language'], settings: { foreground: '#fb923c' } },
  ],
};
