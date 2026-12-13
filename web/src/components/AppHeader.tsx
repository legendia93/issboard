import { Moon, Sun } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { IconButton } from '@/components/IconButton'
import { cn, verLabel, verTitle } from '@/lib/format'
import type { BuildInfo } from '@/lib/types'
import { tr } from '@/lib/i18n'
import { isDark, toggleTheme } from '@/lib/theme'
import { LangButton } from '@/components/LangButton'

/* Kepala halaman bersama dashboard dan kelola. Selebar layar (chrome tidak
   dibatasi lebarnya); isinya mengikuti lebar halaman. */
export function AppHeader({
  crumb,
  host,
  demo,
  build,
  updated,
  wide,
  sub,
  children,
}: {
  crumb?: string
  host?: string
  demo?: boolean
  /** versi issboard, kecil di sebelah judul */
  build?: BuildInfo
  updated?: string
  wide?: boolean
  sub?: React.ReactNode
  children?: React.ReactNode
}) {
  const [dark, setDark] = useState(isDark)
  const label = dark ? tr('Pakai tema terang', 'Use light theme') : tr('Pakai tema gelap', 'Use dark theme')
  return (
    <header className="sticky top-0 z-20 border-b bg-background/95">
      <div className={cn('mx-auto flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2 sm:px-4 md:px-6', wide ? 'max-w-[1440px]' : 'max-w-[1200px]')}>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2 sm:flex-wrap">
          <a href="./" className="rounded-md text-lg font-semibold tracking-tight">
            issboard
          </a>
          {build ? (
            <span className="shrink-0 font-mono text-xs text-muted-foreground" title={verTitle(build)}>
              {verLabel(build.version)}
            </span>
          ) : null}
          {crumb ? <span className="text-sm text-muted-foreground">/ {crumb}</span> : null}
          {host ? (
            <Badge variant="secondary" className="min-w-0 max-w-[12rem] truncate font-mono max-sm:max-w-[7rem]">
              {host}
            </Badge>
          ) : null}
          {demo ? <Badge variant="warn" className="shrink-0">{tr('data palsu', 'fake data')}</Badge> : null}
          </div>
          {sub ? <div className="mt-0.5 min-w-0">{sub}</div> : null}
        </div>
        <div className="ml-auto flex shrink-0 items-center gap-1.5 sm:gap-2">
          {updated ? (
            <span className="hidden text-sm text-muted-foreground sm:inline" aria-live="polite">
              {updated}
            </span>
          ) : null}
          {children}
          <LangButton />
          <IconButton label={label} onClick={() => setDark(toggleTheme())}>
            {dark ? <Sun /> : <Moon />}
          </IconButton>
        </div>
      </div>
    </header>
  )
}
