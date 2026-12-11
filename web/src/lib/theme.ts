// Tema disimpan per browser. Tanpa pilihan = ikut sistem (lewat CSS media
// query, jadi tidak berkedip sebelum JavaScript jalan).
const KEY = 'issboard-theme'

export function applySavedTheme() {
  const saved = localStorage.getItem(KEY)
  if (saved === 'light' || saved === 'dark') document.documentElement.setAttribute('data-theme', saved)
}

export function isDark(): boolean {
  const cur = document.documentElement.getAttribute('data-theme')
  if (cur) return cur === 'dark'
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

export function toggleTheme(): boolean {
  const next = isDark() ? 'light' : 'dark'
  document.documentElement.setAttribute('data-theme', next)
  localStorage.setItem(KEY, next)
  return next === 'dark'
}
