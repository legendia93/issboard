import { cn } from '@/lib/format'
import type { Level } from '@/lib/types'

const LABEL: Record<Level | 'off', string> = {
  ok: 'sehat',
  warn: 'perlu diperiksa',
  crit: 'perlu ditangani',
  off: 'tidak aktif',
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
