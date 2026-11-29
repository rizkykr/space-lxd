(() => {
  let preference;
  try {
    preference = localStorage.getItem('lxd_theme');
  } catch {
    // The system preference still works when storage is unavailable.
  }

  const override = preference === 'dark' || preference === 'light' ? preference : null;
  const dark = override ? override === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches;
  document.querySelector('meta[name="color-scheme"]').content = override ?? 'light dark';
  document.documentElement.classList.toggle('dark', dark);
})();
