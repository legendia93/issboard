import { Moon, Sun } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { IconButton } from '@/components/IconButton'
import { cn } from '@/lib/format'
import { isDark, toggleTheme } from '@/lib/theme'

/* Kepala halaman bersama dashboard dan kelola. Selebar layar (chrome tidak
   dibatasi lebarnya); isinya mengikuti lebar halaman. */
export function AppHeader({
  crumb,
  host,
  demo,
  updated,
  wide,
  children,
}: {
  crumb?: string
  host?: string
  demo?: boolean
  updated?: string
  wide?: boolean
  children?: React.ReactNode
}) {
  const [dark, setDark] = useState(isDark)
  const label = dark ? 'Pakai tema terang' : 'Pakai tema gelap'
  return (
    <header className="sticky top-0 z-20 border-b bg-background/95">
      <div className={cn('mx-auto flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 md:px-6', wide ? 'max-w-[1440px]' : 'max-w-[1200px]')}>
        <div className="flex min-w-0 basis-full flex-wrap items-center gap-2 sm:basis-auto sm:flex-1">
          <a href="./" className="rounded-md text-lg font-semibold tracking-tight">
            issboard
          </a>
          {crumb ? <span className="text-sm text-muted-foreground">/ {crumb}</span> : null}
          {host ? (
            <Badge variant="secondary" className="max-w-[12rem] shrink-0 font-mono">
              {host}
            </Badge>
          ) : null}
          {demo ? <Badge variant="warn" className="shrink-0">data palsu</Badge> : null}
        </div>
        <div className="ml-auto flex items-center gap-2">
          {updated ? (
            <span className="hidden text-sm text-muted-foreground sm:inline" aria-live="polite">
              {updated}
            </span>
          ) : null}
          {children}
          <IconButton label={label} onClick={() => setDark(toggleTheme())}>
            {dark ? <Sun /> : <Moon />}
          </IconButton>
        </div>
      </div>
      {updated ? (
        <p className="mx-auto max-w-[1440px] px-4 pb-2 text-sm text-muted-foreground sm:hidden">{updated}</p>
      ) : null}
    </header>
  )
}
