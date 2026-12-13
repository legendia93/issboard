import { cn } from '@/lib/format'
import { tr } from '@/lib/i18n'

/* Kerangka saat data pertama dimuat (pengumpulan di host bisa >1 detik).
   Bentuknya mengikuti tata letak yang akan datang; tanpa animasi berdenyut. */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn('rounded-xl bg-muted', className)} />
}

export function PageSkeleton({ blocks = [176, 240, 240] }: { blocks?: number[] }) {
  return (
    <div className="grid gap-6" role="status" aria-label={tr('Memuat data host', 'Loading host data')}>
      {blocks.map((h, i) => (
        <div key={i} className="grid gap-3">
          <Skeleton className="h-5 w-32 rounded-md" />
          <Skeleton className={h >= 240 ? 'h-60' : 'h-44'} />
        </div>
      ))}
    </div>
  )
}
