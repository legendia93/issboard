import { ArrowUpRight, ChevronDown, LogIn } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { StatusDot } from '@/components/StatusDot'
import { cn } from '@/lib/format'
import type { AppCard, Apps, Level } from '@/lib/types'
import { Tile } from './parts'
import { tr } from '@/lib/i18n'

/* Kartu app (9B): vonis + yang perlu ditindak + tautan ke master. BUKAN
   metrik app (design.md §2) dan bukan aksi bisnis — tombolnya membuka
   halaman master. HP: tab yang sama (Kembali → issboard); desktop: tab baru.

   Tanpa login server sudah membuang rincian dan tautan (keputusan 7), jadi
   di sini cukup menggambar apa yang datang. */

function useWide() {
  const q = '(min-width: 768px)'
  const [wide, setWide] = useState(() => window.matchMedia(q).matches)
  useEffect(() => {
    const m = window.matchMedia(q)
    const on = () => setWide(m.matches)
    m.addEventListener('change', on)
    return () => m.removeEventListener('change', on)
  }, [])
  return wide
}

const VERDICT: Record<Level, string> = {
  ok: tr('Sehat', 'Healthy'),
  warn: tr('Perlu dicek', 'Check'),
  crit: tr('Bermasalah', 'Problem'),
}

function Out({
  href,
  wide,
  className,
  children,
  label,
}: {
  href: string
  wide: boolean
  className?: string
  children: React.ReactNode
  label?: string
}) {
  return (
    <a
      href={href}
      target={wide ? '_blank' : undefined}
      rel="noopener noreferrer"
      aria-label={label}
      className={cn('hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring', className)}
    >
      {children}
    </a>
  )
}

/* Isi kartu: cek yang tidak sehat, lalu todo. Rincian (nama usaha, nominal)
   dilipat per todo supaya grid tetap muat satu layar. */
function Body({ a, wide }: { a: AppCard; wide: boolean }) {
  const bad = a.checks.filter((c) => c.status !== 'ok')
  const good = a.checks.filter((c) => c.status === 'ok')
  if (a.error) return <p className="px-4 py-2.5 font-medium text-crit">{a.error[0].toUpperCase() + a.error.slice(1)}</p>
  return (
    <ul className="divide-y">
      {bad.map((c) => (
        <li key={c.id} className="flex items-center gap-2 px-4 py-2">
          <StatusDot level={c.status} />
          <span className="font-medium">{c.label}</span>
          {c.detail ? <span className="min-w-0 truncate text-muted-foreground">{c.detail}</span> : null}
        </li>
      ))}
      {a.todo.map((t) => {
        const head = (
          <span className="flex min-w-0 items-baseline gap-2">
            <span className={cn('font-semibold tabular-nums', t.severity === 'warn' && 'text-warn', t.severity === 'crit' && 'text-crit')}>
              {t.count}
            </span>
            <span className="min-w-0 truncate">{t.label}</span>
          </span>
        )
        return (
          <li key={t.id} className="px-4 py-2">
            {t.items?.length ? (
              <details className="group">
                <summary className="flex cursor-pointer list-none items-center gap-1 [&::-webkit-details-marker]:hidden">
                  {head}
                  <ChevronDown
                    className="ml-auto size-4 shrink-0 text-muted-foreground transition-transform group-open:rotate-180"
                    aria-hidden
                  />
                </summary>
                <ul className="mt-1 space-y-0.5 pl-5 text-xs text-muted-foreground">
                  {t.items.map((it, i) => (
                    <li key={i} className="truncate">
                      {it.url ? (
                        <Out href={it.url} wide={wide} className="font-medium text-foreground/80 underline-offset-4 hover:underline">
                          {it.title}
                        </Out>
                      ) : (
                        <span className="font-medium text-foreground/80">{it.title}</span>
                      )}
                      {it.subtitle ? <> · {it.subtitle}</> : null}
                    </li>
                  ))}
                  {t.url && t.count > t.items.length ? (
                    <li>
                      <Out href={t.url} wide={wide} className="underline-offset-4 hover:underline">
                        {tr(`Semua ${t.count} di master`, `All ${t.count} in master`)}
                      </Out>
                    </li>
                  ) : null}
                </ul>
              </details>
            ) : t.url ? (
              <Out href={t.url} wide={wide} className="block underline-offset-4 hover:underline">
                {head}
              </Out>
            ) : (
              head
            )}
          </li>
        )
      })}
      {!bad.length && !a.todo.length ? (
        <li className="truncate px-4 py-2 text-muted-foreground" title={good.map((c) => `${c.label}: ${c.detail || tr('sehat', 'healthy')}`).join('\n')}>
          {tr('Tidak ada yang perlu ditindak', 'Nothing needs action')}
        </li>
      ) : null}
    </ul>
  )
}

function Title({ a }: { a: AppCard }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <StatusDot level={a.status} />
      <span className="truncate font-semibold">{a.name}</span>
      {a.version ? <span className="font-mono text-xs font-normal text-muted-foreground max-sm:hidden">v{a.version}</span> : null}
    </span>
  )
}

function Aside({ a, wide }: { a: AppCard; wide: boolean }) {
  if (a.masterUrl)
    return (
      <Out
        href={a.masterUrl}
        wide={wide}
        label={tr(`Buka master ${a.name}`, `Open ${a.name} master`)}
        className="inline-flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground"
      >
        Master <ArrowUpRight className="size-3.5" aria-hidden />
      </Out>
    )
  return a.status !== 'ok' ? <Badge variant={a.status === 'crit' ? 'crit' : 'warn'}>{VERDICT[a.status]}</Badge> : null
}

// Ringkasan satu baris untuk HP: masalah pertama, atau "sehat".
function oneLine(a: AppCard): string {
  if (a.error) return a.error
  const bad = a.checks.find((c) => c.status !== 'ok')
  if (bad) return `${bad.label} ${bad.detail || ''}`.trim()
  if (a.todo.length) return a.todo.map((t) => `${t.count} ${t.label.toLowerCase()}`).join(' · ')
  return 'sehat'
}

/* HP: satu ubin, satu baris per app — diketuk untuk membuka isinya. */
function MobileList({ d, wide }: { d: Apps; wide: boolean }) {
  return (
    <section aria-label="App" className="rounded-xl border bg-card shadow-xs md:hidden">
      <ul className="divide-y">
        {d.apps.map((a) => {
          return (
            <li key={a.id}>
              <details className="group">
                <summary className="flex min-w-0 cursor-pointer list-none items-center gap-2 px-4 py-2.5 text-sm [&::-webkit-details-marker]:hidden">
                  <Title a={a} />
                  <span className={cn('min-w-0 flex-1 truncate text-muted-foreground', a.status === 'crit' && 'text-crit')}>
                    {oneLine(a)}
                  </span>
                  <ChevronDown className="size-4 shrink-0 text-muted-foreground transition-transform group-open:rotate-180" aria-hidden />
                </summary>
                <div className="border-t bg-muted/30 text-sm">
                  <Body a={a} wide={wide} />
                  {a.masterUrl ? (
                    <div className="border-t px-4 py-2">
                      <Aside a={a} wide={wide} />
                    </div>
                  ) : null}
                </div>
              </details>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

export function AppsRow({ d, className }: { d: Apps; className?: string }) {
  const wide = useWide()
  const hidden = !d.authenticated && d.apps.some((a) => a.todo.length > 0)
  return (
    <section aria-labelledby="apps-h" className={cn('min-w-0', className)}>
      <div className="mb-2 flex items-center justify-between gap-2 px-1">
        <h2 id="apps-h" className="text-sm font-semibold">
          App
        </h2>
        {hidden ? (
          <a href="admin.html" className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
            <LogIn className="size-3.5" aria-hidden />
            {tr('Masuk untuk rincian & tautan master', 'Sign in for details & master links')}
          </a>
        ) : null}
      </div>
      {d.error ? <p className="rounded-xl border border-crit px-4 py-3 text-sm text-crit">{d.error}</p> : null}
      <MobileList d={d} wide={wide} />
      <div className="grid gap-4 max-md:hidden md:grid-cols-2 lg:grid-cols-4">
        {d.apps.map((a) => (
          <Tile key={a.id} label={`App ${a.name}`} title={<Title a={a} />} aside={<Aside a={a} wide={wide} />} bodyClassName="text-sm">
            <Body a={a} wide={wide} />
          </Tile>
        ))}
      </div>
    </section>
  )
}
