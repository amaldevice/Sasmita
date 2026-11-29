// PROTOTYPE state: in memory only, mirrored to the URL so every view is shareable.
export type Screen = 'home' | 'thinking' | 'answer' | 'approval' | 'settings';
export const screens: { id: Screen; label: string }[] = [
  { id: 'home', label: 'Beranda' },
  { id: 'thinking', label: 'Berpikir' },
  { id: 'answer', label: 'Jawaban' },
  { id: 'approval', label: 'Approval' },
  { id: 'settings', label: 'Pengaturan' },
];

export const variants = [
  { key: 'A', name: 'Kanvas' },
  { key: 'B', name: 'Fokus' },
  { key: 'C', name: 'Klasik' },
] as const;

const params = new URLSearchParams(location.search);

class Proto {
  variant = $state(params.get('variant')?.toUpperCase() ?? 'A');
  screen = $state<Screen>((params.get('screen') as Screen) ?? 'home');
  theme = $state<'dark' | 'light'>(params.get('theme') === 'light' ? 'light' : 'dark');
  mode = $state('Chat');
  model = $state('claude-sonnet-4.5');
  /** The screen behind the settings dialog. */
  behind = $state<Screen>('answer');
  #timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    $effect.root(() => {
      $effect(() => {
        document.documentElement.dataset.theme = this.theme;
        const url = new URL(location.href);
        url.searchParams.set('variant', this.variant);
        url.searchParams.set('screen', this.screen);
        url.searchParams.set('theme', this.theme);
        history.replaceState(null, '', url);
      });
    });
  }

  go(screen: Screen) {
    clearTimeout(this.#timer);
    if (screen === 'settings' && this.screen !== 'settings') this.behind = this.screen;
    this.screen = screen;
  }

  /** Simulated send: think for a moment, then answer. */
  send() {
    this.go('thinking');
    this.#timer = setTimeout(() => (this.screen = 'answer'), 2200);
  }

  stop() {
    this.go('home');
  }
}

export const proto = new Proto();
