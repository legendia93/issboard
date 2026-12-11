import { Button } from '@/components/ui/button'

/* Tombol ikon: persegi 44px di HP, nama aksesibel lewat aria-label, dan
   tooltip sungguhan (muncul saat hover DAN saat fokus keyboard — atribut
   title tidak muncul saat fokus). Murni CSS: tanpa gaya sisipan (CSP). */
export function IconButton({
  label,
  onClick,
  children,
}: {
  label: string
  onClick: () => void
  children: React.ReactNode
}) {
  return (
    <span className="group/tt relative inline-flex">
      <Button variant="ghost" size="icon" aria-label={label} onClick={onClick}>
        {children}
      </Button>
      <span
        aria-hidden
        className="pointer-events-none absolute right-0 top-full z-30 mt-1 whitespace-nowrap rounded-md bg-primary px-2 py-1 text-xs text-primary-foreground opacity-0 transition-opacity duration-150 ease-out group-focus-within/tt:opacity-100 [@media(hover:hover)]:group-hover/tt:opacity-100"
      >
        {label}
      </span>
    </span>
  )
}
