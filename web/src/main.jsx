import React from 'react'
import ReactDOM from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import App from './App.jsx'
import './index.css'
import './utils/api'
import { I18nProvider } from './i18n'
import { ThemeProvider } from './theme'

const queryClient = new QueryClient();

ReactDOM.createRoot(document.getElementById('root')).render(
  <React.StrictMode>
    <ThemeProvider>
      <I18nProvider>
        <QueryClientProvider client={queryClient}><App /></QueryClientProvider>
      </I18nProvider>
    </ThemeProvider>
  </React.StrictMode>,
)
