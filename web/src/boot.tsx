import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import 'pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css'
import '@fontsource/jetbrains-mono/400.css'
import '@fontsource/jetbrains-mono/500.css'
import '@fontsource/jetbrains-mono/600.css'
import './styles.css'
import App from './App'
import { ErrorBoundary } from './errorBoundary'
import { Crash } from './Crash'
import { registerSW } from './push'
import { initTheme } from './theme'
import { watchForUpdates } from './update'

initTheme()

registerSW()

watchForUpdates()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ErrorBoundary fallback={() => <Crash />}>
      <App />
    </ErrorBoundary>
  </StrictMode>,
)
