import { Ellipsis, LayoutDashboard, LogOut, Moon, PanelLeft, Server, Sun, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { IconButton } from '@/components/IconButton'
import { cn } from '@/lib/format'
import { isDark, toggleTheme } from '@/lib/theme'
import type { Level } from '@/lib/types'

/* Shell halaman kelola — pola sama dengan panel master app utama:
     <768px     top bar + tab bawah (4 bagian utama + "Lainnya")
     768–1279   sidebar rail (ikon saja), bisa dibuka lewat tombol
     ≥1280      sidebar terbuka
   Dibuat sendiri (bukan komponen sidebar shadcn yang butuh Radix): cukup
   <aside> + <a href="#…">, tanpa gaya sisipan (CSP), tanpa pustaka tambahan. */

export interface NavItem {
  id: string
  title: string
  short?: string
  icon: React.ComponentType<{ className?: string; 'aria-hidden'?: boolean }>
  group: string
  primary?: boolean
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
    return <span aria-hidden className={cn('absolute right-1 top-1 size-2 rounded-full ring-2 ring-card', b.level === 'crit' ? 'bg-crit' : 'bg-warn')} />
  return (
    <span className={cn('ml-auto rounded-md px-1.5 text-xs font-semibold tabular-nums leading-5', tone)} aria-label={`${b.n} temuan`}>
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
  updated,
  onLogout,
  children,
}: {
  items: NavItem[]
  cur: string
  badges: NavBadges
  user?: string
  host?: string
  demo?: boolean
  updated?: string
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
  const themeLabel = dark ? 'Pakai tema terang' : 'Pakai tema gelap'
  const curItem = items.find((i) => i.id === cur)
  const groups = [...new Set(items.map((i) => i.group))]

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
          <a
            href="./"
            title={open ? undefined : 'issboard — dashboard'}
            className="flex h-12 items-center gap-2 rounded-md p-2 hover:bg-accent"
          >
            <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <Server className="size-4" aria-hidden />
            </span>
            {open ? (
              <span className="grid min-w-0 flex-1 leading-tight">
                <span className="truncate text-sm font-semibold">issboard</span>
                <span className="truncate font-mono text-xs text-muted-foreground">{host || 'Kelola host'}</span>
              </span>
            ) : null}
          </a>
        </div>

        <nav aria-label="Bagian kelola" className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden">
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
                            'flex h-8 items-center gap-2 rounded-md px-2 text-sm text-foreground/80 outline-none hover:bg-accent hover:text-foreground [&>svg]:size-4 [&>svg]:shrink-0',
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
        </nav>

        <div className="grid gap-1 border-t p-2">
          <a
            href="./"
            title={open ? undefined : 'Dashboard'}
            className="flex h-8 items-center gap-2 rounded-md px-2 text-sm text-foreground/80 hover:bg-accent hover:text-foreground [&>svg]:size-4 [&>svg]:shrink-0"
          >
            <LayoutDashboard aria-hidden />
            {open ? <span>Dashboard</span> : <span className="sr-only">Dashboard</span>}
          </a>
          <button
            type="button"
            onClick={onLogout}
            title={open ? undefined : 'Keluar'}
            className="flex h-8 items-center gap-2 rounded-md px-2 text-left text-sm text-foreground/80 hover:bg-accent hover:text-foreground [&>svg]:size-4 [&>svg]:shrink-0"
          >
            <LogOut aria-hidden />
            {open ? <span>Keluar</span> : <span className="sr-only">Keluar</span>}
          </button>
          {open && user ? (
            <p className="truncate px-2 pt-1 text-xs text-muted-foreground">
              Masuk sebagai <span className="font-medium text-foreground">{user}</span>
            </p>
          ) : null}
        </div>
      </aside>

      {/* ---------- isi ---------- */}
      <div className="flex min-w-0 flex-1 flex-col bg-muted/40">
        <header className="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur supports-[backdrop-filter]:bg-background/80">
          {/* HP: merek di top bar, menu di tab bawah */}
          <a href="./" className="flex min-w-0 items-center gap-2 md:hidden">
            <span className="text-lg font-semibold tracking-tight">issboard</span>
            <span className="rounded bg-foreground px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-background">
              Kelola
            </span>
          </a>
          {/* tablet/desktop */}
          <span className="-ml-2 hidden md:inline-flex">
            <IconButton label={open ? 'Ciutkan sidebar' : 'Buka sidebar'} onClick={() => setOpen(!open)}>
              <PanelLeft />
            </IconButton>
          </span>
          <span className="mx-1 hidden h-4 w-px bg-border md:block" aria-hidden />
          <span className="hidden min-w-0 truncate text-sm text-muted-foreground md:block">
            Kelola{curItem ? <span className="text-foreground"> / {curItem.title}</span> : null}
          </span>
          {demo ? (
            <Badge variant="warn" className="shrink-0">
              data palsu
            </Badge>
          ) : null}
          <div className="ml-auto flex items-center gap-1">
            {updated ? (
              <span className="hidden text-sm text-muted-foreground lg:inline" aria-live="polite">
                {updated}
              </span>
            ) : null}
            <IconButton label={themeLabel} onClick={() => setDark(toggleTheme())}>
              {dark ? <Sun /> : <Moon />}
            </IconButton>
            <span className="md:hidden">
              <IconButton label="Keluar" onClick={onLogout}>
                <LogOut />
              </IconButton>
            </span>
          </div>
        </header>
        <main className="mx-auto w-full max-w-[1100px] flex-1 px-4 pb-[calc(5rem+env(safe-area-inset-bottom))] pt-5 md:px-6 md:pb-10 md:pt-6">
          {children}
        </main>
      </div>

      <BottomNav items={items} cur={cur} badges={badges} onLogout={onLogout} />
    </div>
  )
}

/* ---------- tab bawah (HP) ---------- */
function BottomNav({ items, cur, badges, onLogout }: { items: NavItem[]; cur: string; badges: NavBadges; onLogout: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const primary = items.filter((i) => i.primary)
  const rest = items.filter((i) => !i.primary)
  const restActive = rest.some((i) => i.id === cur)
  const restBadge = rest.some((i) => badges.get(i.id)?.n)
  // Tutup lembar "Lainnya" saat bagian berganti.
  useEffect(() => ref.current?.close(), [cur])

  const tab = (active: boolean) =>
    cn(
      'flex h-16 w-full flex-col items-center justify-center gap-1 text-[11px] font-medium text-muted-foreground',
      active && 'text-foreground',
    )
  const pill = (active: boolean) => cn('relative flex h-7 w-12 items-center justify-center rounded-full', active && 'bg-accent')

  return (
    <>
      <nav
        aria-label="Navigasi kelola"
        className="fixed inset-x-0 bottom-0 z-40 border-t bg-background/95 pb-[env(safe-area-inset-bottom)] backdrop-blur supports-[backdrop-filter]:bg-background/80 md:hidden"
      >
        <ul className="mx-auto grid max-w-lg grid-cols-5">
          {primary.map((i) => {
            const active = i.id === cur
            const b = badges.get(i.id)
            return (
              <li key={i.id}>
                <a href={'#' + i.id} aria-current={active ? 'page' : undefined} className={tab(active)}>
                  <span className={pill(active)}>
                    <i.icon className="size-5" aria-hidden />
                    {b?.n ? (
                      <span
                        aria-label={`${b.n} temuan`}
                        className={cn('absolute right-2 top-0.5 size-2 rounded-full ring-2 ring-background', b.level === 'crit' ? 'bg-crit' : 'bg-warn')}
                      />
                    ) : null}
                  </span>
                  <span className="max-w-full truncate px-0.5">{i.short ?? i.title}</span>
                </a>
              </li>
            )
          })}
          <li>
            <button type="button" className={tab(restActive)} onClick={() => ref.current?.showModal()}>
              <span className={pill(restActive)}>
                <Ellipsis className="size-5" aria-hidden />
                {restBadge ? <span aria-hidden className="absolute right-2 top-0.5 size-2 rounded-full bg-warn ring-2 ring-background" /> : null}
              </span>
              <span>Lainnya</span>
            </button>
          </li>
        </ul>
      </nav>

      {/* Lembar "Lainnya": <dialog> bawaan (fokus terkurung, Esc menutup). */}
      <dialog
        ref={ref}
        aria-label="Bagian lain"
        className="mb-0 mt-auto w-full max-w-none rounded-t-2xl border bg-card p-0 pb-[env(safe-area-inset-bottom)] text-card-foreground md:hidden"
        onClick={(e) => {
          if (e.target === e.currentTarget) ref.current?.close()
        }}
      >
        <div className="flex items-center justify-between border-b px-4 py-2">
          <p className="text-sm font-semibold">Bagian lain</p>
          <IconButton label="Tutup" onClick={() => ref.current?.close()}>
            <X />
          </IconButton>
        </div>
        <ul className="grid gap-1 p-2">
          {[...rest, null].map((i) =>
            i ? (
              <li key={i.id}>
                <a
                  href={'#' + i.id}
                  aria-current={i.id === cur ? 'page' : undefined}
                  className={cn(
                    'flex min-h-12 items-center gap-3 rounded-lg px-3 text-sm hover:bg-accent [&>svg]:size-5',
                    i.id === cur && 'bg-accent font-medium',
                  )}
                >
                  <i.icon aria-hidden />
                  {i.title}
                  <NavBadge b={badges.get(i.id)} />
                </a>
              </li>
            ) : (
              <li key="_out" className="grid gap-1 border-t pt-1">
                <a href="./" className="flex min-h-12 items-center gap-3 rounded-lg px-3 text-sm hover:bg-accent [&>svg]:size-5">
                  <LayoutDashboard aria-hidden />
                  Dashboard
                </a>
                <button
                  type="button"
                  onClick={onLogout}
                  className="flex min-h-12 items-center gap-3 rounded-lg px-3 text-left text-sm hover:bg-accent [&>svg]:size-5"
                >
                  <LogOut aria-hidden />
                  Keluar
                </button>
              </li>
            ),
          )}
        </ul>
      </dialog>
    </>
  )
}
