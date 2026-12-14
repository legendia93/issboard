import { ArrowLeft, ChevronRight } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { StatusDot } from "@/components/StatusDot";
import { Check, Field, Input, Select } from "@/components/ui/form";
import { getJSON } from "@/lib/api";
import { bytes, cn, relTime } from "@/lib/format";
import { findingsFor, ftitle, worstLevel } from "@/lib/findings";
import { RANK } from "@/lib/sections";
import type {
  Dataset,
  DatasetDetail,
  DatasetFolder,
  Finding,
  Level,
} from "@/lib/types";
import { useAdmin } from "./ctx";
import { JobLog, useJob } from "./steps";
import {
  ActBtn,
  BtnRow,
  Fold,
  InlineFold,
  Note,
  SectionHead,
  SubmitBtn,
} from "./ui";
import { tr } from "@/lib/i18n";

const SNAP_MAX = 50;
const SNAP_HEAD = 5;

/* Dataset sebagai pohon (seperti TrueNAS): pilih pool, buka-tutup cabang,
   ketuk nama untuk rincian. Pilihan disimpan di hash (#dataset/<nama>) supaya
   tombol Kembali di HP membawa ke pohon lagi.

   Rincian diambil saat dataset dipilih dan sesudah aksi, BUKAN tiap 15 detik:
   dataset dengan ribuan snapshot membuat daftar itu mahal. */

const readSel = () => {
  const [sec, ...rest] = decodeURIComponent(location.hash.slice(1)).split("/");
  return sec === "dataset" ? rest.join("/") : "";
};
const go = (name: string) => {
  location.hash = name ? "dataset/" + name : "dataset";
};

interface Node {
  d: Dataset & { virtual?: boolean };
  depth: number;
  kids: Node[];
  level?: Level; // temuan terburuk di dataset ini
  sub?: Level; // temuan terburuk di dataset ini ATAU turunannya
}

function buildTree(ds: Dataset[], fs: Finding[]): Node[] {
  const by = new Map<string, Node>();
  const add = (d: Dataset & { virtual?: boolean }) =>
    by.set(d.name, {
      d,
      depth: d.name.split("/").length - 1,
      kids: [],
      level: worstLevel(findingsFor(fs, "snap.", d.name)),
    });
  for (const d of ds) add(d);
  // Induk yang tidak ada di daftar (mis. akar pool yang disaring) dibuat sebagai
  // simpul pengisi supaya anaknya tetap di tempat yang benar di pohon.
  for (const d of ds) {
    const parts = d.name.split("/");
    for (let i = 1; i < parts.length; i++) {
      const name = parts.slice(0, i).join("/");
      if (!by.has(name))
        add({
          name,
          mountpoint: "",
          used_bytes: 0,
          snapshot_count: 0,
          virtual: true,
        });
    }
  }
  // Abjad, supaya urutan anak tetap walau daftar dari zfs berganti urutan.
  const sorted = [...by.values()].sort((a, b) =>
    a.d.name.localeCompare(b.d.name),
  );
  by.clear();
  for (const n of sorted) by.set(n.d.name, n);
  const roots: Node[] = [];
  for (const n of by.values()) {
    const parent = n.d.name.includes("/")
      ? by.get(n.d.name.slice(0, n.d.name.lastIndexOf("/")))
      : undefined;
    if (parent) parent.kids.push(n);
    else roots.push(n);
  }
  const mark = (n: Node): Level | undefined => {
    let w = n.level;
    for (const k of n.kids) {
      const l = mark(k);
      if (l && (!w || RANK[l] > RANK[w])) w = l;
    }
    n.sub = w;
    return w;
  };
  roots.forEach(mark);
  return roots;
}

/* Satu kata untuk kolom kebijakan; titiknya membawa arti yang sama. */
function policyOf(
  n: Node,
  fs: Finding[],
): { dot: Level | "off"; text: string } {
  const f = findingsFor(fs, "snap.", n.d.name)[0];
  if (f) return { dot: f.level, text: ftitle(f) };
  if (n.d.virtual)
    return { dot: "off", text: tr("tidak ditampilkan", "not shown") };
  if (n.d.snap_exempt)
    return { dot: "off", text: tr("dikecualikan", "exempt") };
  if (n.d.snap_policy)
    return {
      dot: "ok",
      text: n.d.snap_policy.template || n.d.snap_policy.section,
    };
  return { dot: "off", text: tr("tidak dijadwalkan", "not scheduled") };
}

export function SecDatasets() {
  const { status, act, guard } = useAdmin();
  const ds = status?.datasets || [];
  const fs = status?.findings || [];
  const [sel, setSel] = useState(readSel);
  const [det, setDet] = useState<DatasetDetail | null>(null);
  // null = belum disentuh: tingkat pertama terbuka, cabang bermasalah juga.
  const [opened, setOpened] = useState<Set<string> | null>(null);
  const [pool, setPool] = useState("");

  useEffect(() => {
    const on = () => setSel(readSel());
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);

  const roots = useMemo(() => buildTree(ds, fs), [ds, fs]);
  const selValid = sel && ds.some((d) => d.name === sel) ? sel : "";
  // Pool tanpa dataset akarnya sendiri (simpul pengisi) tidak punya rincian.
  const curPool =
    (selValid ? selValid.split("/")[0] : pool) ||
    (roots.find((r) => !r.d.virtual) || roots[0])?.d.name ||
    "";
  const root = roots.find((r) => r.d.name === curPool) || roots[0];
  // Desktop selalu menampilkan rincian: yang dipilih, atau pool-nya sendiri.
  const cur = selValid || (root && !root.d.virtual ? root.d.name : "");

  const isOpen = (n: Node) =>
    opened
      ? opened.has(n.d.name)
      : n.depth === 0 ||
        (!!n.sub && n.kids.some((k) => k.sub)) ||
        cur.startsWith(n.d.name + "/");
  const toggle = (n: Node) => {
    const base = new Set<string>();
    if (!opened) {
      const walk = (x: Node) => {
        if (isOpen(x)) base.add(x.d.name);
        x.kids.forEach(walk);
      };
      roots.forEach(walk);
    }
    const next = new Set(opened || base);
    if (next.has(n.d.name)) next.delete(n.d.name);
    else next.add(n.d.name);
    setOpened(next);
  };

  const load = useCallback(async (name: string) => {
    if (!name) return setDet(null);
    try {
      setDet(
        await getJSON<DatasetDetail>(
          "api/v1/dataset?name=" + encodeURIComponent(name),
        ),
      );
    } catch (e) {
      setDet({ name, error: (e as Error).message });
    }
  }, []);

  useEffect(() => {
    setDet(null);
    void load(cur);
  }, [cur, load]);

  // Aksi lewat sini menyegarkan rincian juga.
  // Tombol hapus snapshot sudah dimatikan lewat ActBtn; form menahan di sini.
  const run: typeof act = async (...a) => {
    if (!guard(a[0], true)) return false;
    const ok = await act(...a);
    await load(cur);
    return ok;
  };

  if (!ds.length)
    return (
      <>
        <SectionHead title="Dataset & snapshot" />
        <Card className="p-4 md:p-5">
          <Note>{tr("Tidak ada dataset.", "No datasets.")}</Note>
        </Card>
      </>
    );

  const curDs = ds.find((d) => d.name === cur);
  const kids = ds.filter(
    (d) =>
      d.name.startsWith(cur + "/") &&
      !d.name.slice(cur.length + 1).includes("/"),
  );

  return (
    <>
      <SectionHead title="Dataset & snapshot">
        {tr(
          "Ketuk ▸ untuk membuka cabang, ketuk nama untuk rincian, snapshot, dan aksi.",
          "Tap ▸ to open a branch, tap a name for details, snapshots and actions.",
        )}
      </SectionHead>
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)] lg:items-start">
        {/* ---------- pohon (HP: disembunyikan saat rincian dibuka) ---------- */}
        <div className={cn("grid gap-3", selValid && "hidden lg:grid")}>
          {roots.length > 1 ? (
            <div
              className="flex gap-2 overflow-x-auto pb-1"
              role="group"
              aria-label="Pool"
            >
              {roots.map((r) => {
                const on = r.d.name === curPool;
                return (
                  <Button
                    key={r.d.name}
                    size="sm"
                    variant={on ? "default" : "outline"}
                    aria-pressed={on}
                    className="shrink-0 font-mono"
                    onClick={() => {
                      setPool(r.d.name);
                      if (selValid) go("");
                    }}
                  >
                    {r.d.name}
                    <span
                      className={cn(
                        "font-sans tabular-nums",
                        on ? "opacity-80" : "text-muted-foreground",
                      )}
                    >
                      {r.d.virtual ? "" : bytes(r.d.used_bytes)}
                    </span>
                    {r.sub ? <StatusDot level={r.sub} /> : null}
                  </Button>
                );
              })}
            </div>
          ) : null}
          {root ? (
            <Card className="overflow-hidden">
              <div className="hidden grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_8.5rem] gap-2 border-b px-3 py-2 text-xs font-medium text-muted-foreground lg:grid">
                <span>{tr("Nama", "Name")}</span>
                <span className="text-right">Terpakai</span>
                <span className="text-right">Snapshot</span>
                <span>Kebijakan</span>
              </div>
              <ul
                role="tree"
                aria-label={tr(
                  `Dataset di ${root.d.name}`,
                  `Datasets in ${root.d.name}`,
                )}
                className="py-1"
              >
                <TreeRow
                  n={root}
                  fs={fs}
                  cur={cur}
                  isOpen={isOpen}
                  toggle={toggle}
                />
              </ul>
            </Card>
          ) : null}
          <p className="flex flex-wrap gap-x-3 gap-y-1 px-1 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="ok" />{" "}
              {tr("tercakup sanoid", "covered by sanoid")}
            </span>
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="off" />{" "}
              {tr("tidak dijadwalkan / dikecualikan", "not scheduled / exempt")}
            </span>
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="warn" /> {tr("bermasalah", "has problems")}
            </span>
          </p>
          <FolderSummary run={run} onChanged={() => load(cur)} />
        </div>

        {/* ---------- rincian (HP: hanya saat dataset dipilih) ---------- */}
        <div
          className={cn("grid min-w-0 gap-2", !selValid && "hidden lg:grid")}
        >
          <nav
            aria-label={tr("Jejak dataset", "Dataset path")}
            className="flex min-w-0 flex-wrap items-center gap-1 text-sm"
          >
            <a
              href="#dataset"
              className="inline-flex items-center gap-1 rounded-md py-1 pr-1 text-muted-foreground hover:text-foreground lg:hidden"
            >
              <ArrowLeft className="size-4" aria-hidden />
              <span className="sr-only">
                {tr("Kembali ke pohon", "Back to tree")}
              </span>
            </a>
            {cur
              .split("/")
              .slice(0, -1)
              .map((seg, i, arr) => {
                const path = cur
                  .split("/")
                  .slice(0, i + 1)
                  .join("/");
                return (
                  <span
                    key={path}
                    className="inline-flex min-w-0 items-center gap-1"
                  >
                    <a
                      href={"#dataset/" + path}
                      className="truncate font-mono text-muted-foreground hover:text-foreground hover:underline"
                    >
                      {seg}
                    </a>
                    {i < arr.length ? (
                      <span className="text-muted-foreground">/</span>
                    ) : null}
                  </span>
                );
              })}
          </nav>
          {!cur ? (
            <Card className="p-4 md:p-5">
              <Note>
                {tr(
                  "Pilih dataset di pohon untuk melihat rincian dan snapshot-nya.",
                  "Pick a dataset in the tree to see its details and snapshots.",
                )}
              </Note>
            </Card>
          ) : (
            <>
              <Card className="p-4 md:p-5">
                <h2 className="break-all font-mono text-lg font-semibold">
                  {cur.split("/").pop()}
                </h2>
                {curDs ? (
                  <p className="mt-0.5 text-sm text-muted-foreground">
                    {bytes(curDs.used_bytes)} · {curDs.snapshot_count} snapshot
                    {curDs.last_snapshot
                      ? tr(
                          ` · terakhir ${relTime(curDs.last_snapshot)}`,
                          ` · last ${relTime(curDs.last_snapshot)}`,
                        )
                      : ""}
                  </p>
                ) : null}
                {kids.length ? (
                  <div className="mt-3 flex flex-wrap gap-1.5">
                    <span className="mr-1 text-sm text-muted-foreground">
                      {tr("Anak", "Children")} ({kids.length}):
                    </span>
                    {kids.map((k) => (
                      <a
                        key={k.name}
                        href={"#dataset/" + k.name}
                        className="rounded-md border px-2 py-0.5 font-mono text-xs hover:bg-accent"
                      >
                        {k.name.slice(cur.length + 1)}
                      </a>
                    ))}
                  </div>
                ) : null}
                <Detail
                  det={det}
                  cur={cur}
                  run={run}
                  reload={() => load(cur)}
                />
              </Card>
              <Folders
                key={"f" + cur}
                det={det}
                cur={cur}
                d={curDs}
                kids={kids.length}
                run={run}
                reload={() => load(cur)}
              />
              <div className="grid items-start gap-2">
                <SnapForm key={"s" + cur} ds={cur} run={run} />
                <PropForm key={"p" + cur} ds={cur} det={det} run={run} />
                <ChildForm key={"c" + cur} ds={cur} det={det} run={run} />
                <DestroyForm
                  key={"d" + cur}
                  d={curDs}
                  kids={kids.length}
                  run={run}
                />
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function TreeRow({
  n,
  fs,
  cur,
  isOpen,
  toggle,
}: {
  n: Node;
  fs: Finding[];
  cur: string;
  isOpen: (n: Node) => boolean;
  toggle: (n: Node) => void;
}) {
  const open = isOpen(n);
  const p = policyOf(n, fs);
  const active = n.d.name === cur;
  const label = n.depth === 0 ? n.d.name : n.d.name.split("/").pop();
  return (
    <li
      role="treeitem"
      aria-expanded={n.kids.length ? open : undefined}
      aria-selected={active}
    >
      <div
        className={cn(
          "grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 pr-3 lg:grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_8.5rem]",
          active ? "bg-accent" : "hover:bg-accent/50",
        )}
      >
        <span
          className="flex min-w-0 items-center"
          style={{ paddingLeft: `${0.25 + n.depth * 1.125}rem` }}
        >
          {n.kids.length ? (
            <button
              type="button"
              onClick={() => toggle(n)}
              aria-label={(open ? "Tutup " : "Buka ") + n.d.name}
              className="flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground"
            >
              <ChevronRight
                className={cn(
                  "size-4 transition-transform",
                  open && "rotate-90",
                )}
                aria-hidden
              />
            </button>
          ) : (
            <span className="size-8 shrink-0" aria-hidden />
          )}
          <a
            href={n.d.virtual ? undefined : "#dataset/" + n.d.name}
            onClick={n.d.virtual ? () => toggle(n) : undefined}
            aria-current={active ? "true" : undefined}
            className={cn(
              "min-w-0 flex-1 truncate py-2 font-mono text-sm",
              n.depth === 0 ? "font-semibold" : "font-medium",
            )}
            title={n.d.name}
          >
            {label}
            {!open && n.kids.length ? (
              <span className="ml-1.5 font-sans text-xs font-normal text-muted-foreground">
                ({n.kids.length})
              </span>
            ) : null}
          </a>
        </span>
        <span className="text-right text-sm tabular-nums text-muted-foreground">
          {n.d.virtual ? "" : bytes(n.d.used_bytes)}
        </span>
        <span className="hidden text-right text-sm tabular-nums text-muted-foreground lg:block">
          {n.d.virtual ? "" : n.d.snapshot_count}
        </span>
        <span className="flex min-w-0 items-center gap-1.5">
          <StatusDot
            level={!open && n.sub && n.sub !== n.level ? n.sub : p.dot}
          />
          <span
            className={cn(
              "hidden truncate text-xs lg:block",
              p.dot === "crit"
                ? "text-crit"
                : p.dot === "warn"
                  ? "text-warn"
                  : "text-muted-foreground",
            )}
          >
            {p.text}
          </span>
        </span>
      </div>
      {n.kids.length && open ? (
        <ul role="group">
          {n.kids.map((k) => (
            <TreeRow
              key={k.d.name}
              n={k}
              fs={fs}
              cur={cur}
              isOpen={isOpen}
              toggle={toggle}
            />
          ))}
        </ul>
      ) : null}
    </li>
  );
}

type Run = ReturnType<typeof useAdmin>["act"];

interface RollbackPlan {
  snapshot: string;
  dataset: string;
  mount?: string;
  written: number;
  newer: string[];
  newer_bytes: number;
  children?: string[];
  users?: string[];
  blocked?: string[];
}

/* Putar balik ke snapshot (kelas C): rencana dari ZFS — data yang hilang,
   snapshot lebih baru yang ikut terhapus, app yang dihentikan — lalu dialog
   ketik nama dan kata sandi. Tidak ada titik aman: snapshot apa pun yang
   dibuat sekarang lebih baru dari target, jadi ikut terhapus. */
function RollbackPanel({
  snap,
  run,
  onClose,
  onStarted,
}: {
  snap: string;
  run: Run;
  onClose: () => void;
  onStarted: () => Promise<void>;
}) {
  const [plan, setPlan] = useState<RollbackPlan | null>(null);
  const [err, setErr] = useState("");
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.scrollIntoView({ behavior: "smooth", block: "center" });
    setPlan(null);
    setErr("");
    getJSON<RollbackPlan>(
      "api/v1/snapshots/rollback-plan?snapshot=" + encodeURIComponent(snap),
    )
      .then(setPlan)
      .catch((e) => setErr((e as Error).message));
  }, [snap]);
  const label = snap.slice(snap.indexOf("@") + 1);
  const k = "snapshot.rollback " + snap;
  const go = async () => {
    if (!plan) return;
    const ok = await run(
      k,
      "api/v1/snapshots/rollback",
      { snapshot: snap, newer: plan.newer.length },
      {
        title: tr(`Putar balik ${plan.dataset}?`, `Roll back ${plan.dataset}?`),
        text: tr(
          `${plan.dataset} kembali persis seperti saat ${label}. ${bytes(plan.written)} data yang ditulis sesudahnya dan ${plan.newer.length} snapshot lebih baru hilang. Tidak ada undo.`,
          `${plan.dataset} returns to exactly how it was at ${label}. ${bytes(plan.written)} of data written since and ${plan.newer.length} newer snapshots are lost. There is no undo.`,
        ),
        typeName: label,
        okLabel: tr("Putar balik", "Roll back"),
        danger: true,
      },
    );
    if (ok) onClose();
    await onStarted();
  };
  return (
    <div ref={box} className="scroll-mt-20">
      <Alert tone="warn" className="grid gap-2 text-foreground">
        <p className="font-semibold">
          {tr("Putar balik ke", "Roll back to")}{" "}
          <span className="font-mono">{label}</span>
        </p>
        {err ? <p className="text-crit">{err}</p> : null}
        {!plan && !err ? (
          <p className="text-muted-foreground">
            {tr(
              "Menghitung yang akan hilang…",
              "Working out what would be lost…",
            )}
          </p>
        ) : null}
        {plan ? (
          <>
            <ul className="grid list-disc gap-1 pl-5 text-sm">
              <li>
                {tr(
                  "Data yang ditulis sejak snapshot ini hilang:",
                  "Data written since this snapshot is lost:",
                )}{" "}
                <b>{bytes(plan.written)}</b>
              </li>
              <li>
                {plan.newer.length
                  ? tr(
                      `${plan.newer.length} snapshot lebih baru ikut dihapus (±${bytes(plan.newer_bytes)}), termasuk buatan sanoid.`,
                      `${plan.newer.length} newer snapshots are deleted too (±${bytes(plan.newer_bytes)}), sanoid's included.`,
                    )
                  : tr(
                      "Ini snapshot terbaru — tidak ada snapshot lain yang terhapus.",
                      "This is the newest snapshot — no other snapshots are deleted.",
                    )}
                {plan.newer.length ? (
                  <InlineFold
                    className="mt-1"
                    label={tr("lihat daftarnya", "show the list")}
                  >
                    <ul className="font-mono text-xs">
                      {plan.newer.map((n) => (
                        <li key={n}>{n.slice(n.indexOf("@") + 1)}</li>
                      ))}
                    </ul>
                  </InlineFold>
                ) : null}
              </li>
              <li>
                {plan.users?.length
                  ? tr(
                      `Dihentikan selama rollback, lalu dinyalakan lagi: ${plan.users.join(", ")}.`,
                      `Stopped during the rollback, then started again: ${plan.users.join(", ")}.`,
                    )
                  : tr(
                      "Tidak ada container yang memakai dataset ini.",
                      "No container uses this dataset.",
                    )}
              </li>
              {plan.children?.length ? (
                <li>
                  {tr(
                    `Dataset anak tidak ikut diputar balik: ${plan.children.join(", ")}.`,
                    `Child datasets are not rolled back: ${plan.children.join(", ")}.`,
                  )}
                </li>
              ) : null}
              <li>
                {tr(
                  "Tidak ada undo — tidak ada titik aman yang bisa bertahan dari rollback ini.",
                  "No undo — no safety snapshot can survive this rollback.",
                )}
              </li>
            </ul>
            {plan.blocked?.length
              ? plan.blocked.map((b) => (
                  <p key={b} className="text-crit">
                    {b}
                  </p>
                ))
              : null}
          </>
        ) : null}
        <BtnRow>
          {plan && !plan.blocked?.length ? (
            <ActBtn
              root
              danger
              label={tr("Putar balik…", "Roll back…")}
              k={k}
              onClick={go}
            />
          ) : null}
          <Button variant="outline" onClick={onClose}>
            {tr("Batal", "Cancel")}
          </Button>
        </BtnRow>
      </Alert>
    </div>
  );
}

function Detail({
  det,
  cur,
  run,
  reload,
}: {
  det: DatasetDetail | null;
  cur: string;
  run: Run;
  reload: () => void;
}) {
  const [rb, setRb] = useState("");
  const { refresh } = useAdmin();
  const { job, reload: reloadJob } = useJob("zfs-rollback", async () => {
    reload();
    await refresh();
  });
  useEffect(() => setRb(""), [cur]);
  if (!det || det.name !== cur)
    return (
      <p className="mt-3 text-sm text-muted-foreground">
        {tr("Memuat…", "Loading…")}
      </p>
    );
  if (det.error)
    return (
      <p className="mt-3 text-sm text-crit">
        {tr("Gagal memuat", "Failed to load")}: {det.error}
      </p>
    );
  const snaps = det.snapshots || [];
  const row = (sn: (typeof snaps)[number]) => {
    const label = sn.name.slice(sn.name.indexOf("@") + 1);
    const sanoid = label.startsWith("autosnap_");
    const manual = label.startsWith("issboard_");
    const k = "snapshot.destroy " + sn.name;
    return (
      <li
        key={sn.name}
        className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-3 py-2.5 sm:px-4"
      >
        <div className="min-w-0">
          <p
            className="flex flex-wrap items-center gap-x-2 gap-y-1"
            title={label}
          >
            <span className="text-sm font-medium tabular-nums">
              {snapLabel(label)}
            </span>
            <Badge>{sanoid ? "sanoid" : manual ? "manual" : "lain"}</Badge>
          </p>
          <p className="text-xs text-muted-foreground">
            {relTime(sn.created)} · unik {bytes(sn.used_bytes)} · merujuk{" "}
            {bytes(sn.referenced_bytes)}
          </p>
        </div>
        <div className="flex flex-wrap justify-end gap-1.5">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setRb(sn.name)}
            disabled={job?.state === "running"}
          >
            {tr("Putar balik…", "Roll back…")}
          </Button>
          <ActBtn
            root
            danger
            label={tr("Hapus", "Delete")}
            k={k}
            onClick={() =>
              run(
                k,
                "api/v1/snapshots/destroy",
                { snapshot: sn.name },
                {
                  title: tr("Hapus snapshot?", "Delete snapshot?"),
                  text:
                    tr(
                      `${sn.name} dihapus, membebaskan sekitar ${bytes(sn.used_bytes)}. Titik pulih ini hilang dan tidak ada undo. `,
                      `${sn.name} is deleted, freeing about ${bytes(sn.used_bytes)}. This restore point is gone and there is no undo. `,
                    ) +
                    (sanoid
                      ? tr(
                          "Ini buatan sanoid — sanoid membuat yang baru sesuai jadwal, tapi yang ini tidak kembali.",
                          "This one was made by sanoid — sanoid makes new ones on schedule, but this one won't come back.",
                        )
                      : tr(
                          "Snapshot yang bukan buatan sanoid TIDAK dipangkas otomatis; menghapusnya memang harus manual.",
                          "Snapshots not made by sanoid are NOT pruned automatically; deleting them is manual by design.",
                        )),
                  typeName: label,
                  okLabel: tr("Hapus snapshot", "Delete snapshot"),
                  danger: true,
                },
              )
            }
          />
        </div>
      </li>
    );
  };
  return (
    <div className="mt-4 grid gap-5">
      {rb ? (
        <RollbackPanel
          snap={rb}
          run={run}
          onClose={() => setRb("")}
          onStarted={reloadJob}
        />
      ) : null}
      {job && job.state !== "none" ? (
        <JobLog
          job={job}
          title={tr("Putar balik dataset", "Dataset rollback")}
        />
      ) : null}
      {(det.errors || []).map((e) => (
        <Note key={e}>{e}</Note>
      ))}
      <InlineFold
        label={tr(
          `Properti (${(det.props || []).length})`,
          `Properties (${(det.props || []).length})`,
        )}
      >
        <dl className="grid grid-cols-[minmax(0,7rem)_1fr] gap-x-3 gap-y-1.5 text-sm sm:grid-cols-[minmax(0,9rem)_1fr] sm:gap-x-4">
          {(det.props || []).map((p) => (
            <div key={p.name} className="contents">
              <dt className="font-mono text-sm text-muted-foreground">
                {p.name}
              </dt>
              <dd className="min-w-0 break-words">
                {p.value}
                {p.source && p.source !== "local" ? (
                  <span className="text-muted-foreground">
                    {" "}
                    ·{" "}
                    {p.source.replace(
                      "inherited from",
                      tr("warisan", "inherited"),
                    )}
                  </span>
                ) : null}
              </dd>
            </div>
          ))}
        </dl>
      </InlineFold>

      {!snaps.length ? (
        <div>
          <h3 className="mb-2 text-sm font-semibold">
            {tr("Snapshot", "Snapshots")} (0)
          </h3>
          <Note>{tr("Belum ada snapshot.", "No snapshots yet.")}</Note>
        </div>
      ) : (
        /* Dilipat: dataset sanoid punya puluhan sampai ratusan snapshot. Lima
           terbaru di depan, sisanya di lipatan kedua. */
        <InlineFold
          label={
            <span className="font-semibold">
              {tr("Snapshot", "Snapshots")} ({snaps.length})
              <span className="font-normal text-muted-foreground">
                {" "}
                · {tr("terakhir", "latest")} {relTime(snaps[0].created)}
              </span>
            </span>
          }
        >
          <ul className="divide-y rounded-lg border">
            {snaps.slice(0, SNAP_HEAD).map(row)}
          </ul>
          {snaps.length > SNAP_HEAD ? (
            <InlineFold
              className="mt-2"
              label={tr(
                `${Math.min(snaps.length, SNAP_MAX) - SNAP_HEAD} lebih lama`,
                `${Math.min(snaps.length, SNAP_MAX) - SNAP_HEAD} older`,
              )}
            >
              <ul className="divide-y rounded-lg border">
                {snaps.slice(SNAP_HEAD, SNAP_MAX).map(row)}
              </ul>
            </InlineFold>
          ) : null}
          {snaps.length > SNAP_MAX ? (
            <p className="mt-2 text-sm text-muted-foreground">
              + {snaps.length - SNAP_MAX}{" "}
              {tr(
                "snapshot lebih lama tidak ditampilkan.",
                "older snapshots not shown.",
              )}
            </p>
          ) : null}
        </InlineFold>
      )}
    </div>
  );
}

/* Folder biasa langsung di dalam dataset (bukan dataset anak). Ukuran
   diukur saat diminta — du di folder arsip besar bisa makan puluhan detik.
   Hapus hanya untuk folder yang tidak dipakai container mana pun. */
// Nama dataset yang sah (sama dengan ValidName di server).
const DS_NAME = /^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$/;

function Folders({
  det,
  cur,
  d,
  kids,
  run,
  reload,
}: {
  det: DatasetDetail | null;
  cur: string;
  d?: Dataset;
  kids: number;
  run: Run;
  reload: () => void;
}) {
  const [size, setSize] = useState<Record<string, number | string>>({});
  const { refresh } = useAdmin();
  // Job selesai: rincian dan pohon (status) dimuat segar — dataset baru.
  const { job, reload: reloadJob } = useJob("dir-convert", async () => {
    reload();
    await getJSON("api/v1/status?fresh=1").catch(() => null);
    await refresh();
  });
  const jobOn = !!job && job.state !== "none";
  const running = job?.state === "running";
  if (!det || det.name !== cur || (!det.folders?.length && !jobOn)) return null;
  const folders = det.folders || [];
  const measure = async (f: DatasetFolder) => {
    setSize((x) => ({ ...x, [f.name]: "…" }));
    try {
      const r = await getJSON<{ bytes?: number; error?: string }>(
        `api/v1/dataset/folder-size?dataset=${encodeURIComponent(cur)}&name=${encodeURIComponent(f.name)}`,
      );
      setSize((x) => ({ ...x, [f.name]: r.error ? r.error : (r.bytes ?? 0) }));
    } catch (e) {
      setSize((x) => ({ ...x, [f.name]: (e as Error).message }));
    }
  };
  const snaps = d?.snapshot_count || 0;
  const shared = folders.filter((f) => f.kind === "shared").length;
  return (
    <Card className="p-4 md:p-5">
      <h3 className="text-sm font-semibold">
        {tr("Folder biasa", "Plain folders")} ({folders.length})
      </h3>
      {shared ? (
        <Alert tone="warn" className="mt-2">
          {tr(
            `${shared} folder milik app menumpang di dataset ini. Rollback ${cur} ikut memutar balik app itu — jadikan dataset sendiri.`,
            `${shared} app folder${shared > 1 ? "s live" : " lives"} in this dataset. Rolling back ${cur} also rolls back that app — make ${shared > 1 ? "them datasets" : "it a dataset"} of its own.`,
          )}
        </Alert>
      ) : (
        <p className="mt-1 text-sm text-muted-foreground">
          {kids
            ? tr(
                "Folder di sini ikut snapshot dataset ini. Data app di dalam dataset app-nya sendiri tidak wajib dijadikan dataset.",
                "These folders follow this dataset's snapshots. App data inside the app's own dataset does not have to be a dataset.",
              )
            : tr(
                "Isi dataset ini yang berupa folder, bukan dataset anak.",
                "Contents of this dataset that are folders, not child datasets.",
              )}
        </p>
      )}
      {jobOn ? (
        <div className="mt-3">
          <JobLog
            job={job!}
            title={tr("Jadikan dataset", "Convert to dataset")}
          />
        </div>
      ) : null}
      {folders.length ? (
        <ul className="mt-3 divide-y rounded-lg border">
          {folders.map((f) => {
            const k = "folder.destroy " + cur + "/" + f.name;
            const sz = size[f.name];
            const used = f.used_by || [];
            return (
              <li
                key={f.name}
                className="grid gap-2 px-3 py-2.5 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center sm:gap-3 sm:px-4 lg:grid-cols-1 2xl:grid-cols-[minmax(0,1fr)_auto]"
              >
                <div className="min-w-0">
                  <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className="break-all font-mono text-sm font-medium">
                      {f.name}
                    </span>
                    {f.compose ? <Badge>compose</Badge> : null}
                    <KindBadge f={f} />
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {tr("diubah", "modified")} {relTime(f.modified)}
                    {typeof sz === "number"
                      ? " · " + bytes(sz)
                      : sz
                        ? " · " + sz
                        : ""}
                    {used.length ? (
                      <>
                        {" · "}
                        {tr("dipakai", "used by")}{" "}
                        <span className="font-mono">{used.join(", ")}</span>
                      </>
                    ) : null}
                  </p>
                </div>
                <div className="flex flex-wrap gap-2 sm:justify-end lg:justify-start 2xl:justify-end">
                  {DS_NAME.test(f.name) &&
                  f.kind !== "old" &&
                  f.kind !== "inner" &&
                  !f.name.includes(".issboard-lama-") &&
                  !running ? (
                    <ActBtn
                      root
                      label={tr("Jadikan dataset", "Make dataset")}
                      k={"folder.convert " + cur + "/" + f.name}
                      onClick={async () => {
                        await run(
                          "folder.convert " + cur + "/" + f.name,
                          "api/v1/folders/convert",
                          { dataset: cur, name: f.name },
                          {
                            title: tr(
                              `Jadikan ${f.name} dataset?`,
                              `Make ${f.name} a dataset?`,
                            ),
                            text:
                              tr(
                                `${cur}/${f.name} jadi dataset sendiri dengan path yang sama — compose dan bind mount tidak perlu diubah. Urutannya: snapshot ${cur}, `,
                                `${cur}/${f.name} becomes its own dataset at the same path — compose and bind mounts stay as they are. Steps: snapshot ${cur}, `,
                              ) +
                              (used.length
                                ? tr(
                                    `hentikan ${used.join(", ")} (dan container lain di proyek compose yang sama), `,
                                    `stop ${used.join(", ")} (and other containers in the same compose project), `,
                                  )
                                : "") +
                              tr(
                                "salin isinya, bandingkan, lalu nyalakan lagi. Gagal di tengah jalan = dikembalikan seperti semula. Folder lama disimpan sebagai *.issboard-lama-… untuk dihapus sendiri nanti.",
                                "copy the contents, compare, then start again. A failure midway puts everything back. The old folder is kept as *.issboard-lama-… for you to delete later.",
                              ),
                            okLabel: tr("Jadikan dataset", "Make dataset"),
                          },
                        );
                        await reloadJob();
                      }}
                    />
                  ) : null}
                  {sz === undefined ? (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => void measure(f)}
                    >
                      {tr("Ukur", "Measure")}
                    </Button>
                  ) : null}
                  {!used.length ? (
                    <ActBtn
                      root
                      danger
                      label={tr("Hapus", "Delete")}
                      k={k}
                      onClick={() =>
                        run(
                          k,
                          "api/v1/folders/destroy",
                          { dataset: cur, name: f.name },
                          {
                            title: tr(
                              `Hapus folder ${f.name}?`,
                              `Delete folder ${f.name}?`,
                            ),
                            text:
                              tr(
                                `Seluruh isi ${cur}/${f.name}${typeof sz === "number" ? ` (${bytes(sz)})` : ""} dihapus dari dataset. Tidak ada container yang memakainya. `,
                                `Everything in ${cur}/${f.name}${typeof sz === "number" ? ` (${bytes(sz)})` : ""} is deleted from the dataset. No container uses it. `,
                              ) +
                              (snaps
                                ? tr(
                                    `Salinannya masih ada di ${snaps} snapshot ${cur} sampai snapshot itu kedaluwarsa — ruang disk baru benar-benar lega setelahnya.`,
                                    `A copy stays in ${cur}'s ${snaps} snapshots until they expire — disk space is only freed after that.`,
                                  )
                                : tr(
                                    `${cur} tidak punya snapshot: tidak ada undo.`,
                                    `${cur} has no snapshots: there is no undo.`,
                                  )),
                            typeName: f.name,
                            okLabel: tr("Hapus folder", "Delete folder"),
                            danger: true,
                          },
                        )
                      }
                    />
                  ) : null}
                </div>
              </li>
            );
          })}
        </ul>
      ) : null}
    </Card>
  );
}

interface FolderEntry extends DatasetFolder {
  dataset: string;
}

/* Ringkasan folder biasa di semua dataset: yang menumpang (perlu dataset
   sendiri) di atas, lalu sisa konversi yang bisa dihapus sekaligus. Folder
   data app di dataset-nya sendiri dan isi folder data container hanya
   dihitung — itu wajar. */
function FolderSummary({
  run,
  onChanged,
}: {
  run: Run;
  onChanged: () => void;
}) {
  const [list, setList] = useState<FolderEntry[] | null>(null);
  const [size, setSize] = useState<Record<string, number | string>>({});
  const [off, setOff] = useState<Set<string>>(new Set());
  // Konversi: yang menumpang tercentang sejak awal, data app dipilih sendiri.
  const [conv, setConv] = useState<Set<string> | null>(null);
  const [started, setStarted] = useState(false);
  const { refresh } = useAdmin();
  const key = (f: FolderEntry) => f.dataset + "/" + f.name;
  const load = useCallback(async () => {
    try {
      const r = await getJSON<{ folders?: FolderEntry[] }>("api/v1/folders");
      setList(r.folders || []);
    } catch {
      setList([]);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const { job, reload: reloadJob } = useJob("dir-convert", async () => {
    setConv(null);
    await load();
    await getJSON("api/v1/status?fresh=1").catch(() => null);
    await refresh();
    onChanged();
  });
  const jobRunning = job?.state === "running";
  const old = useMemo(
    () =>
      (list || []).filter(
        (f) => f.kind === "old" && f.converted && !f.used_by?.length,
      ),
    [list],
  );
  const convertible = useMemo(
    () =>
      (list || []).filter(
        (f) =>
          (f.kind === "shared" || f.kind === "app") && DS_NAME.test(f.name),
      ),
    [list],
  );
  // Ukuran diukur satu per satu (du lewat helper).
  useEffect(() => {
    let stop = false;
    void (async () => {
      for (const f of [...old, ...convertible]) {
        if (stop) return;
        try {
          const r = await getJSON<{ bytes?: number; error?: string }>(
            `api/v1/dataset/folder-size?dataset=${encodeURIComponent(f.dataset)}&name=${encodeURIComponent(f.name)}`,
          );
          setSize((x) => ({
            ...x,
            [key(f)]: r.error ? r.error : (r.bytes ?? 0),
          }));
        } catch (e) {
          setSize((x) => ({ ...x, [key(f)]: (e as Error).message }));
        }
      }
    })();
    return () => {
      stop = true;
    };
  }, [old, convertible]);
  if (!list) return null;
  const shared = list.filter((f) => f.kind === "shared");
  const app = list.filter((f) => f.kind === "app");
  if (!shared.length && !old.length && !app.length) return null;
  const pick = old.filter((f) => !off.has(key(f)));
  const total = pick.reduce(
    (n, f) =>
      n + (typeof size[key(f)] === "number" ? (size[key(f)] as number) : 0),
    0,
  );
  const k = "folder.destroy-old";
  const chosen =
    conv ?? new Set(convertible.filter((f) => f.kind === "shared").map(key));
  const cpick = convertible.filter((f) => chosen.has(key(f)));
  const ctotal = cpick.reduce(
    (n, f) =>
      n + (typeof size[key(f)] === "number" ? (size[key(f)] as number) : 0),
    0,
  );
  // Kelompok yang akan berhenti bergantian (sama dengan job: per proyek pemakai).
  const groups = [
    ...new Set(cpick.map((f) => (f.projects || []).join(", ")).filter(Boolean)),
  ];
  const ck = "folder.convert-many";
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <h3 className="text-sm font-semibold">
        {tr("Folder biasa di semua dataset", "Plain folders across datasets")}
      </h3>
      {shared.length ? (
        <Alert tone="warn" className="grid gap-1.5">
          <p>
            {tr(
              `${shared.length} folder app menumpang di dataset yang bukan miliknya — rollback dataset itu ikut memutar balik app ini. Buka lalu Jadikan dataset:`,
              `${shared.length} app folder${shared.length > 1 ? "s live" : " lives"} in a dataset that is not the app's own — rolling that dataset back also rolls back the app. Open and Make dataset:`,
            )}
          </p>
          <ul className="grid gap-0.5">
            {shared.map((f) => (
              <li key={key(f)} className="text-xs">
                <a
                  href={"#dataset/" + f.dataset}
                  className="break-all font-mono underline"
                >
                  {key(f)}
                </a>
                {f.projects?.length ? (
                  <span className="text-muted-foreground">
                    {" "}
                    — {f.projects.join(", ")}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        </Alert>
      ) : (
        <p className="text-sm text-muted-foreground">
          {tr(
            "Tidak ada app yang menumpang di dataset bersama.",
            "No app lives in a shared dataset.",
          )}
        </p>
      )}
      {app.length ? (
        <p className="text-sm text-muted-foreground">
          {tr(
            `${app.length} folder data app ada di dalam dataset app-nya sendiri dan ikut snapshot app itu — wajar. Jadikan dataset hanya bila perlu rollback atau recordsize terpisah.`,
            `${app.length} app data folder${app.length > 1 ? "s are" : " is"} inside the app's own dataset and follow its snapshots — that is fine. Make one a dataset only if it needs its own rollback or recordsize.`,
          )}
        </p>
      ) : null}
      {started && job && job.state !== "none" ? (
        <JobLog job={job} title={tr("Jadikan dataset", "Make dataset")} />
      ) : null}
      {convertible.length && !jobRunning ? (
        <div className="grid gap-1.5 rounded-md border p-3">
          <p className="text-sm font-medium">
            {tr("Jadikan dataset sekaligus", "Make datasets in one go")}
          </p>
          <p className="text-xs text-muted-foreground">
            {tr(
              "Satu job: per proyek, container-nya berhenti sekali, semua foldernya disalin ke dataset baru di path yang sama, lalu menyala lagi — proyek demi proyek. Folder lama disimpan sebagai sisa konversi.",
              "One job: per project, its containers stop once, all its folders are copied into new datasets at the same path, then start again — one project at a time. Old folders are kept as conversion leftovers.",
            )}
          </p>
          {convertible.map((f) => {
            const sz = size[key(f)];
            return (
              <Check
                key={key(f)}
                checked={chosen.has(key(f))}
                onChange={(e) => {
                  const n = new Set(chosen);
                  if (e.target.checked) n.add(key(f));
                  else n.delete(key(f));
                  setConv(n);
                }}
                label={
                  <span className="break-all">
                    <span className="font-mono text-xs">{key(f)}</span>{" "}
                    {f.kind === "shared" ? (
                      <Badge variant="warn">
                        {tr("menumpang", "shared dataset")}
                      </Badge>
                    ) : null}{" "}
                    <span className="text-xs text-muted-foreground">
                      {typeof sz === "number"
                        ? bytes(sz)
                        : sz === undefined
                          ? "…"
                          : sz}
                      {f.projects?.length ? " · " + f.projects.join(", ") : ""}
                    </span>
                  </span>
                }
              />
            );
          })}
          <BtnRow>
            {cpick.length && cpick.length <= 16 ? (
              <ActBtn
                root
                k={ck}
                label={tr(
                  `Jadikan ${cpick.length} folder dataset${ctotal ? ` (${bytes(ctotal)})` : ""}`,
                  `Make ${cpick.length} folder${cpick.length > 1 ? "s" : ""} datasets${ctotal ? ` (${bytes(ctotal)})` : ""}`,
                )}
                onClick={async () => {
                  const ok = await run(
                    ck,
                    "api/v1/folders/convert-many",
                    {
                      items: cpick.map((f) => ({
                        dataset: f.dataset,
                        name: f.name,
                      })),
                    },
                    {
                      title: tr(
                        `Jadikan ${cpick.length} folder dataset?`,
                        `Make ${cpick.length} folder${cpick.length > 1 ? "s" : ""} datasets?`,
                      ),
                      text:
                        cpick.map(key).join("\n") +
                        "\n\n" +
                        (groups.length
                          ? tr(
                              `Berhenti bergantian: ${groups.join(" → ")}. `,
                              `Stopped one after another: ${groups.join(" → ")}. `,
                            )
                          : tr(
                              "Tidak ada container yang perlu dihentikan. ",
                              "No containers need to stop. ",
                            )) +
                        tr(
                          "Sebelum tiap proyek: snapshot induknya. Folder yang gagal disalin dikembalikan seperti semula dan job berhenti.",
                          "Before each project: a snapshot of the parents. A folder that fails to copy is put back and the job stops.",
                        ),
                      okLabel: tr("Jadikan dataset", "Make datasets"),
                    },
                  );
                  if (ok) setStarted(true);
                  await reloadJob();
                }}
              />
            ) : (
              <Button size="sm" variant="outline" disabled>
                {cpick.length > 16
                  ? tr("Paling banyak 16 folder", "At most 16 folders")
                  : tr("Pilih folder", "Pick folders")}
              </Button>
            )}
          </BtnRow>
        </div>
      ) : null}
      {old.length ? (
        <div className="grid gap-1.5 rounded-md border p-3">
          <p className="text-sm font-medium">
            {tr("Sisa konversi", "Conversion leftovers")} ({old.length})
          </p>
          <p className="text-xs text-muted-foreground">
            {tr(
              'Folder lama dari "Jadikan dataset". Dataset penggantinya ada dan tidak ada container yang memakainya.',
              'Old folders from "Make dataset". Their replacement datasets exist and no container uses them.',
            )}
          </p>
          {old.map((f) => {
            const sz = size[key(f)];
            return (
              <Check
                key={key(f)}
                checked={!off.has(key(f))}
                onChange={(e) => {
                  const n = new Set(off);
                  if (e.target.checked) n.delete(key(f));
                  else n.add(key(f));
                  setOff(n);
                }}
                label={
                  <span className="break-all">
                    <span className="font-mono text-xs">{key(f)}</span>{" "}
                    <span className="text-xs text-muted-foreground">
                      {typeof sz === "number"
                        ? bytes(sz)
                        : sz === undefined
                          ? "…"
                          : sz}{" "}
                      · {relTime(f.modified)}
                    </span>
                  </span>
                }
              />
            );
          })}
          <BtnRow>
            {pick.length ? (
              <ActBtn
                root
                danger
                k={k}
                label={tr(
                  `Hapus ${pick.length} folder${total ? ` (${bytes(total)})` : ""}`,
                  `Delete ${pick.length} folder${pick.length > 1 ? "s" : ""}${total ? ` (${bytes(total)})` : ""}`,
                )}
                onClick={async () => {
                  const ok = await run(
                    k,
                    "api/v1/folders/destroy-old",
                    {
                      items: pick.map((f) => ({
                        dataset: f.dataset,
                        name: f.name,
                      })),
                    },
                    {
                      title: tr(
                        `Hapus ${pick.length} sisa konversi?`,
                        `Delete ${pick.length} conversion leftover${pick.length > 1 ? "s" : ""}?`,
                      ),
                      text:
                        pick.map(key).join("\n") +
                        "\n\n" +
                        tr(
                          "Salinannya masih ada di snapshot induknya (termasuk snapshot pra-konversi) — ruang disk baru lega setelah snapshot itu kedaluwarsa atau dihapus.",
                          "Copies remain in the parents' snapshots (including the pre-conversion snapshot) — disk space is only freed once those expire or are deleted.",
                        ),
                      okLabel: tr("Hapus folder", "Delete folders"),
                      danger: true,
                    },
                  );
                  if (ok) {
                    setOff(new Set());
                    await load();
                    onChanged();
                  }
                }}
              />
            ) : (
              <Button size="sm" variant="destructive-outline" disabled>
                {tr("Pilih folder", "Pick folders")}
              </Button>
            )}
          </BtnRow>
        </div>
      ) : null}
    </Card>
  );
}

/* Label jenis folder — hanya "menumpang" yang berwarna. */
function KindBadge({ f }: { f: DatasetFolder }) {
  switch (f.kind) {
    case "shared":
      return (
        <Badge variant="warn" className="shrink-0">
          {tr("menumpang", "shared dataset")}
        </Badge>
      );
    case "app":
      return <Badge>{tr("data app", "app data")}</Badge>;
    case "inner":
      return <Badge>{tr("isi data container", "container data")}</Badge>;
    case "old":
      return (
        <Badge>
          {f.converted
            ? tr("sisa konversi", "conversion leftover")
            : tr(
                "sisa konversi — dataset pengganti tidak ada",
                "leftover — no replacement dataset",
              )}
        </Badge>
      );
    default:
      return null;
  }
}

interface FormProps {
  ds: string;
  run: Run;
}

function FormCard({
  title,
  onSubmit,
  children,
}: {
  title: string;
  onSubmit: () => void;
  children: React.ReactNode;
}) {
  // Dilipat: dipakai sesekali, dan tiga form terbuka membuat halaman ini
  // tiga layar panjangnya di HP.
  return (
    <Fold title={title}>
      <form
        noValidate
        className="grid gap-4 p-4 md:p-5"
        onSubmit={(e) => {
          e.preventDefault();
          onSubmit();
        }}
      >
        {children}
      </form>
    </Fold>
  );
}

function SnapForm({ ds, run }: FormProps) {
  const [tag, setTag] = useState("");
  const [rec, setRec] = useState(false);
  return (
    <FormCard
      title={tr("Buat snapshot", "Create snapshot")}
      onSubmit={async () => {
        const ok = await run(
          "snap-form",
          "api/v1/snapshots",
          { dataset: ds, tag: tag.trim(), recursive: rec },
          {
            title: tr(`Buat snapshot ${ds}?`, `Create snapshot of ${ds}?`),
            text:
              tr(
                `Membuat snapshot ${ds}${rec ? " beserta semua anaknya" : ""}. Awalnya tidak memakan ruang; ruangnya tumbuh seiring data berubah. `,
                `Snapshots ${ds}${rec ? " and all its children" : ""}. It takes no space at first; it grows as data changes. `,
              ) +
              tr(
                "Snapshot manual TIDAK dipangkas sanoid — hapus sendiri kalau sudah tidak perlu.",
                "Manual snapshots are NOT pruned by sanoid — delete them yourself when no longer needed.",
              ),
            okLabel: tr("Buat snapshot", "Create snapshot"),
          },
        );
        if (ok) setTag("");
      }}
    >
      <Field
        label={tr("Tag (opsional)", "Tag (optional)")}
        htmlFor="snap-tag"
        help={tr("Contoh: sebelum-upgrade", "Example: before-upgrade")}
      >
        <Input
          id="snap-tag"
          maxLength={32}
          autoCapitalize="off"
          spellCheck={false}
          value={tag}
          onChange={(e) => setTag(e.target.value)}
        />
      </Field>
      <Check
        label={tr(
          "Ikut semua anak dataset (-r)",
          "Include all child datasets (-r)",
        )}
        checked={rec}
        onChange={(e) => setRec(e.target.checked)}
      />
      <SubmitBtn label={tr("Buat snapshot", "Create snapshot")} k="snap-form" />
    </FormCard>
  );
}

function PropForm({ ds, det, run }: FormProps & { det: DatasetDetail | null }) {
  const specs = det?.specs || [];
  const [prop, setProp] = useState("");
  const sp = specs.find((x) => x.name === prop) || specs[0];
  const cur = sp
    ? (det?.props || []).find((p) => p.name === sp.name)?.value
    : undefined;
  const [val, setVal] = useState<string | null>(null);
  // Nilai mengikuti properti terpilih sampai pengguna mengubahnya.
  const value = val ?? cur ?? "";
  useEffect(() => setVal(null), [prop, ds]);

  if (!sp) return null;
  const choices = [...(sp.inherit ? ["inherit"] : []), ...sp.values];
  return (
    <FormCard
      title={tr("Ubah properti", "Change property")}
      onSubmit={() => {
        const v = value.trim();
        void run(
          "prop-form",
          "api/v1/datasets/props",
          { dataset: ds, prop: sp.name, value: v },
          {
            title: tr(`Ubah ${sp.name}?`, `Change ${sp.name}?`),
            text:
              `${ds}: ${sp.name} = ${v}. ${sp.help}.` +
              (sp.name.includes("quota") && v !== "none"
                ? tr(
                    " Kalau batasnya di bawah pemakaian sekarang, tulisan baru akan GAGAL.",
                    " If the limit is below current usage, new writes will FAIL.",
                  )
                : "") +
              (sp.name === "readonly" && v === "on"
                ? tr(
                    " Container yang menulis ke dataset ini akan mulai error.",
                    " Containers writing to this dataset will start failing.",
                  )
                : ""),
            okLabel: tr("Terapkan properti", "Apply property"),
          },
        );
      }}
    >
      <Field label={tr("Properti", "Property")} htmlFor="prop-name">
        <Select
          id="prop-name"
          value={sp.name}
          onChange={(e) => setProp(e.target.value)}
        >
          {specs.map((s) => (
            <option key={s.name} value={s.name}>
              {s.name}
            </option>
          ))}
        </Select>
      </Field>
      {sp.size ? (
        <Field
          label={tr("Ukuran", "Size")}
          htmlFor="prop-size"
          help={tr(
            `Contoh 50G, atau none. ${sp.help}`,
            `Example 50G, or none. ${sp.help}`,
          )}
        >
          <Input
            id="prop-size"
            autoCapitalize="off"
            spellCheck={false}
            value={value}
            onChange={(e) => setVal(e.target.value)}
          />
        </Field>
      ) : (
        <Field
          label={tr("Nilai", "Value")}
          htmlFor="prop-choice"
          help={sp.help}
        >
          <Select
            id="prop-choice"
            value={value}
            onChange={(e) => setVal(e.target.value)}
          >
            {choices.map((v) => (
              <option key={v} value={v}>
                {v === cur ? `${v} (sekarang)` : v}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <SubmitBtn
        label={tr("Terapkan properti", "Apply property")}
        k="prop-form"
      />
    </FormCard>
  );
}

function ChildForm({
  ds,
  det,
  run,
}: FormProps & { det: DatasetDetail | null }) {
  const [name, setName] = useState("");
  const [nameErr, setNameErr] = useState("");
  // Aturan nama ZFS yang aman; server tetap memeriksa ulang.
  const checkName = (v: string) =>
    !v.trim()
      ? tr(
          "Isi nama dataset, misalnya media.",
          "Enter a dataset name, e.g. media.",
        )
      : !/^[A-Za-z0-9][A-Za-z0-9_.:-]*$/.test(v.trim())
        ? tr(
            "Pakai huruf, angka, titik, titik dua, garis bawah, atau tanda minus — tanpa spasi atau garis miring.",
            "Use letters, digits, dots, colons, underscores or hyphens — no spaces or slashes.",
          )
        : "";
  const [comp, setComp] = useState("");
  const [quota, setQuota] = useState("");
  const compValues =
    (det?.specs || []).find((x) => x.name === "compression")?.values || [];
  return (
    <FormCard
      title={tr("Buat dataset anak", "Create child dataset")}
      onSubmit={async () => {
        const e = checkName(name);
        if (e) {
          setNameErr(e);
          document.getElementById("child-name")?.focus();
          return;
        }
        const props: Record<string, string> = {};
        if (comp) props.compression = comp;
        if (quota.trim()) props.quota = quota.trim();
        const ok = await run(
          "child-form",
          "api/v1/datasets",
          { parent: ds, name: name.trim(), props },
          {
            title: tr("Buat dataset?", "Create dataset?"),
            text:
              tr(
                `Membuat ${ds}/${name.trim()}`,
                `Creates ${ds}/${name.trim()}`,
              ) +
              (Object.keys(props).length
                ? ` (${Object.entries(props)
                    .map(([k, v]) => k + "=" + v)
                    .join(", ")})`
                : "") +
              tr(
                ". Dataset baru TIDAK otomatis masuk kebijakan snapshot — lihat bagian Sanoid sesudahnya.",
                ". New datasets are NOT automatically in a snapshot policy — see the Sanoid section afterwards.",
              ),
            okLabel: tr("Buat dataset", "Create dataset"),
          },
        );
        if (ok) {
          setName("");
          setQuota("");
        }
      }}
    >
      <Field
        label={tr("Nama", "Name")}
        htmlFor="child-name"
        help={tr(`Dibuat sebagai ${ds}/nama`, `Created as ${ds}/name`)}
      >
        <Input
          id="child-name"
          maxLength={64}
          autoCapitalize="off"
          spellCheck={false}
          value={name}
          aria-invalid={!!nameErr || undefined}
          aria-describedby={nameErr ? "child-name-err" : undefined}
          onBlur={() => setNameErr(checkName(name))}
          onChange={(e) => {
            setName(e.target.value);
            setNameErr("");
          }}
        />
        {nameErr ? (
          <p id="child-name-err" className="text-sm text-crit">
            {nameErr}
          </p>
        ) : null}
      </Field>
      <Field label="Compression" htmlFor="child-comp">
        <Select
          id="child-comp"
          value={comp}
          onChange={(e) => setComp(e.target.value)}
        >
          <option value="">{tr("Warisi induk", "Inherit from parent")}</option>
          {compValues.map((v) => (
            <option key={v} value={v}>
              {v}
            </option>
          ))}
        </Select>
      </Field>
      <Field
        label={tr("Quota (opsional)", "Quota (optional)")}
        htmlFor="child-quota"
        help={tr("Contoh: 50G", "Example: 50G")}
      >
        <Input
          id="child-quota"
          autoCapitalize="off"
          spellCheck={false}
          value={quota}
          onChange={(e) => setQuota(e.target.value)}
        />
      </Field>
      <SubmitBtn label={tr("Buat dataset", "Create dataset")} k="child-form" />
    </FormCard>
  );
}

/* autosnap_2026-12-11_18:34:00_hourly → "2026-12-11 18:34 · hourly";
   issboard_2026-08-14_10:00:00_migrasi → "2026-08-14 10:00 · migrasi".
   Nama lengkapnya tetap di title dan di dialog hapus. */
function snapLabel(label: string) {
  const m =
    /^(?:autosnap|issboard)_(\d{4}-\d\d-\d\d)_(\d\d:\d\d):\d\d_?(.*)$/.exec(
      label,
    );
  return m ? `${m[1]} ${m[2]}${m[3] ? " · " + m[3] : ""}` : label;
}

/* Hapus dataset: hanya daun (tanpa anak), bukan akar pool, tidak dipakai
   container — issboard dan helper sama-sama memeriksa. Konfirmasi mengetik
   nama lengkap, seperti hapus container. */
function DestroyForm({
  d,
  kids,
  run,
}: {
  d?: Dataset;
  kids: number;
  run: Run;
}) {
  if (!d) return null;
  const root = !d.name.includes("/");
  const parent = d.name.slice(0, d.name.lastIndexOf("/"));
  const k = "dataset.destroy " + d.name;
  const explicit = d.snap_policy?.section === d.name;
  return (
    <Fold
      title={
        <span className="text-crit">
          {tr("Hapus dataset", "Delete dataset")}
        </span>
      }
    >
      <div className="grid gap-3 p-4 md:p-5">
        {root ? (
          <Note>
            {tr(
              "Ini akar pool — tidak bisa dihapus dari dashboard.",
              "This is the pool root — it cannot be deleted from the dashboard.",
            )}
          </Note>
        ) : kids ? (
          <Note>
            {tr(
              `Dataset ini punya ${kids} dataset anak. Hapus anak-anaknya dulu satu per satu, supaya tidak ada cabang yang ikut terhapus tanpa disadari.`,
              `This dataset has ${kids} child datasets. Delete the children one by one first, so no branch is deleted by accident.`,
            )}
          </Note>
        ) : (
          <>
            <Note>
              {tr(
                `Menghapus ${d.name} beserta ${d.snapshot_count} snapshot-nya (${bytes(d.used_bytes)}). Ditolak kalau masih dipakai container. Tidak ada undo.`,
                `Deletes ${d.name} with its ${d.snapshot_count} snapshots (${bytes(d.used_bytes)}). Refused while a container still uses it. No undo.`,
              )}
            </Note>
            <BtnRow>
              <ActBtn
                root
                danger
                label={tr("Hapus dataset", "Delete dataset")}
                k={k}
                onClick={async () => {
                  const ok = await run(
                    k,
                    "api/v1/datasets/destroy",
                    { dataset: d.name },
                    {
                      title: tr(
                        `Hapus dataset ${d.name}?`,
                        `Delete dataset ${d.name}?`,
                      ),
                      text:
                        tr(
                          `Seluruh isi ${d.name} (${bytes(d.used_bytes)}) dan ${d.snapshot_count} snapshot-nya dihapus permanen — snapshot ikut hilang, jadi tidak ada titik pulih di mesin ini. `,
                          `All of ${d.name} (${bytes(d.used_bytes)}) and its ${d.snapshot_count} snapshots are permanently deleted — snapshots go too, so there is no restore point on this machine. `,
                        ) +
                        tr(
                          "Backup di luar mesin (kalau dataset ini ikut) tidak tersentuh.",
                          "Off-site backups (if this dataset is included) are not touched.",
                        ) +
                        (explicit
                          ? tr(
                              ` Setelah ini hapus juga bagian [${d.name}] di sanoid.conf.`,
                              ` Afterwards also remove the [${d.name}] section from sanoid.conf.`,
                            )
                          : ""),
                      typeName: d.name,
                      okLabel: tr("Hapus dataset", "Delete dataset"),
                      danger: true,
                    },
                  );
                  if (ok) go(parent);
                }}
              />
            </BtnRow>
          </>
        )}
      </div>
    </Fold>
  );
}
