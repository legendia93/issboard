import { CircleCheck, CircleX, X } from 'lucide-react'
import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input, Label } from '@/components/ui/form'
import { postJSON } from '@/lib/api'
import { cn } from '@/lib/format'
import type { Manage, Session, Status } from '@/lib/types'
import { tr } from '@/lib/i18n'

export interface ConfirmOpts {
  title: string
  text: string
  /** Nama yang harus diketik untuk aksi yang tidak bisa dibatalkan. */
  typeName?: string
  okLabel: string
  danger?: boolean
}

export interface HistoryItem {
  ok: boolean
  key: string
  text: string
  at: Date
}

interface Ctx {
  status: Status | null
  session: Session
  manage: Manage | null
  busy: Set<string>
  history: HistoryItem[]
  /** Satu jalan untuk semua aksi: konfirmasi → POST ber-CSRF → catat → segarkan. */
  act: (key: string, path: string, body: unknown, confirm?: ConfirmOpts, onOut?: (out: string) => void) => Promise<boolean>
  note: (ok: boolean, key: string, text: string) => void
  /** Alasan tombol aksi mati; '' = boleh. root = lewat helper. */
  why: (root?: boolean) => string
  /** Untuk form: tombol kirim tidak pernah dimatikan; bila aksi belum boleh, catat alasannya dan berhenti. */
  guard: (key: string, root?: boolean) => boolean
  refresh: () => Promise<void>
}

export const AdminCtx = createContext<Ctx>(null!)
export const useAdmin = () => useContext(AdminCtx)

/* ---------- konfirmasi ----------
   Tidak ada aksi tanpa konfirmasi yang menyebut AKIBATNYA, bukan cuma
   "yakin?". Yang tak bisa dibatalkan harus mengetik namanya. <dialog> asli:
   fokus terkurung dan Esc menutup tanpa pustaka (CSP melarang gaya sisipan). */
export function useConfirm() {
  const [opts, setOpts] = useState<ConfirmOpts | null>(null)
  const resolver = useRef<(ok: boolean) => void>(() => {})
  const ask = useCallback(
    (o: ConfirmOpts) =>
      new Promise<boolean>((res) => {
        resolver.current = res
        setOpts(o)
      }),
    [],
  )
  const close = (ok: boolean) => {
    resolver.current(ok)
    setOpts(null)
  }
  return { ask, dialog: <ConfirmDialog opts={opts} onClose={close} /> }
}

function ConfirmDialog({ opts, onClose }: { opts: ConfirmOpts | null; onClose: (ok: boolean) => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [typed, setTyped] = useState('')
  const [miss, setMiss] = useState(false)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (opts && !d.open) {
      setTyped('')
      setMiss(false)
      d.showModal()
    } else if (!opts && d.open) d.close()
  }, [opts])
  const blocked = !!opts?.typeName && typed !== opts.typeName
  return (
    <dialog
      ref={ref}
      aria-labelledby="confirm-title"
      onCancel={(e) => {
        e.preventDefault()
        onClose(false)
      }}
      className="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-xl border bg-card p-0 text-card-foreground shadow-[0_4px_16px_rgb(0_0_0/0.07)]"
    >
      {opts ? (
        <form
          method="dialog"
          className="grid gap-4 p-4 md:p-5"
          onSubmit={(e) => {
            e.preventDefault()
            if (blocked) setMiss(true)
            else onClose(true)
          }}
        >
          <h2 id="confirm-title" className="text-lg font-semibold">
            {opts.title}
          </h2>
          <p className="whitespace-pre-line break-words text-sm text-muted-foreground">{opts.text}</p>
          {opts.typeName ? (
            <div className="grid gap-2">
              <Label htmlFor="confirm-input">
                {tr('Ketik', 'Type')} <b className="font-mono">{opts.typeName}</b> {tr('untuk melanjutkan', 'to continue')}
              </Label>
              <Input
                id="confirm-input"
                autoFocus
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                value={typed}
                aria-invalid={miss || undefined}
                aria-describedby={miss ? 'confirm-miss' : undefined}
                onChange={(e) => {
                  setTyped(e.target.value)
                  setMiss(false)
                }}
              />
              {miss ? (
                <p id="confirm-miss" className="text-sm text-crit">
                  {tr(
                    `Nama belum sama. Ketik persis ${opts.typeName} supaya penghapusan tidak salah sasaran.`,
                    `The name doesn't match yet. Type exactly ${opts.typeName} so nothing wrong gets deleted.`,
                  )}
                </p>
              ) : null}
            </div>
          ) : null}
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button variant="outline" onClick={() => onClose(false)}>
              {tr('Batal', 'Cancel')}
            </Button>
            <Button type="submit" variant={opts.danger ? 'destructive' : 'default'} autoFocus={!opts.typeName}>
              {opts.okLabel}
            </Button>
          </div>
        </form>
      ) : null}
    </dialog>
  )
}

/* ---------- sudo ----------
   Aksi yang tidak bisa dibatalkan atau setara root (pasang ZFS, buat/hapus
   pool, kosongkan disk) meminta kata sandi diketik ulang; izinnya berlaku
   10 menit. Server yang memutuskan (403 + sudo), dialog ini hanya menjawab. */
export function useSudo(csrf: () => string, totp: () => boolean = () => false) {
  const [open, setOpen] = useState(false)
  const resolver = useRef<(ok: boolean) => void>(() => {})
  const ask = useCallback(
    () =>
      new Promise<boolean>((res) => {
        resolver.current = res
        setOpen(true)
      }),
    [],
  )
  const close = (ok: boolean) => {
    resolver.current(ok)
    setOpen(false)
  }
  return { askSudo: ask, sudoDialog: <SudoDialog open={open} csrf={csrf} totp={totp()} onClose={close} /> }
}

function SudoDialog({ open, csrf, totp, onClose }: { open: boolean; csrf: () => string; totp: boolean; onClose: (ok: boolean) => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [pw, setPw] = useState('')
  const [code, setCode] = useState('')
  // Kolom kode juga muncul kalau server menjawab "perlu kode" — sesi di
  // halaman bisa belum tahu TOTP baru saja dinyalakan.
  const [askCode, setAskCode] = useState(false)
  const [err, setErr] = useState('')
  const [sending, setSending] = useState(false)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) {
      setPw('')
      setCode('')
      setErr('')
      d.showModal()
    } else if (!open && d.open) d.close()
  }, [open])
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!pw || sending) return
    setSending(true)
    try {
      const r = await postJSON('api/v1/sudo', { password: pw, code }, csrf())
      if (r.ok) onClose(true)
      else {
        setErr(r.error || tr('gagal', 'failed'))
        setCode('')
        if (r.totp) setAskCode(true)
        else setPw('')
      }
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setSending(false)
    }
  }
  return (
    <dialog
      ref={ref}
      aria-labelledby="sudo-title"
      onCancel={(e) => {
        e.preventDefault()
        onClose(false)
      }}
      className="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-xl border bg-card p-0 text-card-foreground shadow-[0_4px_16px_rgb(0_0_0/0.07)]"
    >
      {open ? (
        <form className="grid gap-4 p-4 md:p-5" onSubmit={submit}>
          <h2 id="sudo-title" className="text-lg font-semibold">
            {tr('Ketik ulang kata sandi', 'Re-enter your password')}
          </h2>
          <p className="text-sm text-muted-foreground">{tr('Aksi ini mengubah disk atau sistem. Setelah ini, aksi sejenis tidak bertanya lagi selama 10 menit.', "This action changes disks or the system. After this, similar actions won't ask again for 10 minutes.")}</p>
          <div className="grid gap-2">
            <Label htmlFor="sudo-pw">{tr('Kata sandi issboard', 'issboard password')}</Label>
            <Input
              id="sudo-pw"
              type="password"
              autoFocus
              autoComplete="current-password"
              value={pw}
              aria-invalid={!!err || undefined}
              aria-describedby={err ? 'sudo-err' : undefined}
              onChange={(e) => {
                setPw(e.target.value)
                setErr('')
              }}
            />
            {totp || askCode ? (
              <>
                <Label htmlFor="sudo-code" className="mt-2">
                  {tr('Kode 6 digit', '6-digit code')}
                </Label>
                <Input
                  id="sudo-code"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  maxLength={7}
                  className="font-mono tracking-widest"
                  value={code}
                  onChange={(e) => {
                    setCode(e.target.value)
                    setErr('')
                  }}
                />
              </>
            ) : null}
            {err ? (
              <p id="sudo-err" className="text-sm text-crit">
                {err}
              </p>
            ) : null}
          </div>
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button variant="outline" onClick={() => onClose(false)}>
              {tr('Batal', 'Cancel')}
            </Button>
            <Button type="submit" aria-busy={sending || undefined}>
              {tr('Lanjutkan', 'Continue')}
            </Button>
          </div>
        </form>
      ) : null}
    </dialog>
  )
}

/* ---------- toast ----------
   Hasil aksi terakhir, selalu terlihat di bagian mana pun. Kegagalan tinggal
   lebih lama: pesannya yang menjelaskan apa yang harus dilakukan. */
interface Toast extends HistoryItem {
  id: number
}

export function useToasts() {
  const [toasts, setToasts] = useState<Toast[]>([])
  const seq = useRef(0)
  const remove = (id: number) => setToasts((t) => t.filter((x) => x.id !== id))
  const push = useCallback((item: HistoryItem) => {
    const id = ++seq.current
    setToasts((t) => [{ ...item, id }, ...t].slice(0, 3))
    window.setTimeout(() => remove(id), item.ok ? 6000 : 20000)
  }, [])
  const view = (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-0 bottom-0 z-50 flex flex-col items-center gap-2 p-4 sm:items-end"
    >
      {toasts.map((t) => (
        <div
          key={t.id}
          className={cn(
            'pointer-events-auto flex w-full max-w-sm items-start gap-3 rounded-lg border bg-card p-3 text-sm shadow-[0_4px_16px_rgb(0_0_0/0.07)]',
            !t.ok && 'border-crit/50',
          )}
        >
          {t.ok ? (
            <CircleCheck className="mt-0.5 size-4 shrink-0 text-ok" aria-hidden />
          ) : (
            <CircleX className="mt-0.5 size-4 shrink-0 text-crit" aria-hidden />
          )}
          <div className="min-w-0 flex-1">
            <p className="font-medium">{t.ok ? tr('Berhasil', 'Done') : tr('Gagal', 'Failed')}: <span className="font-mono text-sm">{t.key}</span></p>
            <p className="whitespace-pre-line break-words text-sm text-muted-foreground">{t.text}</p>
          </div>
          <Button variant="ghost" size="icon" className="-m-2" aria-label={tr('Tutup pesan', 'Close message')} onClick={() => remove(t.id)}>
            <X />
          </Button>
        </div>
      ))}
    </div>
  )
  return { push, view }
}

/* Membangun fungsi act() untuk konteks. */
export function makeAct(
  session: Session,
  busy: Set<string>,
  setBusy: (f: (b: Set<string>) => Set<string>) => void,
  ask: (o: ConfirmOpts) => Promise<boolean>,
  note: (ok: boolean, key: string, text: string) => void,
  after: (status: number) => Promise<void>,
  askSudo: () => Promise<boolean>,
) {
  /* onOut: keluaran diserahkan ke pemanggil dan TIDAK ditampilkan di toast
     maupun riwayat — untuk isi rahasia seperti .env stack. */
  return async (key: string, path: string, body: unknown, confirm?: ConfirmOpts, onOut?: (out: string) => void) => {
    if (busy.has(key)) return false
    if (confirm && !(await ask(confirm))) return false
    setBusy((b) => new Set(b).add(key))
    let ok = false
    let status = 0
    try {
      let r = await postJSON(path, body, session.csrf)
      // Satu kali saja: kata sandi benar → ulangi aksinya; batal → berhenti diam.
      if (r.status === 403 && r.sudo) {
        if (!(await askSudo())) return false
        r = await postJSON(path, body, session.csrf)
      }
      status = r.status
      const out = (r.output || '').trim()
      ok = r.ok
      if (ok && onOut) {
        onOut(r.output || '')
        note(ok, key, tr('Selesai.', 'Done.'))
      } else note(ok, key, ok ? out || tr('Selesai.', 'Done.') : `${r.error}${out ? ' — ' + out : ''}`)
    } catch (e) {
      note(false, key, (e as Error).message)
    } finally {
      setBusy((b) => {
        const n = new Set(b)
        n.delete(key)
        return n
      })
      await after(status)
    }
    return ok
  }
}
