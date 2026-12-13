import { cn } from '@/lib/format'
import type { Level } from '@/lib/types'
import { tr } from '@/lib/i18n'

const LABEL: Record<Level | 'off', string> = {
  ok: tr('sehat', 'healthy'),
  warn: tr('perlu diperiksa', 'needs a look'),
  crit: tr('perlu ditangani', 'needs action'),
  off: tr('tidak aktif', 'inactive'),
}

// Titik status. Bentuknya ikut berubah (cincin untuk "mati"), jadi tidak
// hanya warna yang membawa arti.
export function StatusDot({ level = 'ok', className }: { level?: Level | 'off'; className?: string }) {
  return (
    <span
      role="img"
      aria-label={LABEL[level]}
      title={LABEL[level]}
      className={cn(
        'inline-block size-2.5 shrink-0 rounded-full',
        level === 'ok' && 'bg-ok/60',
        level === 'warn' && 'bg-warn',
        level === 'crit' && 'bg-crit',
        level === 'off' && 'border-2 border-muted-foreground/60 bg-transparent',
        className,
      )}
    />
  )
}
