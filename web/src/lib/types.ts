// Bentuk jawaban API issboard. Sumber kebenarannya struct Go di internal/
// (collector, api, ops); di sini hanya field yang dipakai tampilan.

export type Level = 'ok' | 'warn' | 'crit'

export interface Finding {
  key: string
  level: Level
  subject?: string
  title: string
  detail: string
  title_en?: string
  detail_en?: string
}

export interface Host {
  hostname: string
  cpu_percent: number
  load1: number
  load5: number
  load15: number
  mem_total_bytes: number
  mem_available_bytes: number
  swap_total_bytes: number
  swap_free_bytes: number
  arc_size_bytes: number
  arc_max_bytes: number
  arc_hit_ratio: number
  uptime_seconds: number
}

export interface System {
  distro: string
  kernel: string
  arch: string
  cpu_model: string
  cpu_cores: number
  cpu_temp_c: number
  go_version: string
}

export interface Pool {
  name: string
  health: string
  size_bytes: number
  alloc_bytes: number
  fragmentation_pct: number
  mirrored: boolean
  devices?: string[]
  scan_line: string
  read_errors: number
  write_errors: number
  cksum_errors: number
}

export interface SmartDisk {
  device: string
  model: string
  passed: boolean
  standby: boolean
  temperature_c: number
  power_on_hours: number
  reallocated_sectors: number
  pending_sectors: number
  last_self_test: string
}

export interface SmartReport {
  disks?: SmartDisk[]
  stale?: boolean
  written_at?: string
}

export interface Container {
  name: string
  image: string
  state: string
  status: string
  health?: string
  /** stack compose; kosong = dibuat tanpa compose */
  project?: string
  networks?: string[]
  published_ports?: string[]
}

export interface DatasetPolicy {
  section: string
  template?: string
  hourly: number
  daily: number
  monthly: number
  autosnap: boolean
}

export interface Dataset {
  name: string
  mountpoint: string
  used_bytes: number
  snapshot_count: number
  last_snapshot?: string
  snap_policy?: DatasetPolicy | null
  snap_exempt?: boolean
}

export interface SnapPolicySet {
  present?: boolean
  source?: string
  templates?: string[]
}

/* Database & backup semua container Postgres (9C), dari cache issboard-db.timer. */
export interface NameCount {
  name: string
  n: number
}

export interface PGContainer {
  name: string
  image: string
  project: string
  state: string
  running: boolean
  error?: string
  version?: string
  version_num?: number
  max_connections?: number
  reserved?: number
  connections: number
  by_db?: NameCount[]
  by_role?: NameCount[]
  databases?: { name: string; bytes: number }[]
  longest_query_s: number
  longest_idle_tx_s: number
}

export interface BackupStack {
  name: string
  ok: boolean
  databases: number
  bytes: number
  rows: number
  message: string
}

export interface BackupTarget {
  name: string
  state: string
  snapshot: string
  repoBytes: number | null
  message: string
}

export interface BackupStatus {
  updatedAt: string
  lastRun: {
    date: string
    startedAt: string
    finishedAt: string
    ok: boolean
    stacks: BackupStack[]
    targets: BackupTarget[]
    info?: string[]
  } | null
  history?: { date: string; ok: boolean; finishedAt: string; stacksOk: number; stacksTotal: number; bytes: number; targets: Record<string, string> }[]
  repos?: { name: string; bytes: number | null; quotaBytes: number; limitPct?: number }[]
  restoreTest?: { at: string; source: string; snapshot: string; ok: boolean; items: { name: string; ok: boolean; detail: string }[] } | null
}

export interface DBReport {
  written_at: string
  stale: boolean
  present: boolean
  error?: string
  containers: PGContainer[] | null
  backup: {
    /** host tidak mengatur ISSBOARD_BACKUP_STATUS: pemeriksaan backup mati */
    off?: boolean
    source: string
    error?: string
    status: BackupStatus | null
    pg_stacks: { name: string; container: string }[] | null
    lib_error?: string
  }
}

export type Comp = 'on' | 'missing' | 'off'

export interface Filesystem {
  mount: string
  device: string
  type: string
  size: number
  used: number
  avail: number
  inodes?: number
  inodes_used?: number
}

/** df Use%: terpakai dibanding yang boleh dipakai (cadangan root tidak dihitung). */
export function fsPct(f: Filesystem): number {
  return f.used + f.avail > 0 ? Math.ceil((f.used * 100) / (f.used + f.avail)) : 0
}

/** Versi issboard yang menjawab (internal/version). */
export interface BuildInfo {
  version: string
  commit?: string
  built?: string
  dirty?: boolean
}

export interface Status {
  collected_at: string
  demo?: boolean
  issboard?: BuildInfo
  host: Host
  system?: System
  pools?: Pool[]
  datasets?: Dataset[]
  filesystems?: Filesystem[]
  containers?: Container[]
  snap_policy?: SnapPolicySet
  smart?: SmartReport
  db?: DBReport
  /** on = terpasang, missing = belum dipasang (bukan error), off = sengaja tidak dipakai. */
  components?: { zfs: Comp; docker: Comp }
  errors?: string[]
  findings?: Finding[]
  verdict?: { level: Level; warn: number; crit: number }
}

export interface HistoryPoint {
  t: number
  cpu: number
  load1: number
  mem_used: number
  swap_used: number
  arc: number
  pools?: Record<string, number | null>
  disks?: Record<string, number | null>
}

export interface HistoryLayer {
  step_seconds: number
  points: HistoryPoint[]
}

export interface History {
  fine?: HistoryLayer
  coarse?: HistoryLayer
  note?: string
}

export interface Session {
  configured: boolean
  authenticated: boolean
  user?: string
  csrf?: string
  expires?: string
  demo?: boolean
  error?: string
  /** TOTP menyala: mode sudo juga meminta kode 6 digit. */
  totp?: boolean
}

export interface Timer {
  unit: string
  next?: string
  last?: string
}

export interface Manage {
  error?: string
  helper?: boolean
  arc?: {
    present: boolean
    size_bytes: number
    c_max: number
    param: number
    lower: number
    upper: number
    mem_total: number
    persisted?: { value: number; file: string; ours: boolean }[]
  }
  schedule?: {
    notes?: string[]
    errors?: string[]
    timers?: Timer[]
    other_timers?: number
    cron?: { schedule: string; command: string; file: string; user?: string; inactive?: string }[]
    smartd?: { file: string; self_tests: boolean; lines?: string[] } | null
  }
}

export interface PropSpec {
  name: string
  help: string
  size?: boolean
  inherit?: boolean
  values: string[]
}

export interface DatasetDetail {
  name: string
  error?: string
  errors?: string[]
  props?: { name: string; value: string; source?: string }[]
  snapshots?: { name: string; created: string; used_bytes: number; referenced_bytes: number }[]
  specs?: PropSpec[]
  folders?: DatasetFolder[] | null
}

/* Jenis folder biasa (ops.Folder*): shared = app menumpang di dataset yang
   bukan miliknya (perlu dijadikan dataset); app = data app di dataset-nya
   sendiri; inner = isi folder data container; old = sisa konversi. */
export type FolderKind = 'shared' | 'app' | 'inner' | 'old' | 'unused'

export interface DatasetFolder {
  name: string
  modified: string
  compose?: boolean
  used_by?: string[]
  kind?: FolderKind
  projects?: string[]
  /** sisa konversi: dataset penggantinya ada */
  converted?: boolean
}

export interface Settings {
  error?: string
  notify_error?: string
  notify?: Record<string, { set?: boolean; hint?: string; value?: string }>
  app?: { key: string; value: string; source?: string }[]
  pool_names?: string[]
}

// Kartu app (9B): ringkasan /api/ops/summary tiap app, dibersihkan issboard.
// Tanpa sesi, masterUrl, todo[].url, dan todo[].items tidak dikirim.
export interface AppCheck {
  id: string
  label: string
  status: Level
  detail?: string
}

export interface AppTodo {
  id: string
  label: string
  count: number
  severity: Level
  url?: string
  items?: { title: string; subtitle?: string; url?: string }[]
}

export interface AppCard {
  id: string
  name: string
  version?: string
  status: Level
  error?: string
  masterUrl?: string
  checks: AppCheck[]
  todo: AppTodo[]
  generatedAt?: string
  latencyMs: number
}

export interface Apps {
  configured: boolean
  authenticated: boolean
  error?: string
  apps: AppCard[]
}

// Pembersih: penggunaan ruang yang bisa dikembalikan (GET /api/v1/cleaner).
export interface CleanImage {
  id: string
  tags?: string[]
  size: number
  created: number
  used_by?: string[]
  locked?: string
  kind: 'used' | 'locked' | 'rollback' | 'dangling' | 'other'
}
export interface Cleaner {
  host?: {
    apt_cache_bytes: number
    autoremove?: string[]
    autoremove_bytes: number
    residual?: string[]
    journal_bytes: number
    kernel: { running: string; installed?: string[]; reboot: boolean }
    apt_running: boolean
    apt_log?: string[]
    errors?: string[]
  }
  host_error?: string
  docker?: {
    images?: CleanImage[]
    volumes?: { name: string; size: number; refs: number; created?: string; anonymous: boolean }[]
    stopped?: { name: string; image: string; status: string; size: number }[]
    build_cache: number
    build_reclaim: number
  }
  docker_error?: string
  keep?: string[]
  journal_min: number
  journal_max: number
  error?: string
}

export interface RebootInfo {
  uptime: number
  booted_at: string
  kernel: string
  newest: string
  needed: boolean
  at?: string
  mode?: string
  apt_busy: boolean
  error?: string
}
