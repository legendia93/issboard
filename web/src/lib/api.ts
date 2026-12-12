import { useEffect, useRef, useState } from 'react'

// Semua path RELATIF (tanpa garis miring di depan): issboard boleh dipasang
// di belakang reverse proxy di subpath.
export async function getJSON<T>(path: string): Promise<T> {
  const r = await fetch(path, { cache: 'no-store' })
  if (!r.ok) {
    const b = await r.json().catch(() => null)
    throw new Error((b && b.error) || `server issboard menjawab galat ${r.status}; coba muat ulang halaman`)
  }
  return r.json() as Promise<T>
}

export interface ActResult {
  ok: boolean
  status: number
  error?: string
  output?: string
  /** 403 + sudo: aksi kelas S — kata sandi harus diketik ulang dulu. */
  sudo?: boolean
  /** TOTP menyala dan kodenya salah/kosong. */
  totp?: boolean
}

export async function postJSON(path: string, body: unknown, csrf?: string): Promise<ActResult> {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf || '' },
    body: body === null || body === undefined ? '' : JSON.stringify(body),
  })
  const b = await r.json().catch(() => ({ ok: false, error: `server issboard menjawab galat ${r.status}` }))
  return { ...b, ok: !!b.ok, status: r.status }
}

/* Menjalankan fn sekarang, lalu tiap `ms`. Tab latar tidak meminta apa pun:
   polling di sana hanya menahan proses tetap hidup dan menunda idle-exit tanpa
   ada yang melihat. Saat tab terlihat lagi, segarkan segera. */
export function usePoll(fn: () => void | Promise<void>, ms: number, enabled = true) {
  const ref = useRef(fn)
  ref.current = fn
  useEffect(() => {
    if (!enabled) return
    const run = () => {
      if (!document.hidden) void ref.current()
    }
    run()
    const id = window.setInterval(run, ms)
    const onVis = () => {
      if (document.visibilityState === 'visible') run()
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      window.clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [ms, enabled])
}

/* Detik berjalan, supaya "diperbarui 12 dtk lalu" ikut bergerak tanpa
   menunggu polling berikutnya. */
export function useNow(ms = 5000) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), ms)
    return () => window.clearInterval(id)
  }, [ms])
  return now
}

export function useLocal<T extends string>(key: string, initial: T, allowed: readonly T[]) {
  const [v, setV] = useState<T>(() => {
    const s = localStorage.getItem(key) as T | null
    return s && allowed.includes(s) ? s : initial
  })
  const set = (n: T) => {
    localStorage.setItem(key, n)
    setV(n)
  }
  return [v, set] as const
}
