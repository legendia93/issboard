// Bahasa tampilan: Indonesia atau Inggris. Disimpan per browser; tanpa
// pilihan, ikut bahasa browser (id* → Indonesia, lainnya → Inggris).
//
// Teks ditulis berpasangan di tempat dipakainya: tr('Muat ulang', 'Reload').
// Tidak ada kamus terpisah yang bisa ketinggalan dari kodenya, dan tr juga
// menerima JSX untuk kalimat yang memuat tautan atau tebal. Ganti bahasa =
// muat ulang halaman, jadi tidak ada state bahasa yang harus diteruskan.
const KEY = 'issboard-lang'

export type Lang = 'id' | 'en'

function detect(): Lang {
  try {
    const s = localStorage.getItem(KEY)
    if (s === 'id' || s === 'en') return s
  } catch {
    /* penyimpanan diblokir: ikut browser */
  }
  return (navigator.language || 'id').toLowerCase().startsWith('id') ? 'id' : 'en'
}

export const lang: Lang = detect()
export const isEN = lang === 'en'

export function tr<T>(id: T, en: T): T {
  return isEN ? en : id
}

export function setLang(l: Lang) {
  localStorage.setItem(KEY, l)
  location.reload()
}

document.documentElement.lang = lang
