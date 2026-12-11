import '@/index.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { applySavedTheme } from '@/lib/theme'
import { Admin } from './Admin'

applySavedTheme()
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Admin />
  </StrictMode>,
)
