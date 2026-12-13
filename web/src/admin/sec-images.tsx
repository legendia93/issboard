import { Lock } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { getJSON } from '@/lib/api'
import { bytes, cn } from '@/lib/format'
import type { CleanImage } from '@/lib/types'
import { Note, SectionHead } from './ui'
import { tr } from '@/lib/i18n'

interface DockerImage extends CleanImage {
  shared: number
}

type Filter = 'all' | 'used' | 'idle' | 'dangling' | 'locked'
const FILTERS: [Filter, string][] = [
  ['all', tr('Semua', 'All')],
  ['used', tr('Dipakai', 'In use')],
  ['idle', tr('Tidak dipakai', 'Unused')],
  ['dangling', tr('Tanpa tag', 'Untagged')],
  ['locked', tr('Terkunci', 'Locked')],
]
const match = (f: Filter, i: DockerImage) =>
  f === 'all' || (f === 'idle' ? i.kind === 'rollback' || i.kind === 'other' : i.kind === f)

/* Semua image Docker dan ukurannya — baca saja. Menghapus tetap lewat
   Pembersih: di sana aturan "dipakai container / terkunci" diperiksa ulang. */
export function SecImages() {
  const [imgs, setImgs] = useState<DockerImage[] | null>(null)
  const [err, setErr] = useState('')
  const [f, setF] = useState<Filter>('all')
  const load = useCallback(async () => {
    try {
      const r = await getJSON<{ images: DockerImage[]; error?: string }>('api/v1/docker/images')
      setImgs(r.images)
      setErr(r.error || '')
    } catch (e) {
      setErr((e as Error).message)
    }
  }, [])
  useEffect(() => {
    void load()
  }, [load])

  const list = (imgs || []).filter((i) => match(f, i))
  const total = (imgs || []).reduce((a, i) => a + i.size, 0)
  const idle = (imgs || []).filter((i) => i.kind !== 'used' && i.kind !== 'locked')
  const idleSize = idle.reduce((a, i) => a + i.size, 0)

  return (
    <>
      <SectionHead title={tr('Image', 'Images')}>
        {tr('Semua image Docker di host ini dan ukurannya. Untuk menghapus, pakai Pembersih.', 'All Docker images on this host and their sizes. To delete, use the Cleaner.')}
      </SectionHead>
      {err ? <Alert tone="warn">{tr('Docker tidak terbaca', 'Docker could not be read')}: {err}</Alert> : null}
      {!imgs ? (
        <Card className="p-4 md:p-5">
          <Note>{tr('Memuat…', 'Loading…')}</Note>
        </Card>
      ) : (
        <div className="grid gap-4">
          <Card className="grid gap-3 p-4 md:p-5">
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
              <span className="text-3xl font-semibold leading-none tabular-nums">{imgs.length}</span>
              <span className="text-sm text-muted-foreground">{tr('image', 'images')} · {bytes(total)}</span>
              <Button variant="ghost" size="sm" className="ml-auto" onClick={() => void load()}>
                {tr('Muat ulang', 'Reload')}
              </Button>
            </div>
            <p className="text-sm">
              {idle.length ? (
                <>
                  {tr(`${idle.length} tidak dipakai container`, `${idle.length} not used by any container`)} (±{bytes(idleSize)}) —{' '}
                  <a href="#pembersih" className="underline">
                    {tr('bersihkan di Pembersih', 'clean up in the Cleaner')}
                  </a>
                </>
              ) : (
                tr('Semua image dipakai container atau terkunci.', 'Every image is used by a container or locked.')
              )}
            </p>
            <Note>
              {tr(
                'Layer yang dipakai bersama dihitung di tiap image; ruang yang benar-benar terpakai bisa lebih kecil dari jumlahnya.',
                'Shared layers are counted in every image; the space actually used can be smaller than the total.',
              )}
            </Note>
          </Card>

          <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={tr('Saring image', 'Filter images')}>
            {FILTERS.map(([id, label]) => {
              const n = imgs.filter((i) => match(id, i)).length
              return (
                <Button key={id} size="sm" variant={f === id ? 'default' : 'outline'} role="radio" aria-checked={f === id} onClick={() => setF(id)}>
                  {label} <span className="tabular-nums opacity-70">{n}</span>
                </Button>
              )
            })}
          </div>

          <Card className="divide-y p-0">
            {list.length ? (
              list.map((i) => <Row key={i.id} i={i} />)
            ) : (
              <p className="p-4 text-sm text-muted-foreground">{tr('Tidak ada image di saringan ini.', 'No images match this filter.')}</p>
            )}
          </Card>
        </div>
      )}
    </>
  )
}

function Row({ i }: { i: DockerImage }) {
  const own = i.shared > 0 ? i.size - i.shared : null
  return (
    <div className="grid gap-1 px-4 py-3 sm:grid-cols-[1fr_auto] sm:items-baseline sm:gap-4">
      <div className="grid min-w-0 gap-1">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
          <span className={cn('break-all font-mono text-sm', !i.tags?.length && 'text-muted-foreground')}>
            {i.tags?.[0] || `${tr('<tanpa tag>', '<untagged>')} ${i.id.replace('sha256:', '').slice(0, 12)}`}
          </span>
          {i.kind === 'used' ? <Badge variant="secondary">{tr('dipakai', 'in use')}</Badge> : null}
          {i.kind === 'locked' ? (
            <Badge variant="outline" title={tr(`terkunci pola ${i.locked}`, `locked by pattern ${i.locked}`)}>
              <Lock className="size-3" aria-hidden /> {tr('terkunci', 'locked')}
            </Badge>
          ) : null}
          {i.kind === 'rollback' ? <Badge variant="outline">rollback</Badge> : null}
        </div>
        {i.tags && i.tags.length > 1 ? <span className="break-all font-mono text-xs text-muted-foreground">{i.tags.slice(1).join(' · ')}</span> : null}
        <span className="text-xs text-muted-foreground">
          {age(i.created)}
          {i.used_by?.length ? ` · ${i.used_by.join(', ')}` : ''}
        </span>
      </div>
      <div className="text-sm tabular-nums sm:text-right">
        <span className="font-medium">{bytes(i.size)}</span>
        {own !== null ? <span className="block text-xs text-muted-foreground">{bytes(own)} {tr('sendiri', 'own')}</span> : null}
      </div>
    </div>
  )
}

function age(unix: number) {
  const d = Math.floor((Date.now() / 1000 - unix) / 86400)
  if (d < 1) return tr('dibuat hari ini', 'created today')
  if (d < 60) return tr(`${d} hari lalu`, `${d} days ago`)
  if (d < 730) return tr(`${Math.round(d / 30)} bulan lalu`, `${Math.round(d / 30)} months ago`)
  return tr(`${Math.round(d / 365)} tahun lalu`, `${Math.round(d / 365)} years ago`)
}
