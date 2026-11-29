import React, { createContext, useContext, useState, useEffect } from 'react';

const ThemeContext = createContext();

export function ThemeProvider({ children }) {
  const [theme, setThemeState] = useState(() => {
    try {
      return localStorage.getItem('lxd_theme') || 'system';
    } catch {
      return 'system';
    }
  });

  const [resolvedTheme, setResolvedTheme] = useState(() =>
    document.documentElement.classList.contains('dark') ? 'dark' : 'light'
  );

  useEffect(() => {
    const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
    const applyTheme = () => {
      const override = theme === 'dark' || theme === 'light' ? theme : null;
      const dark = override ? override === 'dark' : mediaQuery.matches;
      const resolved = dark ? 'dark' : 'light';
      document.querySelector('meta[name="color-scheme"]').content = override ?? 'light dark';
      document.documentElement.classList.toggle('dark', dark);
      setResolvedTheme(resolved);
    };

    applyTheme();
    mediaQuery.addEventListener('change', applyTheme);
    return () => mediaQuery.removeEventListener('change', applyTheme);
  }, [theme]);

  useEffect(() => {
    const syncTheme = (event) => {
      if (event.key === 'lxd_theme' || event.key === null) setThemeState(event.newValue || 'system');
    };
    window.addEventListener('storage', syncTheme);
    return () => window.removeEventListener('storage', syncTheme);
  }, []);

  const setTheme = (newTheme) => {
    setThemeState(newTheme);
    let token;
    try {
      localStorage.setItem('lxd_theme', newTheme);
      token = localStorage.getItem('lxd_token');
    } catch {
      return;
    }
    if (token) {
      fetch('/api/settings', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${token}`
        },
        body: JSON.stringify({ theme: newTheme })
      }).catch(() => {});
    }
  };

  return (
    <ThemeContext.Provider value={{ theme, resolvedTheme, setTheme }}>
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme() {
  const context = useContext(ThemeContext);
  if (!context) {
    throw new Error('useTheme must be used within a ThemeProvider');
  }
  return context;
}
