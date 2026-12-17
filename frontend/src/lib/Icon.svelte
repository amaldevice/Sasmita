<script lang="ts">
  // One authored line set: 24 grid, 1.6 stroke, round caps. Never glyphs or emoji (DESIGN.md).
  let { name, size = 18 }: { name: string; size?: number } = $props();

  const paths: Record<string, string> = {
    plus: 'M12 5v14M5 12h14',
    compose:
      'M11 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-5M17.5 3.5a2.1 2.1 0 0 1 3 3L12 15l-4 1 1-4z',
    search: 'M10.5 18a7.5 7.5 0 1 0 0-15 7.5 7.5 0 0 0 0 15zM21 21l-5.2-5.2',
    folder:
      'M3.5 7.5A2 2 0 0 1 5.5 5.5h3.6l2 2h7.4a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z',
    grid: 'M8.5 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM14 13.5h6.5V20H14zM8.5 13.5 12 20H5z',
    settings:
      'M4 7h9M17 7h3M4 17h3M11 17h9M15 9a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM9 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4z',
    panel: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM9 4v16',
    canvas: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM14 4v16',
    chevron: 'M14.5 6l-6 6 6 6',
    down: 'M6 9l6 6 6-6',
    right: 'M9 6l6 6-6 6',
    up: 'M12 19V5M6 11l6-6 6 6',
    stop: 'M8 8h8v8H8z',
    clip: 'M20 11.5 12.4 19a5 5 0 0 1-7.1-7.1l7.8-7.8a3.4 3.4 0 0 1 4.8 4.8l-7.7 7.7a1.7 1.7 0 0 1-2.4-2.4l7-7',
    pencil: 'M4 20h4L19 9l-4-4L4 16v4zM14 5l4 4',
    trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13',
    globe:
      'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3.5 12h17M12 3c2.6 2.6 2.6 15.4 0 18M12 3c-2.6 2.6-2.6 15.4 0 18',
    sun: 'M12 16.5a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9zM12 2.5v2M12 19.5v2M4.6 4.6 6 6M18 18l1.4 1.4M2.5 12h2M19.5 12h2M4.6 19.4 6 18M18 6l1.4-1.4',
    moon: 'M19.5 14.8A8 8 0 0 1 9.2 4.5a8 8 0 1 0 10.3 10.3z',
    close: 'M6 6l12 12M18 6 6 18',
    alert: 'M12 4 3 19.5h18zM12 10v4.5M12 17.2h.01',
    expand: 'M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7',
    shrink: 'M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7',
    dots: 'M6 12h.01M12 12h.01M18 12h.01',
    check: 'M5 12.5l4.5 4.5L19 7.5',
    shield: 'M12 3.5 19 6v5.5c0 4.3-3 7.7-7 9-4-1.3-7-4.7-7-9V6z',
    file: 'M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5zM14 3.5v5h5',
    chart: 'M4 4v16h16M8 16v-4M12 16V8M16 16v-6',
    flow: 'M4 6h5v4H4zM15 14h5v4h-5zM9 8h3a2 2 0 0 1 2 2v4a2 2 0 0 0 2 2',
    compare: 'M4 5h7v14H4zM13 5h7v14h-7z',
    timeline: 'M4 12h16M7 8v8M12 6v12M17 9v6',
    layoutOne: 'M5 4h14v6H5zM5 13h14v7H5z',
    layoutTwo: 'M5 4h14v7H5zM5 14h6v6H5zM13 14h6v6h-6z',
    layoutSide: 'M4 5h7v14H4zM13 5h7v14h-7z',
    retry: 'M20 12a8 8 0 1 1-2.3-5.6M20 4v4.5h-4.5',
    reload: 'M4 12a8 8 0 1 0 2.3 5.6M4 20v-4.5h4.5',
    chat: 'M5 3.5h14A1.5 1.5 0 0 1 20.5 5v9A1.5 1.5 0 0 1 19 15.5h-8L5 20v-4.5A1.5 1.5 0 0 1 3.5 14V5A1.5 1.5 0 0 1 5 3.5z',
    book: 'M12 6c-1.5-1.8-4-2.5-8-2.5v14c4 0 6.5.7 8 2.5 1.5-1.8 4-2.5 8-2.5v-14c-4 0-6.5.7-8 2.5zM12 6v14',
    link: 'M9.5 15.5a4 4 0 0 0 5.7 0l3-3a4 4 0 1 0-5.7-5.7L11 8.3M14.5 8.5a4 4 0 0 0-5.7 0l-3 3a4 4 0 1 0 5.7 5.7L13 15.7',
    server: 'M4 4.5h16v6H4zM4 13.5h16v6H4zM7 7.5h.01M7 16.5h.01',
    layers: 'M12 3.5 21 8.5l-9 5-9-5zM3.5 13l8.5 4.7L20.5 13',
    database:
      'M12 3.5c4.4 0 8 1.2 8 2.6s-3.6 2.6-8 2.6-8-1.2-8-2.6S7.6 3.5 12 3.5zM4 6.1v11.8c0 1.4 3.6 2.6 8 2.6s8-1.2 8-2.6V6.1M4 12c0 1.4 3.6 2.6 8 2.6s8-1.2 8-2.6',
    activity: 'M3 12h4l2.5-6 4.5 12L16.5 12H21',
    bug: 'M12 5a5 5 0 0 1 5 5v5a5 5 0 0 1-10 0v-5a5 5 0 0 1 5-5zM7.2 11H3.5M7.2 15.5H3.5M16.8 11h3.7M16.8 15.5h3.7M9.5 5.8 7 3.5M14.5 5.8 17 3.5M12 5V3.5',
    blocks: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
    lock: 'M6 11h12v9H6zM9 11V8a3 3 0 0 1 6 0v3M12 15v2',
    external: 'M14 4h6v6M20 4l-9 9M9.5 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3.5',
    language:
      'M4 6h8.5M8.2 4v2c0 3.2-1.8 5.9-4.2 7.6M6.2 9.3c1.1 1.9 2.9 3.5 5 4.4M12.5 20l4.2-9.5L21 20M14.6 16.4h4.4',
  };
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width={name === 'dots' ? 2.6 : 1.6}
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  <path d={paths[name] ?? ''} />
</svg>

<style>
  svg {
    flex: none;
    display: block;
  }
</style>
