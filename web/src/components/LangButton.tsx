import { Button } from '@/components/ui/button'
import { lang, setLang, tr } from '@/lib/i18n'

/* Ganti bahasa: tombol menunjukkan bahasa TUJUAN (EN saat tampilan Indonesia). */
export function LangButton() {
  const next = lang === 'id' ? 'en' : 'id'
  return (
    <Button
      variant="ghost"
      size="icon"
      className="text-xs font-semibold"
      aria-label={tr('Ganti ke bahasa Inggris', 'Switch to Indonesian')}
      title={tr('English', 'Bahasa Indonesia')}
      onClick={() => setLang(next)}
    >
      {next.toUpperCase()}
    </Button>
  )
}
