import { resolve } from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// Dua halaman, dua entri: dashboard (baca saja) dan kelola (di balik login).
// Hasilnya di dist/, di-embed ke binary Go (main.go) dan IKUT di-commit, supaya
// `go build` di host tetap tanpa Node — Node hanya dibutuhkan di mesin build.
//
// base './': issboard menyajikan halaman lewat path relatif (api/v1/…), dan
// boleh dipasang di belakang reverse proxy di subpath.
export default defineConfig({
  base: './',
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': resolve(import.meta.dirname, 'src') } },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    // CSP default-src 'self' memblokir data: URI — aset sekecil apa pun tetap jadi berkas.
    assetsInlineLimit: 0,
    // Polyfill modulepreload tidak dibutuhkan browser yang didukung, dan
    // menghapusnya berarti tidak ada kode yang menyuntik <link> sendiri.
    modulePreload: { polyfill: false },
    rollupOptions: {
      input: {
        index: resolve(import.meta.dirname, 'index.html'),
        admin: resolve(import.meta.dirname, 'admin.html'),
      },
    },
  },
  // `npm run dev`: API diteruskan ke issboard yang jalan lokal
  // (mis. `go run . -demo -config dev.local.yaml`).
  server: {
    proxy: { '/api': process.env.ISSBOARD_API || 'http://127.0.0.1:9955' },
  },
})
