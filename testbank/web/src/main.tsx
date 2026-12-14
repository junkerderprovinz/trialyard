import '@fontsource-variable/noto-sans'
import '@glimstone/core/tokens.css'
import './glimstone-art.css'
import './app.css'
import { createRoot } from 'react-dom/client'
import { applyCachedAppearance, applyStoredLabelModes } from '@glimstone/core'
import { App } from './App'

applyCachedAppearance()
applyStoredLabelModes()
createRoot(document.getElementById('app')!).render(<App />)
