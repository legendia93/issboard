import '@/index.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { applySavedTheme } from '@/lib/theme'
import { Dashboard } from './Dashboard'

// Tautan lama ke panel laci (#kelola) sekarang menuju halaman kelola sendiri.
if (location.hash === '#kelola') location.replace('admin.html')

applySavedTheme()
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Dashboard />
  </StrictMode>,
)
