import { LogOut, Menu, Moon, PanelLeft, Server, Sun, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { IconButton } from '@/components/IconButton'
import { cn, verLabel, verTitle } from '@/lib/format'
import { isDark, toggleTheme } from '@/lib/theme'
import { LangButton } from '@/components/LangButton'
import type { BuildInfo, Level } from '@/lib/types'
import { tr } from '@/lib/i18n'

/* Shell halaman kelola:
     <768px     top bar menempel (☰ + judul bagian) + laci dari kiri berisi
                semua bagian. Bukan tab bawah: 10 bagian tidak muat di 5 tab,
                dan bar bawah yang fixed ikut tergeser saat bar alamat
                peramban HP muncul-hilang ketika menggulir.
     768–1279   sidebar rail (ikon saja), bisa dibuka lewat tombol
     ≥1280      sidebar terbuka
   Dibuat sendiri (bukan komponen sidebar shadcn yang butuh Radix): cukup
   <aside> + <a href="#…">, tanpa gaya sisipan (CSP), tanpa pustaka tambahan. */

export interface NavItem {
  id: string
  title: string
  icon: React.ComponentType<{ className?: string; 'aria-hidden'?: boolean }>
  group: string
}

export type NavBadges = Map<string, { n: number; level: Level }>

function useMediaQuery(q: string) {
  const [m, setM] = useState(() => window.matchMedia(q).matches)
  useEffect(() => {
    const mq = window.matchMedia(q)
    const on = () => setM(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [q])
  return m
}

function NavBadge({ b, collapsed }: { b?: { n: number; level: Level }; collapsed?: boolean }) {
  if (!b?.n) return null
  // text-card: putih di tema terang, gelap di tema gelap — terbaca di atas warn/crit keduanya.
  const tone = b.level === 'crit' ? 'bg-crit text-card' : 'bg-warn text-card'
  if (collapsed)
    return (
      <span aria-hidden className={cn('absolute right-1 top-1 size-2 rounded-full ring-2 ring-card', b.level === 'crit' ? 'bg-crit' : 'bg-warn')} />
    )
  return (
    <span className={cn('ml-auto rounded-md px-1.5 text-xs font-semibold tabular-nums leading-5', tone)} aria-label={tr(`${b.n} temuan`, `${b.n} findings`)}>
      {b.n}
    </span>
  )
}

export function AdminShell({
  items,
  cur,
  badges,
  user,
  host,
  demo,
  build,
  updated,
  wide: wideMain,
  onLogout,
  children,
}: {
  items: NavItem[]
  cur: string
  badges: NavBadges
  user?: string
  host?: string
  demo?: boolean
  build?: BuildInfo
  updated?: string
  /** bagian yang butuh lebar penuh (Dashboard: grid 4 kolom) */
  wide?: boolean
  onLogout: () => void
  children: React.ReactNode
}) {
  const wide = useMediaQuery('(min-width: 1280px)')
  const [open, setOpen] = useState(wide)
  // ikuti breakpoint saat lebar berubah (rotasi tablet, resize)
  const [prevWide, setPrevWide] = useState(wide)
  if (wide !== prevWide) {
    setPrevWide(wide)
    setOpen(wide)
  }
  const [dark, setDark] = useState(isDark)
  const themeLabel = dark ? tr('Pakai tema terang', 'Use light theme') : tr('Pakai tema gelap', 'Use dark theme')
  const curItem = items.find((i) => i.id === cur)
  const drawer = useRef<HTMLDialogElement>(null)
  // Titik di ☰: ada temuan di bagian mana pun (tingkat terburuk).
  const worst: Level | undefined = [...badges.values()].reduce<Level | undefined>(
    (w, b) => (!b.n ? w : w === 'crit' || b.level === 'crit' ? 'crit' : 'warn'),
    undefined,
  )
  // Laci ditutup begitu bagian berganti (tautan di dalamnya mengubah hash).
  useEffect(() => drawer.current?.close(), [cur])

  return (
    <div className="flex min-h-svh">
      {/* ---------- sidebar (tablet/desktop) ---------- */}
      <aside
        className={cn(
          'sticky top-0 hidden h-svh shrink-0 flex-col border-r bg-card transition-[width] duration-200 ease-out md:flex',
          open ? 'w-64' : 'w-14',
        )}
        data-state={open ? 'open' : 'collapsed'}
      >
        <div className="p-2">
          <a href="#dashboard" title={open ? undefined : 'issboard — dashboard'} className="flex h-12 items-center gap-2 rounded-md p-2 hover:bg-accent">
            <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <Server className="size-4" aria-hidden />
            </span>
            {open ? (
              <span className="grid min-w-0 flex-1 leading-tight">
                <span className="flex min-w-0 items-baseline gap-1.5">
                  <span className="text-sm font-semibold">issboard</span>
                  {build ? (
                    <span className="truncate font-mono text-xs text-muted-foreground" title={verTitle(build)}>
                      {verLabel(build.version)}
                    </span>
                  ) : null}
                </span>
                <span className="truncate font-mono text-xs text-muted-foreground">{host || tr('Kelola host', 'Manage host')}</span>
              </span>
            ) : null}
          </a>
        </div>

        <nav aria-label={tr('Bagian kelola', 'Admin sections')} className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden">
          <NavGroups items={items} cur={cur} badges={badges} open={open} />
        </nav>

        <div className="grid gap-1 border-t p-2">
          <button
            type="button"
            onClick={onLogout}
            title={open ? undefined : tr('Keluar', 'Log out')}
            className="flex h-8 items-center gap-2 rounded-md px-2 text-left text-sm text-foreground/80 hover:bg-accent hover:text-foreground [&>svg]:size-4 [&>svg]:shrink-0"
          >
            <LogOut aria-hidden />
            {open ? <span>{tr('Keluar', 'Log out')}</span> : <span className="sr-only">{tr('Keluar', 'Log out')}</span>}
          </button>
          {open && user ? (
            <p className="truncate px-2 pt-1 text-xs text-muted-foreground">
              {tr('Masuk sebagai', 'Signed in as')} <span className="font-medium text-foreground">{user}</span>
            </p>
          ) : null}
          {open ? <BuildLine b={build} className="px-2" /> : null}
        </div>
      </aside>

      {/* ---------- isi ---------- */}
      <div className="flex min-w-0 flex-1 flex-col bg-muted/40">
        <header className="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur supports-[backdrop-filter]:bg-background/80">
          {/* HP: ☰ membuka laci semua bagian; judul = bagian yang sedang dibuka */}
          <span className="relative -ml-2 md:hidden">
            <IconButton
              label={tr('Buka menu kelola', 'Open admin menu')}
              onClick={() => {
                drawer.current?.showModal()
                // Fokus ke bagian yang sedang dibuka, bukan tombol tutup (yang tooltip-nya langsung muncul).
                drawer.current?.querySelector<HTMLElement>('[aria-current="page"]')?.focus()
              }}
            >
              <Menu />
            </IconButton>
            {worst ? (
              <span
                aria-hidden
                className={cn(
                  'pointer-events-none absolute right-1.5 top-1.5 size-2 rounded-full ring-2 ring-background',
                  worst === 'crit' ? 'bg-crit' : 'bg-warn',
                )}
              />
            ) : null}
          </span>
          <span className="min-w-0 truncate text-base font-semibold md:hidden">{curItem?.title ?? tr('Kelola', 'Manage')}</span>
          {/* tablet/desktop */}
          <span className="-ml-2 hidden md:inline-flex">
            <IconButton label={open ? tr('Ciutkan sidebar', 'Collapse sidebar') : tr('Buka sidebar', 'Expand sidebar')} onClick={() => setOpen(!open)}>
              <PanelLeft />
            </IconButton>
          </span>
          <span className="mx-1 hidden h-4 w-px bg-border md:block" aria-hidden />
          <span className="hidden min-w-0 truncate text-sm text-muted-foreground md:block">
            {tr('Kelola', 'Manage')}
            {curItem ? <span className="text-foreground"> / {curItem.title}</span> : null}
          </span>
          {demo ? (
            <Badge variant="warn" className="shrink-0">
              {tr('data palsu', 'fake data')}
            </Badge>
          ) : null}
          <div className="ml-auto flex items-center gap-1">
            {updated ? (
              <span className="hidden text-sm text-muted-foreground lg:inline" aria-live="polite">
                {updated}
              </span>
            ) : null}
            <LangButton />
            <IconButton label={themeLabel} onClick={() => setDark(toggleTheme())}>
              {dark ? <Sun /> : <Moon />}
            </IconButton>
            <span className="md:hidden">
              <IconButton label={tr('Keluar', 'Log out')} onClick={onLogout}>
                <LogOut />
              </IconButton>
            </span>
          </div>
        </header>
        <main
          className={cn(
            'mx-auto w-full flex-1 px-4 pb-[calc(2.5rem+env(safe-area-inset-bottom))] pt-5 md:px-6 md:pb-10 md:pt-6',
            wideMain ? 'max-w-[1440px]' : 'max-w-[1100px]',
          )}
        >
          {children}
        </main>
      </div>

      <Drawer refEl={drawer} items={items} cur={cur} badges={badges} host={host} user={user} build={build} />
    </div>
  )
}

/* Daftar bagian per grup — dipakai sidebar (bisa ciut jadi ikon) dan laci HP. */
function NavGroups({ items, cur, badges, open, big }: { items: NavItem[]; cur: string; badges: NavBadges; open: boolean; big?: boolean }) {
  const groups = [...new Set(items.map((i) => i.group))]
  return (
    <>
      {groups.map((g) => (
        <div key={g} className="p-2">
          {open ? (
            <p className="flex h-8 items-center px-2 text-xs font-medium text-muted-foreground">{g}</p>
          ) : (
            <div className="mx-2 my-1 h-px bg-border" aria-hidden />
          )}
          <ul className="grid gap-1">
            {items
              .filter((i) => i.group === g)
              .map((i) => {
                const active = i.id === cur
                return (
                  <li key={i.id} className="relative">
                    <a
                      href={'#' + i.id}
                      aria-current={active ? 'page' : undefined}
                      title={open ? undefined : i.title}
                      className={cn(
                        'flex items-center gap-2 rounded-md px-2 text-sm text-foreground/80 outline-none hover:bg-accent hover:text-foreground [&>svg]:size-4 [&>svg]:shrink-0',
                        big ? 'h-10 gap-3' : 'h-8',
                        active && 'bg-accent font-medium text-foreground',
                      )}
                    >
                      <i.icon aria-hidden />
                      {open ? <span className="truncate">{i.title}</span> : <span className="sr-only">{i.title}</span>}
                      <NavBadge b={badges.get(i.id)} collapsed={!open} />
                    </a>
                  </li>
                )
              })}
          </ul>
        </div>
      ))}
    </>
  )
}

/* ---------- laci (HP) ----------
   <dialog> bawaan: fokus terkurung, Esc menutup, latar belakang tidak bisa
   digulir. Ketuk di luar panel = tutup. */
function Drawer({
  refEl,
  items,
  cur,
  badges,
  host,
  user,
  build,
}: {
  refEl: React.RefObject<HTMLDialogElement | null>
  items: NavItem[]
  cur: string
  badges: NavBadges
  host?: string
  user?: string
  build?: BuildInfo
}) {
  const close = () => refEl.current?.close()
  return (
    <dialog
      ref={refEl}
      aria-label={tr('Menu kelola', 'Admin menu')}
      className="fixed inset-y-0 left-0 m-0 h-dvh max-h-none w-72 max-w-[85vw] border-r bg-card p-0 text-card-foreground backdrop:bg-black/40 md:hidden"
      onClick={(e) => {
        if (e.target === e.currentTarget) close()
      }}
    >
      <div className="flex h-full flex-col pb-[env(safe-area-inset-bottom)] pt-[env(safe-area-inset-top)]">
        <div className="flex items-center gap-2 border-b py-1.5 pl-4 pr-2">
          <span className="grid min-w-0 flex-1 leading-tight">
            <span className="truncate text-sm font-semibold">issboard · {tr('kelola', 'manage')}</span>
            <span className="truncate font-mono text-xs text-muted-foreground">{host || 'host'}</span>
          </span>
          <IconButton label={tr('Tutup menu', 'Close menu')} onClick={close}>
            <X />
          </IconButton>
        </div>
        <nav aria-label={tr('Bagian kelola', 'Admin sections')} className="min-h-0 flex-1 overflow-y-auto">
          <NavGroups items={items} cur={cur} badges={badges} open big />
        </nav>
        {/* Dashboard ada di daftar bagian; Keluar di bar atas. */}
        <div className="border-t px-4 py-3">
          {user ? (
            <p className="truncate text-xs text-muted-foreground">
              {tr('Masuk sebagai', 'Signed in as')} <span className="font-medium text-foreground">{user}</span>
            </p>
          ) : null}
          <BuildLine b={build} />
        </div>
      </div>
    </dialog>
  )
}

/* Versi lengkap di kaki sidebar/laci: versi · commit. Tooltip = waktu build. */
function BuildLine({ b, className }: { b?: BuildInfo; className?: string }) {
  if (!b) return null
  return (
    <p className={cn('truncate font-mono text-[11px] text-muted-foreground/80', className)} title={verTitle(b)}>
      issboard {verLabel(b.version)}
      {b.commit ? ` · ${b.commit.slice(0, 7)}${b.dirty ? '+' : ''}` : null}
    </p>
  )
}
