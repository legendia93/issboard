import { Check, Circle, CircleSlash } from 'lucide-react'
import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Card } from '@/components/ui/card'
import { buttonVariants } from '@/components/ui/button'
import { getJSON, usePoll } from '@/lib/api'
import { cn } from '@/lib/format'
import { useAdmin } from './ctx'
import { ActBtn, InlineFold, Note, SectionHead } from './ui'
import { tr } from '@/lib/i18n'

/* Penyiapan — daftar centang untuk server yang baru. Tiap butir menaut ke
   bagian yang mengurusnya, dan bisa dilewati. ZFS dan Docker yang dilewati
   berarti "tidak dipakai": pemeriksaannya berhenti dan menunya disembunyikan
   (use_zfs/use_docker: off). Butir lain cukup dicatat di setup_skip. */

interface SysLite {
  ntp: boolean
  ntp_synced: boolean
  gateway_dev?: string
  ifaces: { name: string; dynamic: boolean; addrs: string[] }[]
  ssh: { installed: boolean; password: boolean; users: { name: string; sudo: boolean }[] }
  firewall: { active: boolean; other?: string }
}
interface BaseLite {
  swaps: unknown[]
  lang: string
  generated: string[]
}
interface Settings {
  app?: { key: string; value: string }[]
}

type State = 'todo' | 'done' | 'skipped' | 'unknown'
interface Item {
  id: string
  title: string
  state: State
  detail?: string
  href: string
  go: string
  /** use = use_zfs/use_docker; skip = setup_skip */
  how: 'use' | 'skip'
}

function useJSON<T>(url: string) {
  const [v, setV] = useState<T | null>(null)
  const [err, setErr] = useState('')
  const load = async () => {
    try {
      setV(await getJSON<T>(url))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  return { v, err, load }
}

export function SecSetup() {
  const { status, session, act, guard, refresh } = useAdmin()
  const sys = useJSON<SysLite>('api/v1/system')
  const base = useJSON<BaseLite>('api/v1/system/base')
  const set = useJSON<Settings>('api/v1/settings')

  const app = Object.fromEntries((set.v?.app || []).map((a) => [a.key, a.value]))
  const skip = new Set((app.setup_skip || '').split(',').map((x) => x.trim()).filter(Boolean))
  const comp = status?.components
  const s = sys.v
  const b = base.v

  const st = (id: string, ok: boolean | undefined): State => (skip.has(id) ? 'skipped' : ok === undefined ? 'unknown' : ok ? 'done' : 'todo')
  const compState = (c?: string): State => (c === 'off' ? 'skipped' : c === 'on' ? 'done' : c === 'missing' ? 'todo' : 'unknown')
  const gw = s?.ifaces.find((i) => i.name === s.gateway_dev)

  const items: Item[] = [
    { id: 'zfs', title: tr('ZFS terpasang', 'ZFS installed'), state: compState(comp?.zfs), detail: tr('untuk pool, dataset, dan snapshot', 'for pools, datasets and snapshots'), href: '#zfs', go: tr('Siapkan ZFS', 'Set up ZFS'), how: 'use' },
    ...(comp?.zfs === 'on'
      ? [{ id: 'pool', title: tr('Ada pool ZFS', 'A ZFS pool exists'), state: st('pool', (status?.pools?.length || 0) > 0), href: '#pool', go: 'Pool', how: 'skip' as const }]
      : []),
    { id: 'docker', title: tr('Docker terpasang', 'Docker installed'), state: compState(comp?.docker), detail: tr('untuk container dan stack', 'for containers and stacks'), href: '#docker', go: tr('Siapkan Docker', 'Set up Docker'), how: 'use' },
    { id: 'ntp', title: tr('Jam tersinkron', 'Clock synchronized'), state: st('ntp', s ? s.ntp && s.ntp_synced : undefined), href: '#nama', go: tr('Nama & waktu', 'Name & time'), how: 'skip' },
    {
      id: 'net',
      title: tr('IP tetap (statis)', 'Fixed (static) IP'),
      state: st('net', s ? !!gw && !gw.dynamic : undefined),
      detail: gw?.dynamic ? tr(`${gw.name} masih DHCP — alamatnya bisa berubah setelah reboot`, `${gw.name} still uses DHCP — the address can change after a reboot`) : undefined,
      href: '#jaringan',
      go: tr('Jaringan', 'Network'),
      how: 'skip',
    },
    {
      id: 'ssh',
      title: tr('SSH hanya dengan kunci', 'SSH with keys only'),
      state: st('ssh', s ? !s.ssh.installed || !s.ssh.password : undefined),
      detail: s?.ssh.password ? tr('login dengan kata sandi masih diterima', 'password login is still accepted') : undefined,
      href: '#ssh',
      go: 'SSH',
      how: 'skip',
    },
    {
      id: 'firewall',
      title: tr('Firewall menyala', 'Firewall enabled'),
      state: st('firewall', s ? s.firewall.active || !!s.firewall.other : undefined),
      href: '#firewall',
      go: 'Firewall',
      how: 'skip',
    },
    {
      id: 'admin',
      title: tr('Ada pengguna admin selain root', 'An admin user other than root'),
      state: st('admin', s ? s.ssh.users.some((u) => u.name !== 'root' && u.sudo) : undefined),
      detail: tr('login SSH sebagai pengguna biasa, sudo bila perlu', 'log in over SSH as a normal user, sudo when needed'),
      href: '#pengguna',
      go: tr('Pengguna', 'Users'),
      how: 'skip',
    },
    {
      id: 'backup',
      title: tr('Backup ke luar server', 'Off-server backup'),
      state: st('backup', status?.db ? !status.db.backup.off && !!status.db.backup.status?.lastRun?.ok : undefined),
      detail: tr('Postgres dan folder ke Cloudflare R2 / Backblaze B2, terenkripsi, dengan uji pulih', 'Postgres and folders to Cloudflare R2 / Backblaze B2, encrypted, with restore tests'),
      href: '#db',
      go: tr('Atur backup', 'Set up backup'),
      how: 'skip',
    },
    { id: 'swap', title: tr('Ada swap', 'Swap exists'), state: st('swap', b ? b.swaps.length > 0 : undefined), href: '#swap', go: 'Swap', how: 'skip' },
    {
      id: 'locale',
      title: tr('Locale diatur', 'Locale configured'),
      state: st('locale', b ? !!b.lang && b.generated.includes(b.lang) : undefined),
      detail: b && b.lang && !b.generated.includes(b.lang) ? tr(`${b.lang} belum dibuat`, `${b.lang} not generated yet`) : undefined,
      href: '#locale',
      go: 'Locale',
      how: 'skip',
    },
    {
      id: 'totp',
      title: tr('TOTP (kode 6 digit) menyala', 'TOTP (6-digit code) enabled'),
      state: st('totp', !!session.totp),
      detail: session.totp ? undefined : tr('opsional — dianjurkan kalau issboard bisa dibuka dari internet', 'optional — recommended if issboard is reachable from the internet'),
      href: '#keamanan',
      go: tr('Keamanan', 'Security'),
      how: 'skip',
    },
  ]

  const save = async (key: string, values: Record<string, string>, confirm?: Parameters<typeof act>[3]) => {
    if (!guard(key, true)) return
    if (await act(key, 'api/v1/settings/app', { values }, confirm)) {
      await Promise.all([set.load(), refresh()])
    }
  }
  const skipIt = (it: Item) =>
    it.how === 'use'
      ? save('setup.' + it.id, { ['use_' + it.id]: 'off' }, {
          title: tr(`${it.id === 'zfs' ? 'ZFS' : 'Docker'} tidak dipakai?`, `${it.id === 'zfs' ? 'ZFS' : 'Docker'} not used?`),
          text: tr(
            'issboard berhenti memeriksanya dan menyembunyikan menunya. Bisa dikembalikan kapan saja dari halaman ini.',
            'issboard stops checking it and hides its menu. You can bring it back from this page at any time.',
          ),
          okLabel: tr('Tidak dipakai', 'Not used'),
        })
      : save('setup.' + it.id, { setup_skip: [...skip, it.id].join(', ') })
  const restore = (it: Item) =>
    it.how === 'use'
      ? save('setup.' + it.id, { ['use_' + it.id]: '' })
      : save('setup.' + it.id, { setup_skip: [...skip].filter((x) => x !== it.id).join(', ') })

  const todo = items.filter((i) => i.state === 'todo' || i.state === 'unknown')
  const done = items.filter((i) => i.state === 'done')
  const skipped = items.filter((i) => i.state === 'skipped')
  const errs = [sys.err && tr(`keadaan sistem: ${sys.err}`, `system state: ${sys.err}`), base.err && `swap/locale: ${base.err}`].filter(Boolean)

  return (
    <>
      <SectionHead title={tr('Penyiapan', 'Setup')}>
        {tr(
          `Langkah menyiapkan server baru. ${done.length + skipped.length} dari ${items.length} beres.`,
          `Steps to set up a new server. ${done.length + skipped.length} of ${items.length} done.`,
        )}
      </SectionHead>
      <div className="grid gap-4">
        {errs.map((e) => (
          <Alert key={e} tone="warn">
            {tr('Sebagian tidak terbaca', 'Some of it could not be read')} — {e}
          </Alert>
        ))}
        <Card className="divide-y">
          {todo.length ? (
            todo.map((it) => <Row key={it.id} it={it} onSkip={() => skipIt(it)} />)
          ) : (
            <p className="flex items-center gap-2 p-4 text-sm md:p-5">
              <Check className="size-4 text-ok" aria-hidden /> {tr('Semua beres.', 'All done.')}
            </p>
          )}
        </Card>
        {done.length ? (
          <InlineFold label={tr(`Sudah beres (${done.length})`, `Done (${done.length})`)}>
            <ul className="grid gap-1 text-sm">
              {done.map((it) => (
                <li key={it.id} className="flex items-center gap-2">
                  <Check className="size-4 text-ok" aria-hidden />
                  <a href={it.href} className="hover:underline">
                    {it.title}
                  </a>
                </li>
              ))}
            </ul>
          </InlineFold>
        ) : null}
        {skipped.length ? (
          <InlineFold label={tr(`Dilewati (${skipped.length})`, `Skipped (${skipped.length})`)}>
            <ul className="grid gap-2 text-sm">
              {skipped.map((it) => (
                <li key={it.id} className="flex flex-wrap items-center gap-2">
                  <CircleSlash className="size-4 text-muted-foreground" aria-hidden />
                  <span className="flex-1">
                    {it.title}
                    {it.how === 'use' ? <span className="text-muted-foreground"> — {tr('tidak dipakai', 'not used')}</span> : null}
                  </span>
                  <ActBtn label={tr('Kembalikan', 'Restore')} k={'setup.' + it.id} onClick={() => restore(it)} />
                </li>
              ))}
            </ul>
          </InlineFold>
        ) : null}
        <Note>{tr('Melewati sebuah butir tidak mengubah apa pun di server — hanya menghapusnya dari daftar ini.', "Skipping an item doesn't change anything on the server — it only removes it from this list.")}</Note>
      </div>
    </>
  )
}

function Row({ it, onSkip }: { it: Item; onSkip: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 p-4 md:px-5">
      <Circle className={cn('size-4 shrink-0', it.state === 'unknown' ? 'text-muted-foreground/50' : 'text-warn')} aria-hidden />
      <span className="grid min-w-40 flex-1 gap-0.5">
        <span className="text-sm font-medium">{it.title}</span>
        {it.state === 'unknown' ? (
          <span className="text-sm text-muted-foreground">{tr('belum terbaca', 'not read yet')}</span>
        ) : it.detail ? (
          <span className="text-sm text-muted-foreground">{it.detail}</span>
        ) : null}
      </span>
      <span className="flex flex-wrap gap-2">
        <a href={it.href} className={buttonVariants({ size: 'sm' })}>
          {it.go}
        </a>
        {it.state === 'todo' ? <ActBtn label={it.how === 'use' ? tr('Tidak dipakai', 'Not used') : tr('Lewati', 'Skip')} k={'setup.' + it.id} onClick={onSkip} /> : null}
      </span>
    </div>
  )
}
