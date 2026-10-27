<script lang="ts">
  // ThemeToggle — the sun/moon control in the topbar. Cartethyia's console opens
  // dark and offers light as the alternate; a stored preference always wins, so
  // an operator who chose light keeps it across reloads.
  let theme = $state<'light' | 'dark'>('dark')

  $effect(() => {
    const stored = localStorage.getItem('9router-theme')
    if (stored === 'light' || stored === 'dark') theme = stored
    apply(theme)
  })

  function apply(t: 'light' | 'dark') {
    document.documentElement.classList.toggle('dark', t === 'dark')
    document.documentElement.classList.toggle('light', t === 'light')
    localStorage.setItem('9router-theme', t)
  }

  function toggle() {
    theme = theme === 'dark' ? 'light' : 'dark'
    apply(theme)
  }
</script>

<button
  type="button"
  onclick={toggle}
  class="topbar-icon-button"
  aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
  title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
>
  <span class="material-symbols-outlined" style="font-size:17px">
    {theme === 'dark' ? 'light_mode' : 'dark_mode'}
  </span>
</button>
