<script lang="ts">
  // The four-point star from the logo, Sasmita's "isyarat". It twinkles only while working.
  let { size = 14, live = false }: { size?: number; live?: boolean } = $props();
</script>

<svg class={{ live }} width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
  <path
    d="M12 2c.9 5.6 4.4 9.1 10 10-5.6.9-9.1 4.4-10 10-.9-5.6-4.4-9.1-10-10 5.6-.9 9.1-4.4 10-10z"
  />
</svg>

<style>
  svg {
    flex: none;
    display: block;
    fill: var(--gold);
    transform-origin: 50% 50%;
  }
  .live {
    animation: twinkle 1.6s var(--ease-out) infinite;
  }
</style>
